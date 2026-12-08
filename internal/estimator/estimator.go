// Package estimator estimates per-GPU VRAM for a model placement, using
// gpustack/gguf-parser-go (MIT). See docs/MVP-SPEC.md §6.3.
//
// Checked on the dev machine (Vulkan build b11393): Ministral 14B Q5_K_M at
// 8k context estimates 9.95 GiB and used ~10.2 GiB; split 60/40 over two
// GPUs it estimates 6.0 + 4.25 GiB and used 6.1 + 4.2 GiB.
package estimator

import (
	"context"
	"fmt"
	"math"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	gguf "github.com/gpustack/gguf-parser-go"
)

// Request describes one model on one or more GPUs.
type Request struct {
	Model           string   `json:"model"`
	MMProj          string   `json:"mmproj"` // vision projector, "" for none
	Ctx             int      `json:"ctx"`
	KVType          string   `json:"kvType"`  // common K/V type ("" = f16)
	KVTypeK         string   `json:"kvTypeK"` // optional key-cache type override
	KVTypeV         string   `json:"kvTypeV"` // optional value-cache type override
	FlashAttn       bool     `json:"flashAttn"`
	Backend         string   `json:"backend"`  // CUDA, ROCm or Vulkan for commit accounting
	LoadMode        string   `json:"loadMode"` // auto | mmap | none | dio | mlock | mmap+mlock
	Parallel        int      `json:"parallel"` // -np; one when omitted
	CacheRam        int      `json:"cacheRam"` // --cache-ram, MiB
	CacheRamSet     bool     `json:"cacheRamSet"`
	CPUExperts      bool     `json:"cpuExperts"`      // -cmoe / --cpu-moe
	CPUExpertLayers int      `json:"cpuExpertLayers"` // -ncmoe / --n-cpu-moe
	OverrideTensor  []string `json:"overrideTensor"`  // -ot rules, pattern=CPU/GPU...
	// GPUVRAMMiB is optional physical VRAM per selected device. When supplied,
	// an over-capacity estimate reports expected system-memory spill separately.
	GPUVRAMMiB []int `json:"gpuVramMiB"`
	// GPUShared marks integrated devices whose allocation is host shared memory.
	GPUShared []bool `json:"gpuShared"`
	// Split is the share per GPU in percent, in --device order (e.g. 60,40).
	// Empty or one entry means a single GPU.
	Split []int `json:"split"`
}

// Result is the estimate.
type Result struct {
	PerGPUMiB []int `json:"perGPUMiB"` // in --device order
	// CommitMiB includes WDDM-backed GPU allocations, host buffers, copied
	// weights and --cache-ram. Mapped file pages are deliberately separate.
	CommitMiB           int             `json:"commitMiB"`
	MappedMiB           int             `json:"mappedMiB"`
	SharedMiB           int             `json:"sharedMiB"`
	RAMMiB              int             `json:"ramMiB"` // total host-pool reservation
	CacheRamMiB         int             `json:"cacheRamMiB"`
	CacheRamSet         bool            `json:"cacheRamSet"`
	Arch                string          `json:"arch"`
	Name                string          `json:"name"`
	MaxCtx              int             `json:"maxCtx"` // model's trained context length
	Layers              int             `json:"layers"`
	ExpertCount         int             `json:"expertCount"` // number of experts; zero for dense models
	FullOnGPU           bool            `json:"fullOnGPU"`
	Parameters          string          `json:"parameters"` // e.g. "14.05 B"
	Type                string          `json:"type"`       // model | projector | adapter | imatrix
	Quant               string          `json:"quant"`      // e.g. "Q4_K_M"
	TensorRoles         []TensorRole    `json:"tensorRoles,omitempty"`
	LookupMiB           int             `json:"lookupMiB,omitempty"`
	LookupPatterns      []string        `json:"lookupPatterns,omitempty"`
	UnknownLargeTensors []UnknownTensor `json:"unknownLargeTensors,omitempty"`
	KV                  KVEstimate      `json:"kv"`
	LookupTable         bool            `json:"lookupTable"` // a per-layer token-embedding table stays host-mapped
}

