package tune

import (
	"sort"
	"strings"

	"github.com/packstring/packstring/internal/gpu"
)

// BackendResult is the small, comparable part of one backend measurement.
// The runner and persistence types live in the main package and internal/bench.
type BackendResult struct {
	Backend        string
	Build          string
	PromptTokS     float64
	GenerationTokS float64
	QualityPass    bool
	MoeCacheMiB    int
	SingleVendor   bool
}

// SingleVendorBackend reports whether a backend is native to every selected
// adapter. Vulkan remains eligible for mixed-vendor splits, but a hot MoE
// cache is better compared on CUDA, ROCm, or SYCL when that native build is
// available.
func SingleVendorBackend(backend string, gpus []gpu.GPU) bool {
	if len(gpus) == 0 {
		return false
	}
	want := map[string]string{"cuda": "nvidia", "rocm": "amd", "hip": "amd", "sycl": "intel"}[backendKey(backend)]
	if want == "" {
		return false
	}
	for _, g := range gpus {
		if !strings.EqualFold(strings.TrimSpace(g.Vendor), want) {
			return false
		}
	}
	return true
}

// EligibleBackends returns the backend flavours that can drive every GPU in a
// lane. Vulkan is the common denominator; vendor-specific backends only apply
// when all selected adapters belong to that vendor.
func EligibleBackends(gpus []gpu.GPU, installed []string) []string {
	if len(gpus) == 0 {
		return nil
	}
	allowed := map[string]bool{"vulkan": true}
	vendor := strings.ToLower(strings.TrimSpace(gpus[0].Vendor))
	for _, g := range gpus[1:] {
		if strings.ToLower(strings.TrimSpace(g.Vendor)) != vendor {
			vendor = "mixed"
			break
		}
	}
	switch vendor {
	case "nvidia":
		allowed["cuda"] = true
	case "amd":
		allowed["rocm"] = true
	case "intel":
		allowed["sycl"] = true
	}
	seen := map[string]bool{}
	out := make([]string, 0, len(installed))
	for _, name := range installed {
		key := backendKey(name)
		if allowed[key] && !seen[key] {
			seen[key] = true
			out = append(out, canonicalBackend(key))
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		order := map[string]int{"Vulkan": 0, "CUDA": 1, "ROCm": 2, "SYCL": 3}
		return order[out[i]] < order[out[j]]
	})
	return out
}

// PickBackendWinner chooses only quality-passing results. Generation speed is
// the primary signal; prompt processing breaks an exact generation tie.
func PickBackendWinner(results []BackendResult) (BackendResult, bool) {
	cacheInUse := false
	for _, result := range results {
		if result.QualityPass && result.MoeCacheMiB > 0 {
			cacheInUse = true
			break
		}
	}
	preferSingleVendor := cacheInUse
	if preferSingleVendor {
		preferSingleVendor = false
		for _, result := range results {
			if result.QualityPass && result.MoeCacheMiB > 0 && result.SingleVendor {
				preferSingleVendor = true
				break
			}
		}
	}
	var best BackendResult
	found := false
	for _, result := range results {
		if !result.QualityPass || result.GenerationTokS <= 0 || result.PromptTokS <= 0 {
			continue
		}
		if preferSingleVendor && !result.SingleVendor {
			continue
		}
		if !found || result.GenerationTokS > best.GenerationTokS ||
			(result.GenerationTokS == best.GenerationTokS && result.PromptTokS > best.PromptTokS) {
			best, found = result, true
		}
	}
	return best, found
}

func backendKey(name string) string {
	name = strings.ToLower(strings.TrimSpace(name))
	if name == "hip" || name == "hip/rocm" {
		return "rocm"
	}
	return name
}

func canonicalBackend(key string) string {
	switch key {
	case "vulkan":
		return "Vulkan"
	case "cuda":
		return "CUDA"
	case "rocm":
		return "ROCm"
	case "sycl":
		return "SYCL"
	default:
		return key
	}
}
