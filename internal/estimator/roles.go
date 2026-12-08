package estimator

import (
	"path"
	"regexp"
	"strings"

	gguf "github.com/gpustack/gguf-parser-go"
)

const (
	TensorRoleLookup = "lookup"
	TensorRoleMTP    = "mtp"

	// UnknownTableMiB is deliberately conservative. It is a warning threshold,
	// not a placement decision: an unfamiliar large tensor must not be guessed
	// into CPU memory.
	UnknownTableMiB = 1024
)

type tensorRoleRule struct {
	Pattern  string
	Role     string
	Override string
}

// Add a pattern here when llama.cpp gives a new family of tensors a stable
// name. Matching roles rather than architectures keeps this table small.
var tensorRoleRules = []tensorRoleRule{
	{Pattern: "*per_layer_token_embd*", Role: TensorRoleLookup, Override: "per_layer_token_embd=CPU"},
	{Pattern: "*engram*", Role: TensorRoleLookup, Override: "engram=CPU"},
	{Pattern: "*ngram*", Role: TensorRoleLookup, Override: "ngram=CPU"},
	{Pattern: "*mtp*", Role: TensorRoleMTP},
}

// TensorRole describes one tensor family found in the GGUF header.
type TensorRole struct {
	Name      string `json:"name"`
	Role      string `json:"role"`
	Placement string `json:"placement"` // CPU | main model
	MiB       int    `json:"miB"`
	Override  string `json:"override,omitempty"`
}

// UnknownTensor is a large table-like tensor for which Packstring has no
// placement rule yet. It is reported to the user instead of being moved.
type UnknownTensor struct {
	Name string `json:"name"`
	MiB  int    `json:"miB"`
}

// LayerKV is the metadata-derived cache contribution of one transformer
// layer. Recurrent state is context-independent; attention cache is not.
type LayerKV struct {
	Layer        int    `json:"layer"`
	Kind         string `json:"kind"` // full | sliding | recurrent
	KeyMiB       int    `json:"keyMiB,omitempty"`
	ValueMiB     int    `json:"valueMiB,omitempty"`
	RecurrentMiB int    `json:"recurrentMiB,omitempty"`
}

// KVEstimate is a compact summary of LayerKV. The three byte totals are kept
// separate because the UI needs to explain why a hybrid model does not scale
// like a plain transformer.
type KVEstimate struct {
	FullAttentionLayers int       `json:"fullAttentionLayers"`
	SlidingWindowLayers int       `json:"slidingWindowLayers"`
	RecurrentLayers     int       `json:"recurrentLayers"`
	FullMiB             int       `json:"fullMiB"`
	SlidingMiB          int       `json:"slidingMiB"`
	RecurrentMiB        int       `json:"recurrentMiB"`
	TotalMiB            int       `json:"totalMiB"`
	Layers              []LayerKV `json:"layers,omitempty"`
}

type modelRoles struct {
	Roles           []TensorRole
	LookupMiB       int
	LookupPatterns  []string
	LookupOverrides []gguf.GGUFRunOverriddenTensor
	UnknownLarge    []UnknownTensor
	KV              KVEstimate
}

func analyzeRoles(f *gguf.GGUFFile, ctx int, keyType, valueType gguf.GGMLType) modelRoles {
	var out modelRoles
	known := map[string]bool{}
	for _, t := range f.TensorInfos {
		mib := bytesMiB(t.Bytes())
		if rule, ok := roleRule(t.Name); ok {
			known[t.Name] = true
			placement := "main model"
			if rule.Role == TensorRoleLookup {
				placement = "CPU"
				out.LookupMiB += mib
				if !contains(out.LookupPatterns, rule.Pattern) {
					out.LookupPatterns = append(out.LookupPatterns, rule.Pattern)
				}
				if rule.Override != "" {
					out.LookupOverrides = append(out.LookupOverrides, gguf.GGUFRunOverriddenTensor{
						PatternRegex: roleRegex(rule.Pattern), BufferType: "CPU",
					})
				}
			}
			out.Roles = append(out.Roles, TensorRole{Name: t.Name, Role: rule.Role, Placement: placement, MiB: mib, Override: rule.Override})
			continue
		}
		if mib >= UnknownTableMiB && looksLikeUnknownTable(t.Name) && !known[t.Name] {
			out.UnknownLarge = append(out.UnknownLarge, UnknownTensor{Name: t.Name, MiB: mib})
		}
	}
	out.KV = layerKV(f.Architecture(), ctx, keyType, valueType)
	return out
}