// overheadMiB covers the backend context and driver allocations the parser
// doesn't model; the estimate came out ~200 MiB low per GPU in testing.
const overheadMiB = 256

const (
	// llama.cpp's default cache grew by 6.7 GiB in the #14 session. New
	// Packstring commands use the measured 1024 MiB default explicitly.
	DefaultCacheRamMiB = 1024
	// llamaCppCacheRamMiB is llama-server's own default when --cache-ram is
	// absent; hand-written commands are budgeted at that ceiling.
	llamaCppCacheRamMiB = 8192
	// #14 was approximately 1:1 for the measured ROCm, CUDA and Vulkan builds.
	// Keep this per backend so a future measurement can change one coefficient.
	commitVRAMDefault = 1.0
)

var commitVRAMByBackend = map[string]float64{
	"cuda": commitVRAMDefault, "rocm": commitVRAMDefault, "vulkan": commitVRAMDefault,
}

var (
	// Same tensors as llama.cpp's -cmoe rule (ffn_*_exps / ffn_*_chexps). Dense
	// FFN and shared-expert tensors stay on the GPU.
	expertTensorRE = regexp.MustCompile(`(?i)\.ffn_(up|down|gate|gate_up)_(ch)?exps`)
	// These names cover the lookup/table tensors observed in #14. The full
	// tensor-role catalogue is intentionally left to public issue #18.
	lookupTensorRE = regexp.MustCompile(`(?i)(per_layer_token_embd|lookup|ngram|engram)`)
)

// Info reads only what the library list shows (name, arch, max context).
func Info(path string) (Result, error) {
	f, err := gguf.ParseGGUFFile(path, gguf.SkipLargeMetadata(), gguf.UseMMap())
	if err != nil {
		return Result{}, err
	}
	a := f.Architecture()
	md := f.Metadata()
	roles := analyzeRoles(f, 8192, gguf.GGMLTypeF16, gguf.GGMLTypeF16)
	return Result{
		Arch: a.Architecture, Name: md.Name, MaxCtx: int(a.MaximumContextLength),
		Layers: int(a.BlockCount), ExpertCount: int(a.ExpertCount), Parameters: md.Parameters.String(),
		Type: a.Type, Quant: quantLabel(f), LookupTable: hasLookupTable(f), TensorRoles: roles.Roles, LookupMiB: roles.LookupMiB,
		LookupPatterns: roles.LookupPatterns, UnknownLargeTensors: roles.UnknownLarge, KV: roles.KV,
	}, nil
}

// hasLookupTable identifies the tensor family measured in issue 14. Keep the
// match narrow: ordinary token embeddings are not a reason to avoid dio.
func hasLookupTable(f *gguf.GGUFFile) bool {
	for _, t := range f.TensorInfos {
		if strings.Contains(strings.ToLower(t.Name), "per_layer_token_embd") {
			return true
		}
	}
	return false
}

func kvType(s string) (gguf.GGMLType, error) {
	switch strings.ToLower(s) {
	case "", "f16":
		return gguf.GGMLTypeF16, nil
	case "q8_0":
		return gguf.GGMLTypeQ8_0, nil
	case "q4_0":
		return gguf.GGMLTypeQ4_0, nil
	case "q4_1":
		return gguf.GGMLTypeQ4_1, nil
	case "q5_0":
		return gguf.GGMLTypeQ5_0, nil
	case "q5_1":
		return gguf.GGMLTypeQ5_1, nil
	case "bf16":
		return gguf.GGMLTypeBF16, nil
	case "f32":
		return gguf.GGMLTypeF32, nil
	}
	return 0, fmt.Errorf("unknown KV cache type %q", s)
}

