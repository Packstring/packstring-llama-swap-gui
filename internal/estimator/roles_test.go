package estimator

import (
	"testing"

	gguf "github.com/gpustack/gguf-parser-go"
)

const testMiB = uint64(1 << 20)

func TestTensorRolesAndUnknownTables(t *testing.T) {
	f := fixtureFile("qwen35moe", []gguf.GGUFMetadataKV{
		uintKV("qwen35moe.block_count", 40),
		uintKV("qwen35moe.context_length", 32768),
		uintKV("qwen35moe.attention.head_count", 8),
		uintKV("qwen35moe.attention.head_count_kv", 2),
		uintKV("qwen35moe.attention.key_length", 512),
		uintKV("qwen35moe.attention.value_length", 128),
		uintKV("qwen35moe.full_attention_interval", 4),
		uintKV("qwen35moe.ssm.inner_size", 16384),
		uintKV("qwen35moe.ssm.state_size", 128),
		boolKV("qwen35moe.attention.causal", true),
	},
		gguf.GGUFTensorInfo{Name: "blk.0.per_layer_token_embd", NDimensions: 1, Dimensions: []uint64{10987 * testMiB / 4}, Type: gguf.GGMLTypeF32},
		gguf.GGUFTensorInfo{Name: "future_lookup_table", NDimensions: 1, Dimensions: []uint64{2048 * testMiB / 4}, Type: gguf.GGMLTypeF32},
	)
	got := analyzeRoles(f, 32768, gguf.GGMLTypeF16, gguf.GGMLTypeF16)
	if got.LookupMiB != 10987 {
		t.Fatalf("lookup table = %d MiB, want the #14 measurement 10,987 MiB", got.LookupMiB)
	}
	if len(got.LookupOverrides) != 1 || got.LookupPatterns[0] != "*per_layer_token_embd*" {
		t.Fatalf("lookup role = %#v, patterns %#v", got.LookupOverrides, got.LookupPatterns)
	}
	if len(got.UnknownLarge) != 1 || got.UnknownLarge[0].MiB != 2048 {
		t.Fatalf("unknown table = %#v, want one 2,048 MiB warning", got.UnknownLarge)
	}
	if got.KV.FullAttentionLayers != 10 || got.KV.RecurrentLayers != 30 {
		t.Fatalf("Qwen hybrid layer split = full %d recurrent %d, want 10/30", got.KV.FullAttentionLayers, got.KV.RecurrentLayers)
	}
	if got.KV.FullMiB < 800-80 || got.KV.FullMiB > 800+80 {
		t.Fatalf("Qwen full KV = %d MiB, want within 10%% of the #14 640 + 160 MiB lines", got.KV.FullMiB)
	}
	if got.KV.RecurrentMiB < 252-26 || got.KV.RecurrentMiB > 252+26 {
		t.Fatalf("Qwen recurrent state = %d MiB, want within 10%% of the #14 252 MiB line", got.KV.RecurrentMiB)
	}
}

func TestLayerKVSlidingAndSharedLayers(t *testing.T) {
	swaLayers := make([]bool, 40)
	for i := 20; i < len(swaLayers); i++ {
		swaLayers[i] = true
	}
	gemma := gguf.GGUFArchitecture{
		Architecture: "gemma4", Type: "model", BlockCount: 40, AttentionCausal: true,
		AttentionHeadCountKV: 8, AttentionKeyLength: 112, AttentionValueLength: 32,
		AttentionKeyLengthSWA: 512, AttentionValueLengthSWA: 288,
		AttentionSlidingWindow: 2048, AttentionSlidingWindowLayers: swaLayers,
	}
	g := layerKV(gemma, 32768, gguf.GGMLTypeF16, gguf.GGMLTypeF16)
	if g.FullMiB < 1440-144 || g.FullMiB > 1440+144 || g.SlidingMiB < 512-52 || g.SlidingMiB > 512+52 {
		t.Fatalf("Gemma SWA KV = full %d + sliding %d MiB, want within 10%% of #14 1,440 + 512", g.FullMiB, g.SlidingMiB)
	}

	shared := gemma
	shared.AttentionKVFromStartLayerCount = 20
	s := layerKV(shared, 32768, gguf.GGMLTypeF16, gguf.GGMLTypeF16)
	if s.FullAttentionLayers+s.SlidingWindowLayers != 20 {
		t.Fatalf("shared KV layers = %d, want 20", s.FullAttentionLayers+s.SlidingWindowLayers)
	}
}