func roleRule(name string) (tensorRoleRule, bool) {
	for _, rule := range tensorRoleRules {
		if ok, _ := path.Match(rule.Pattern, name); ok {
			return rule, true
		}
	}
	return tensorRoleRule{}, false
}

// LookupOverride returns the llama.cpp -ot spelling for a role-table pattern.
// Keep this beside the role table so adding a family does not require a
// second placement switch in command generation.
func LookupOverride(pattern string) string {
	for _, rule := range tensorRoleRules {
		if rule.Pattern == pattern && rule.Override != "" {
			return rule.Override
		}
	}
	return pattern + "=CPU"
}

func roleRegex(pattern string) *regexp.Regexp {
	// The parser accepts a regular expression while llama.cpp's -ot accepts a
	// name pattern. The table uses shell-style '*' so both paths are explicit.
	quoted := regexp.QuoteMeta(pattern)
	quoted = strings.ReplaceAll(quoted, `\*`, `.*`)
	quoted = strings.ReplaceAll(quoted, `\?`, `.`)
	return regexp.MustCompile("^(?:" + quoted + ")$")
}

func looksLikeUnknownTable(name string) bool {
	low := strings.ToLower(name)
	return strings.Contains(low, "table") || strings.Contains(low, "lookup") ||
		strings.Contains(low, "engram") || strings.Contains(low, "ngram")
}

func bytesMiB(n uint64) int {
	const mib = uint64(1 << 20)
	return int((n + mib - 1) / mib)
}

func contains(xs []string, want string) bool {
	for _, x := range xs {
		if x == want {
			return true
		}
	}
	return false
}