// EstimateHF sizes a model on Hugging Face without downloading it: the
// parser reads just the GGUF headers with HTTP range requests (all shards
// when file is the first of a split set). One GPU, f16 KV, flash attention.
func EstimateHF(ctx context.Context, repo, file string, ctxSize int) (Result, error) {
	f, err := gguf.ParseGGUFFileFromHuggingFace(ctx, repo, file, gguf.SkipLargeMetadata())
	if err != nil {
		return Result{}, err
	}
	return remoteResult(f, ctxSize), nil
}

// EstimateURL sizes a single-file model at a URL (e.g. a signed link for a
// gated model). No credentials are sent: the parser adds its auth header to
// every request, redirects included, so it is never given a token.
func EstimateURL(ctx context.Context, rawURL string, ctxSize int) (Result, error) {
	f, err := gguf.ParseGGUFFileRemote(ctx, rawURL, gguf.SkipLargeMetadata())
	if err != nil {
		return Result{}, err
	}
	return remoteResult(f, ctxSize), nil
}

func remoteResult(f *gguf.GGUFFile, ctxSize int) Result {
	a := f.Architecture()
	if ctxSize <= 0 || (a.MaximumContextLength > 0 && ctxSize > int(a.MaximumContextLength)) {
		ctxSize = min(8192, max(int(a.MaximumContextLength), 512))
	}
	roles := analyzeRoles(f, ctxSize, gguf.GGMLTypeF16, gguf.GGMLTypeF16)
	e := f.EstimateLLaMACppRun(gguf.WithParallelSize(1), gguf.WithFlashAttention(),
		gguf.WithLLaMACppContextSize(int32(ctxSize)), gguf.WithOverriddenTensors(roles.LookupOverrides))
	s := e.SummarizeItem(true, 0, 0)
	out := Result{
		Arch: a.Architecture, Name: f.Metadata().Name, MaxCtx: int(a.MaximumContextLength),
		Layers: int(a.BlockCount), ExpertCount: int(a.ExpertCount), Parameters: f.Metadata().Parameters.String(), Type: a.Type,
		Quant: quantLabel(f), FullOnGPU: s.FullOffloaded, TensorRoles: roles.Roles, LookupMiB: roles.LookupMiB,
		LookupPatterns: roles.LookupPatterns, UnknownLargeTensors: roles.UnknownLarge, KV: roles.KV,
	}
	out.CommitMiB = int(uint64(s.RAM.NonUMA) >> 20)
	out.RAMMiB = out.CommitMiB
	for _, v := range s.VRAMs {
		out.PerGPUMiB = append(out.PerGPUMiB, int(uint64(v.NonUMA)>>20)+overheadMiB)
	}
	return out
}

