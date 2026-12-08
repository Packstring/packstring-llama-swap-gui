package lanes

import "testing"

func TestDefaultLoadMode(t *testing.T) {
	tests := []struct {
		name, wantMode, wantReason string
		in                         LoadModeInput
	}{
		{"fully gpu offloaded modern build", "dio", "dio: fully GPU-offloaded on a build that supports --load-mode", LoadModeInput{ModernSupported: true, FullyGPUOffload: true, ModelInfoKnown: true}},
		{"cpu experts", "mmap", "mmap: CPU experts keep weights in the page cache", LoadModeInput{ModernSupported: true, FullyGPUOffload: true, CPUExperts: true, ModelInfoKnown: true}},
		{"lookup table", "mmap", "mmap: lookup tables stay memory-mapped", LoadModeInput{ModernSupported: true, FullyGPUOffload: true, LookupTable: true, ModelInfoKnown: true}},
		{"partial offload", "mmap", "mmap: partial offload keeps CPU weights in the page cache", LoadModeInput{ModernSupported: true, FullyGPUOffload: false, ModelInfoKnown: true}},
		{"tight commit", "mmap", "mmap: commit headroom is tight; direct I/O copies CPU weights into committed host memory", LoadModeInput{ModernSupported: true, FullyGPUOffload: true, CommitTight: true, ModelInfoKnown: true}},
		{"old build", "mmap", "mmap: this build has no --load-mode support, so direct I/O is disabled", LoadModeInput{FullyGPUOffload: true, ModelInfoKnown: true}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mode, reason := DefaultLoadMode(tt.in)
			if mode != tt.wantMode || reason != tt.wantReason {
				t.Fatalf("DefaultLoadMode = %q, %q; want %q, %q", mode, reason, tt.wantMode, tt.wantReason)
			}
		})
	}
}