// layerKV mirrors llama.cpp's cache classification using the public metadata
// fields exposed by gguf-parser-go. The parser itself uses the same rules for
// its whole-model estimate; keeping this breakdown here makes the decision
// visible to Packstring and testable without a real model file.
func layerKV(a gguf.GGUFArchitecture, ctx int, keyType, valueType gguf.GGMLType) KVEstimate {
	var out KVEstimate
	var fullBytes, slidingBytes, recurrentStateBytes uint64
	if ctx <= 0 {
		ctx = 8192
	}
	if !a.AttentionCausal || a.BlockCount == 0 {
		return KVEstimate{}
	}
	keyLen, valueLen := uint64(a.AttentionKeyLength), uint64(a.AttentionValueLength)
	if a.AttentionKeyLengthMLA > 0 && a.AttentionValueLengthMLA > 0 {
		keyLen, valueLen = uint64(a.AttentionKeyLengthMLA), uint64(a.AttentionValueLengthMLA)
	}
	swaKey, swaValue := keyLen, valueLen
	if a.AttentionKeyLengthSWA > 0 {
		swaKey = uint64(a.AttentionKeyLengthSWA)
	}
	if a.AttentionValueLengthSWA > 0 {
		swaValue = uint64(a.AttentionValueLengthSWA)
	}
	heads := func(i int) uint64 {
		if i < len(a.AttentionHeadCountKVs) {
			return a.AttentionHeadCountKVs[i]
		}
		return a.AttentionHeadCountKV
	}
	fullEvery := a.FullAttentionInterval
	if fullEvery == 0 && len(a.AttentionHeadCountKVs) == 0 {
		// These are the families whose older GGUF writers omitted the interval.
		// It is an architecture fallback only; metadata wins whenever present.
		switch a.Architecture {
		case "qwen3next", "qwen35", "qwen35moe":
			fullEvery = 4
		}
	}
	window := a.AttentionSlidingWindow
	for i := 0; i < int(a.BlockCount); i++ {
		if a.AttentionKVFromStartLayerCount > 0 && i >= int(a.AttentionKVFromStartLayerCount) {
			continue
		}
		if a.NextNPredictLayers > 0 && (a.AttentionHybrid || fullEvery > 1) && i+int(a.NextNPredictLayers) >= int(a.BlockCount) {
			continue
		}
		full, recurrent := layerKinds(a, i, fullEvery)
		if recurrent {
			n := recurrentBytes(a, 1)
			recurrentStateBytes += n
			out.RecurrentLayers++
			out.Layers = append(out.Layers, LayerKV{Layer: i, Kind: "recurrent", RecurrentMiB: bytesMiB(n)})
		}
		if !full || heads(i) == 0 {
			continue
		}
		sliding := i < len(a.AttentionSlidingWindowLayers) && a.AttentionSlidingWindowLayers[i]
		n := uint64(ctx)
		if sliding && window > 0 && window < n {
			n = window
		}
		kl, vl := keyLen, valueLen
		if sliding {
			kl, vl = swaKey, swaValue
		}
		key := keyType.RowSizeOf([]uint64{kl * heads(i) * n})
		value := valueType.RowSizeOf([]uint64{vl * heads(i) * n})
		kMiB, vMiB := bytesMiB(key), bytesMiB(value)
		if sliding {
			out.SlidingWindowLayers++
			slidingBytes += key + value
		} else {
			out.FullAttentionLayers++
			fullBytes += key + value
		}
		kind := "full"
		if sliding {
			kind = "sliding"
		}
		out.Layers = append(out.Layers, LayerKV{Layer: i, Kind: kind, KeyMiB: kMiB, ValueMiB: vMiB})
	}
	out.FullMiB = bytesMiB(fullBytes)
	out.SlidingMiB = bytesMiB(slidingBytes)
	out.RecurrentMiB = bytesMiB(recurrentStateBytes)
	out.TotalMiB = out.FullMiB + out.SlidingMiB + out.RecurrentMiB
	return out
}

func layerKinds(a gguf.GGUFArchitecture, i int, fullEvery uint32) (full, recurrent bool) {
	if len(a.AttentionHeadCountKVs) > 0 {
		full = i < len(a.AttentionHeadCountKVs) && a.AttentionHeadCountKVs[i] > 0
		return full, !full
	}
	if fullEvery > 1 {
		full = (i+1)%int(fullEvery) == 0
		return full, !full
	}
	if a.AttentionHybrid {
		return true, true
	}
	if a.AttentionRecurrent {
		return false, true
	}
	return true, false
}

func recurrentBytes(a gguf.GGUFArchitecture, sequences uint64) uint64 {
	var r, s uint64
	switch {
	case a.RWKVHeadSize > 0:
		r = uint64(a.RWKVTokenShiftCount) * a.EmbeddingLength
		s = uint64(a.RWKVHeadSize) * a.EmbeddingLength
	case a.ShortConvLCache > 0:
		r = uint64(a.ShortConvLCache-1) * a.EmbeddingLength
	case a.KDAHeadDim > 0:
		dConv := uint64(3)
		if a.SSMConvolutionKernel > 0 {
			dConv = uint64(a.SSMConvolutionKernel)
		}
		r = 3 * (dConv - 1) * a.AttentionHeadCount * uint64(a.KDAHeadDim)
		s = uint64(a.KDAHeadDim) * uint64(a.KDAHeadDim) * a.AttentionHeadCount
	default:
		if a.SSMConvolutionKernel > 0 {
			r = (uint64(a.SSMConvolutionKernel) - 1) * (uint64(a.SSMInnerSize) + 2*uint64(a.SSMGroupCount)*uint64(a.SSMStateSize))
		}
		s = uint64(a.SSMStateSize) * uint64(a.SSMInnerSize)
	}
	return gguf.GGMLTypeF32.RowSizeOf([]uint64{r * sequences}) + gguf.GGMLTypeF32.RowSizeOf([]uint64{s * sequences})
}