// Estimate runs the parser's llama.cpp estimate for a full GPU offload.
func Estimate(r Request) (Result, error) {
	f, err := gguf.ParseGGUFFile(r.Model, gguf.SkipLargeMetadata(), gguf.UseMMap())
	if err != nil {
		return Result{}, err
	}
	kvK, kvV := r.KVTypeK, r.KVTypeV
	if kvK == "" {
		kvK = r.KVType
	}
	if kvV == "" {
		kvV = r.KVType
	}
	kt, err := kvType(kvK)
	if err != nil {
		return Result{}, err
	}
	vt, err := kvType(kvV)
	if err != nil {
		return Result{}, err
	}
	roles := analyzeRoles(f, r.Ctx, kt, vt)
	opts := []gguf.GGUFRunEstimateOption{
		gguf.WithParallelSize(int32(max(r.Parallel, 1))),
		gguf.WithLLaMACppCacheKeyType(kt),
		gguf.WithLLaMACppCacheValueType(vt),
		gguf.WithOverriddenTensors(roles.LookupOverrides),
	}
	if r.Ctx > 0 {
		opts = append(opts, gguf.WithLLaMACppContextSize(int32(r.Ctx)))
	}
	if r.FlashAttn {
		opts = append(opts, gguf.WithFlashAttention())
	}
	overrides, cpuTensors := cpuOverrides(f.TensorInfos, r)
	if len(overrides) > 0 {
		opts = append(opts, gguf.WithOverriddenTensors(overrides))
	}
	if len(r.Split) > 1 {
		// The parser wants cumulative fractions: 60,40 -> 0.6,1.0.
		total := 0
		for _, s := range r.Split {
			total += s
		}
		if total <= 0 {
			return Result{}, fmt.Errorf("split adds up to %d", total)
		}
		var cum, acc float64
		fr := make([]float64, len(r.Split))
		for i, s := range r.Split {
			acc += float64(s)
			cum = acc / float64(total)
			fr[i] = cum
		}
		opts = append(opts, gguf.WithTensorSplitFraction(fr))
	}
	if r.MMProj != "" {
		pf, err := gguf.ParseGGUFFile(r.MMProj, gguf.SkipLargeMetadata(), gguf.UseMMap())
		if err != nil {
			return Result{}, fmt.Errorf("mmproj: %w", err)
		}
		// The projector runs with the model's flash-attention setting. Without
		// it, gguf-parser charges the vision encoder's full attention score
		// matrix: 5.4 GiB for Qwen3.8-27B's qwen3vl_merger, where llama.cpp
		// with -fa on reserves about 1.2 GiB (#130).
		var prjOpts []gguf.GGUFRunEstimateOption
		if r.FlashAttn {
			prjOpts = append(prjOpts, gguf.WithFlashAttention())
		}
		prj := pf.EstimateLLaMACppRun(prjOpts...)
		opts = append(opts, gguf.WithLLaMACppProjector(&prj))
	}

	e := f.EstimateLLaMACppRun(opts...)
	loadMode := normalizedLoadMode(r.LoadMode)
	// mmap and auto keep mapped tensor weights out of commit. none, dio and
	// mlock copy or pin them into the commit budget on Windows.
	mmap := loadMode == "" || loadMode == "auto" || loadMode == "mmap" || loadMode == "mmap+mlock"
	s := e.SummarizeItem(mmap, 0, 0)
	a := f.Architecture()
	out := Result{
		Arch: a.Architecture, Name: f.Metadata().Name,
		MaxCtx: int(a.MaximumContextLength), Layers: int(a.BlockCount), FullOnGPU: s.FullOffloaded,
		Parameters: f.Metadata().Parameters.String(), Type: a.Type, Quant: quantLabel(f),
		TensorRoles: roles.Roles, LookupMiB: roles.LookupMiB, LookupPatterns: roles.LookupPatterns,
		UnknownLargeTensors: roles.UnknownLarge, KV: roles.KV,
	}
	for _, v := range s.VRAMs {
		out.PerGPUMiB = append(out.PerGPUMiB, int(uint64(v.NonUMA)>>20)+overheadMiB)
	}
	out.CacheRamSet = r.CacheRamSet
	out.CacheRamMiB = effectiveCacheRam(r)
	out.MappedMiB = mappedMiB(f.TensorInfos, cpuTensors, mmap)
	hostCommitMiB := int(uint64(s.RAM.NonUMA) >> 20)
	if !mmap {
		// The parser's no-mmap estimate already includes CPU-side weights. Keep
		// the explicit branch here as a guard when a future parser reports those
		// tensors only through the CPU override accounting.
		hostCommitMiB = max(hostCommitMiB, out.MappedMiB)
		out.MappedMiB = 0
	}
	coefficient := commitVRAMCoefficient(r.Backend)
	for i, mib := range out.PerGPUMiB {
		if i < len(r.GPUShared) && r.GPUShared[i] {
			out.SharedMiB += mib
			continue
		}
		hostCommitMiB += int(math.Round(float64(mib) * coefficient))
	}
	hostCommitMiB += out.CacheRamMiB
	out.CommitMiB = hostCommitMiB
	if len(r.GPUVRAMMiB) > 0 {
		for i, mib := range out.PerGPUMiB {
			if (i >= len(r.GPUShared) || !r.GPUShared[i]) && i < len(r.GPUVRAMMiB) && mib > r.GPUVRAMMiB[i] {
				out.SharedMiB += mib - r.GPUVRAMMiB[i]
			}
		}
	}
	out.RAMMiB = out.CommitMiB + out.MappedMiB + out.SharedMiB
	return out, nil
}