func TestMeasuredHybridFamilies(t *testing.T) {
	t.Run("gemma3n PLE and shared SWA", func(t *testing.T) {
		layers := make([]bool, 40)
		for i := range layers {
			layers[i] = i%5 != 4
		}
		f := fixtureFile("gemma3n", nil,
			gguf.GGUFTensorInfo{Name: "blk.0.per_layer_token_embd", NDimensions: 1, Dimensions: []uint64{1968 * testMiB / 4}, Type: gguf.GGMLTypeF32})
		a := f.Architecture()
		a.BlockCount = 40
		a.AttentionCausal = true
		a.AttentionHeadCountKV = 8
		a.AttentionKeyLength = 64
		a.AttentionValueLength = 64
		a.AttentionKeyLengthSWA = 320
		a.AttentionValueLengthSWA = 320
		a.AttentionSlidingWindow = 512
		a.AttentionSlidingWindowLayers = layers
		a.AttentionKVFromStartLayerCount = 20
		got := layerKV(a, 32768, gguf.GGMLTypeF16, gguf.GGMLTypeF16)
		if got.FullMiB < 256-26 || got.FullMiB > 256+26 || got.SlidingMiB < 80-8 || got.SlidingMiB > 80+8 {
			t.Fatalf("Gemma 3n KV = full %d + sliding %d MiB, want within 10%% of #14 256 + 80", got.FullMiB, got.SlidingMiB)
		}
		roles := analyzeRoles(f, 32768, gguf.GGMLTypeF16, gguf.GGMLTypeF16)
		if roles.LookupMiB != 1968 {
			t.Fatalf("Gemma 3n PLE table = %d MiB, want the #14 measurement 1,968 MiB", roles.LookupMiB)
		}
	})

	t.Run("Qwen hybrid SSM", func(t *testing.T) {
		f := fixtureFile("qwen3next", nil)
		a := f.Architecture()
		a.BlockCount = 48
		a.AttentionCausal = true
		a.AttentionHeadCountKV = 8
		a.AttentionKeyLength = 128
		a.AttentionValueLength = 213
		a.FullAttentionInterval = 4
		a.AttentionHybrid = true
		a.SSMInnerSize = 8192
		a.SSMStateSize = 512
		a.SSMGroupCount = 8
		a.SSMConvolutionKernel = 4
		got := layerKV(a, 32768, gguf.GGMLTypeF16, gguf.GGMLTypeF16)
		if got.FullMiB < 2048-205 || got.FullMiB > 2048+205 {
			t.Fatalf("Qwen full KV = %d MiB, want within 10%% of the #14 measurement 2,048 MiB", got.FullMiB)
		}
		if got.RecurrentMiB < 599-60 || got.RecurrentMiB > 599+60 {
			t.Fatalf("Qwen recurrent state = %d MiB, want within 10%% of the #14 measurement 599 MiB", got.RecurrentMiB)
		}
	})
}

func fixtureFile(arch string, metadata []gguf.GGUFMetadataKV, tensors ...gguf.GGUFTensorInfo) *gguf.GGUFFile {
	return &gguf.GGUFFile{Header: gguf.GGUFHeader{MetadataKV: append([]gguf.GGUFMetadataKV{
		stringKV("general.architecture", arch),
	}, metadata...)}, TensorInfos: tensors}
}

func stringKV(key, value string) gguf.GGUFMetadataKV {
	return gguf.GGUFMetadataKV{Key: key, ValueType: gguf.GGUFMetadataValueTypeString, Value: value}
}

func uintKV(key string, value uint32) gguf.GGUFMetadataKV {
	return gguf.GGUFMetadataKV{Key: key, ValueType: gguf.GGUFMetadataValueTypeUint32, Value: value}
}

func boolKV(key string, value bool) gguf.GGUFMetadataKV {
	return gguf.GGUFMetadataKV{Key: key, ValueType: gguf.GGUFMetadataValueTypeBool, Value: value}
}