func normalizedLoadMode(mode string) string {
	mode = strings.ToLower(strings.TrimSpace(mode))
	if mode == "" {
		return "auto"
	}
	return mode
}

func effectiveCacheRam(r Request) int {
	if r.CacheRamSet {
		return max(r.CacheRam, 0)
	}
	if r.CacheRam > 0 {
		return r.CacheRam
	}
	return llamaCppCacheRamMiB
}

func commitVRAMCoefficient(backend string) float64 {
	if value, ok := commitVRAMByBackend[strings.ToLower(strings.TrimSpace(backend))]; ok {
		return value
	}
	return commitVRAMDefault
}

type cpuTensor struct {
	Pattern *regexp.Regexp
	Bytes   uint64
}

func cpuOverrides(tensors []gguf.GGUFTensorInfo, r Request) ([]gguf.GGUFRunOverriddenTensor, []cpuTensor) {
	var patterns []cpuTensor
	add := func(pattern *regexp.Regexp) {
		if pattern == nil {
			return
		}
		for _, have := range patterns {
			if have.Pattern.String() == pattern.String() {
				return
			}
		}
		patterns = append(patterns, cpuTensor{Pattern: pattern})
	}
	if r.CPUExperts {
		add(expertTensorRE)
	} else if r.CPUExpertLayers > 0 {
		add(regexp.MustCompile(`(?i)^blk\.(` + layerAlternation(r.CPUExpertLayers) + `)\.ffn_(up|down|gate|gate_up)_(ch)?exps`))
	}
	for _, raw := range r.OverrideTensor {
		pattern, target, ok := strings.Cut(raw, "=")
		if !ok || !strings.EqualFold(strings.TrimSpace(target), "cpu") {
			continue
		}
		compiled, err := regexp.Compile(strings.TrimSpace(pattern))
		if err == nil {
			add(compiled)
		}
	}
	for i := range patterns {
		for _, tensor := range tensors {
			if patterns[i].Pattern.MatchString(tensor.Name) {
				patterns[i].Bytes += tensor.Bytes()
			}
		}
	}
	var overrides []gguf.GGUFRunOverriddenTensor
	for _, pattern := range patterns {
		overrides = append(overrides, gguf.GGUFRunOverriddenTensor{PatternRegex: pattern.Pattern, BufferType: "CPU"})
	}
	return overrides, patterns
}

func layerAlternation(n int) string {
	if n <= 0 {
		return "0"
	}
	parts := make([]string, n)
	for i := range parts {
		parts[i] = fmt.Sprint(i)
	}
	return strings.Join(parts, "|")
}

func mappedMiB(tensors []gguf.GGUFTensorInfo, cpuTensors []cpuTensor, mmap bool) int {
	if !mmap {
		return 0
	}
	var bytes uint64
	for _, tensor := range tensors {
		matched := lookupTensorRE.MatchString(tensor.Name)
		for _, cpu := range cpuTensors {
			if cpu.Pattern.MatchString(tensor.Name) {
				matched = true
				break
			}
		}
		if matched {
			bytes += tensor.Bytes()
		}
	}
	return int(bytes >> 20)
}

// ResolvedPath is the key used when mapped pages are shared between servers.
// Symlink resolution is best effort because a model can be on a removable or
// currently unavailable drive during import.
func ResolvedPath(path string) string {
	if path == "" {
		return "" // filepath.Abs would turn this into the working directory
	}
	if real, err := filepath.EvalSymlinks(path); err == nil {
		path = real
	}
	if abs, err := filepath.Abs(path); err == nil {
		path = abs
	}
	return filepath.Clean(path)
}

// MappedFile is the mapped-resident contribution for one model file.
type MappedFile struct {
	Path string
	MiB  int
}

// UniqueMappedMiB counts a mapped file once when several servers use it.
func UniqueMappedMiB(files []MappedFile) int {
	seen := map[string]bool{}
	total := 0
	for _, file := range files {
		path := ResolvedPath(file.Path)
		if path == "" || path == "." || seen[path] {
			continue
		}
		seen[path] = true
		total += max(file.MiB, 0)
	}
	return total
}

// quantLabel names a model's quantisation. It is the file's own label
// (general.file_type, e.g. "Q4_K_M") when that matches the tensor type
// holding most of the weights. Some files declare one type but store most
// weights in another: Unsloth's Inkling-2-Mini UD-Q4_K_XL says Q8_0, yet
// 10.7 of its 16.4 GiB are NVFP4 experts. Then the label comes from the
// tensors instead, e.g. "NVFP4 + Q8_0".
func quantLabel(f *gguf.GGUFFile) string {
	bytes := map[string]uint64{}
	for _, t := range f.TensorInfos {
		if t.Type == gguf.GGMLTypeF32 {
			continue // norms and biases, never "the" quantisation
		}
		bytes[t.Type.String()] += t.Bytes()
	}
	return mixLabel(f.Metadata().FileTypeDescriptor, bytes)
}

// mixLabel is quantLabel's rule, kept pure for tests. A second type is named
// when it holds at least a fifth of the weight bytes.
func mixLabel(declared string, bytes map[string]uint64) string {
	var total uint64
	types := make([]string, 0, len(bytes))
	for t, b := range bytes {
		if b == 0 {
			continue
		}
		total += b
		types = append(types, t)
	}
	if total == 0 {
		return declared
	}
	sort.Slice(types, func(i, j int) bool {
		if bytes[types[i]] != bytes[types[j]] {
			return bytes[types[i]] > bytes[types[j]]
		}
		return types[i] < types[j]
	})
	top := types[0]
	if declared != "" && quantFamily(declared) == quantFamily(top) {
		// Q4_K_M over mostly Q4_K, IQ3_M over mostly IQ3_S, IQ2_M over IQ2_S.
		return declared
	}
	if len(types) > 1 && bytes[types[1]]*5 >= total {
		return top + " + " + types[1]
	}
	return top
}

// quantFamily is a type's name up to its bit width: "IQ3_M" and "IQ3_S" ->
// "IQ3", "Q4_K_M" and "Q4_K" -> "Q4", "Q8_0" -> "Q8", "NVFP4" -> "NVFP4".
// llama.cpp's mixes (K-quant _S/_M/_L, IQ _M/_XS) store most weights in a
// type of the same family, so a family match means the file's label is right.
func quantFamily(s string) string {
	s = strings.ToUpper(s)
	for i, r := range s {
		if r >= '0' && r <= '9' {
			j := i
			for j < len(s) && s[j] >= '0' && s[j] <= '9' {
				j++
			}
			return s[:j]
		}
	}
	return s
}

// ExpertLayers returns a model's layer count and the MiB of expert weights
// in each layer (MoE "_exps" tensors), so callers can work out how much VRAM
// keeping N layers' experts on the CPU (llama.cpp -ncmoe/--n-cpu-moe) saves.
// Dense models return 0 MiB per layer.
func ExpertLayers(path string) (layers, perLayerMiB int, err error) {
	f, err := gguf.ParseGGUFFile(path, gguf.SkipLargeMetadata(), gguf.UseMMap())
	if err != nil {
		return 0, 0, err
	}
	layers = int(f.Architecture().BlockCount)
	var exps uint64
	for _, t := range f.TensorInfos {
		if strings.Contains(t.Name, "_exps") {
			exps += t.Bytes()
		}
	}
	if layers == 0 || exps == 0 {
		return layers, 0, nil
	}
	// Round down: claiming a little less is freed keeps the fit check cautious.
	return layers, int(exps / uint64(layers) >> 20), nil
}
