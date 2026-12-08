package tune

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/packstring/packstring/internal/gpu"
)

func testGPU(name string, free, head int) GPU {
	return GPU{Name: name, Identity: gpu.Identity{Name: name}, FreeMiB: free, Headroom: head, Known: true}
}

func TestClassifyTable(t *testing.T) {
	cases := []struct {
		name string
		in   RegimeInput
		want Regime
	}{
		{"dense", RegimeInput{EstimateMiB: []int{7000}, GPUs: []GPU{testGPU("x", 10000, 1000)}, FullOnGPU: true}, DenseFits},
		{"moe", RegimeInput{EstimateMiB: []int{11000}, GPUs: []GPU{testGPU("x", 10000, 1000)}, ExpertCount: 8, ExpertLayerMiB: 600}, MoESpill},
		{"deep moe spill", RegimeInput{EstimateMiB: []int{50000}, GPUs: []GPU{testGPU("x", 10000, 1000)}, ExpertCount: 8, ExpertLayers: 99, ExpertLayerMiB: 600}, MoESpill},
		{"does not fit", RegimeInput{EstimateMiB: []int{14000}, GPUs: []GPU{testGPU("x", 10000, 1000)}, FullOnGPU: false}, DoesNotFit},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := Classify(tc.in).Regime; got != tc.want {
				t.Fatalf("regime=%q want %q", got, tc.want)
			}
		})
	}
}

func TestGridIsSmallAndStable(t *testing.T) {
	got := Grid(GridInput{Seed: Candidate{TensorSplit: []int{60, 40}, Ubatch: 512}, Regime: DenseFits, GPUCount: 2, Supports: map[string]bool{"-ub": true}})
	if len(got) == 0 || len(got) > 12 {
		t.Fatalf("grid size=%d", len(got))
	}
	if got[0].Ubatch != 256 {
		t.Fatalf("first candidate=%+v", got[0])
	}
}

func TestMoESpillGridIncludesCacheSizes(t *testing.T) {
	got := Grid(GridInput{Seed: Candidate{Ubatch: 512}, Regime: MoESpill, GPUCount: 1, Supports: map[string]bool{"--moe-cache-mib": true}, ExpertBytesMiB: 1000, CacheMaxMiB: 4096})
	seen := map[int]bool{}
	for _, candidate := range got {
		seen[candidate.MoeCacheMiB] = candidate.MoeCacheSet
	}
	for _, value := range []int{0, 100, 4096} {
		if !seen[value] {
			t.Fatalf("cache candidate %d missing: %+v", value, got)
		}
	}
}

func TestCachePoolChargeFollowsSplit(t *testing.T) {
	gpus := []GPU{testGPU("a", 10000, 1000), testGPU("b", 8000, 500)}
	if got := CacheAllocation(1000, []int{60, 40}, 2); got[0] != 600 || got[1] != 400 {
		t.Fatalf("cache allocation=%v", got)
	}
	if got := ExpertAllocation(10, 100, []int{60, 40}, 2); got[0] != 600 || got[1] != 400 {
		t.Fatalf("expert allocation=%v", got)
	}
	if got := CachePoolLimitMiB([]int{7000, 5000}, gpus, []int{60, 40}, 0, 0); got != 3333 {
		t.Fatalf("cache pool limit=%d", got)
	}
	if got := CachePoolLimitMiB([]int{7000, 5000}, gpus, []int{60, 40}, 10, 100); got != 4333 {
		t.Fatalf("split-aware cache pool limit=%d", got)
	}
	if got := ApplyCacheCapacityDelta(map[string]int{"a": 1000, "b": 1000}, []string{"a", "b"}, []int{100, 100}, []int{600, 400}); got["a"] != 1500 || got["b"] != 1300 {
		t.Fatalf("capacity delta=%v", got)
	}
}

func TestScoresAndKeepRule(t *testing.T) {
	defaultScore, _ := ScoreRuns([]Run{{PromptTokS: 10, GenerationTokS: 20}, {PromptTokS: 12, GenerationTokS: 22}, {PromptTokS: 11, GenerationTokS: 21}})
	win, _ := ScoreRuns([]Run{{PromptTokS: 10, GenerationTokS: 24}, {PromptTokS: 11, GenerationTokS: 25}, {PromptTokS: 10, GenerationTokS: 24}})
	if defaultScore.GenerationTokS != 21 || defaultScore.GenerationNoise != 2 {
		t.Fatalf("default=%+v", defaultScore)
	}
	if ok, _ := Keep(defaultScore, win); !ok {
		t.Fatalf("expected win: default=%+v win=%+v", defaultScore, win)
	}
	lose, _ := ScoreRuns([]Run{{PromptTokS: 10, GenerationTokS: 22}, {PromptTokS: 10, GenerationTokS: 22}, {PromptTokS: 10, GenerationTokS: 22}})
	if ok, _ := Keep(defaultScore, lose); ok {
		t.Fatal("kept a result inside the noise band")
	}
}

func TestKeepRejectsLargePromptRegression(t *testing.T) {
	base := Score{PromptTokS: 1000, GenerationTokS: 20}
	candidate := Score{PromptTokS: 849, GenerationTokS: 40}
	if ok, _ := Keep(base, candidate); ok {
		t.Fatal("accepted a candidate with a prompt slowdown over 15%")
	}
}

func TestFingerprintStale(t *testing.T) {
	f := Fingerprint{BuildTag: "b1", Backend: "Vulkan", GPUIdentities: []gpu.Identity{{Name: "x"}}, OS: "windows", ModelPath: "m", ModelSize: 1, ModelMTime: time.Unix(1, 0)}
	if f.Stale(f) {
		t.Fatal("same fingerprint is stale")
	}
	g := f
	g.GPUIdentities = []gpu.Identity{{Name: "y"}}
	if !f.Stale(g) {
		t.Fatal("changed GPU identity was not stale")
	}
}

func TestQualityCheck(t *testing.T) {
	if ok, _ := QualityCheck("red red red red red red"); ok {
		t.Fatal("repeated reply passed")
	}
	if ok, _ := QualityCheck("red, green, blue"); !ok {
		t.Fatal("normal reply failed")
	}
}

func TestTaskOutputMatchAllowsLaterWordingDrift(t *testing.T) {
	if !TaskOutputMatch("The answer is blue. More detail follows.", "The answer is blue. The wording changed later.") {
		t.Fatal("rejected the same first sentence")
	}
	if TaskOutputMatch("The answer is blue.", "The answer is red.") {
		t.Fatal("accepted a different task answer")
	}
	if TaskOutputMatch("1. Red\n2. Blue", "1. Green\n2. Blue") {
		t.Fatal("accepted a different numbered answer")
	}
}

func TestExpectedMoeCacheCommitUsesMeasuredBackendRates(t *testing.T) {
	if got := ExpectedMoeCacheCommitMiB("CUDA", 4096); got != 20436 {
		t.Fatalf("CUDA commit rise=%d MiB", got)
	}
	if got := ExpectedMoeCacheCommitMiB("ROCm", 4096); got != 4286 {
		t.Fatalf("ROCm commit rise=%d MiB", got)
	}
}

func TestRenderQuotesOverrideTensor(t *testing.T) {
	got := Render(Candidate{TensorSplit: []int{60, 40}, MainGPU: 0, Ubatch: 512, OverrideTensor: []string{"blk.0=CUDA0", "blk.1=Vulkan0"}})
	want := `-ts 60,40 -mg 0 -ub 512 -ot "blk.0=CUDA0;blk.1=Vulkan0"`
	if join(got) != want {
		t.Fatalf("render=%q want %q", join(got), want)
	}
}

func TestFitParamsFixture(t *testing.T) {
	b, err := os.ReadFile("fixture_fit_params.txt")
	if err != nil {
		t.Fatal(err)
	}
	got := ParseFitParams(string(b))
	if len(got.TensorSplit) != 2 || got.TensorSplit[0] != 60 || got.MainGPU != 0 || len(got.OverrideTensor) != 2 {
		t.Fatalf("parsed=%+v", got)
	}
}

func TestHistoryApplyThenRollbackData(t *testing.T) {
	path := filepath.Join(t.TempDir(), "tune.json")
	h, err := OpenHistory(path)
	if err != nil {
		t.Fatal(err)
	}
	v := Version{PreviousCmd: "old", Cmd: "new", Flags: []string{"-ub", "512"}}
	if err := h.Add("model", v); err != nil {
		t.Fatal(err)
	}
	h2, err := OpenHistory(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := h.List("model"); len(got) != 1 || got[0].PreviousCmd != "old" {
		t.Fatalf("history=%+v", got)
	}
	if got := h2.List("model"); len(got) != 1 || got[0].Cmd != "new" {
		t.Fatalf("persisted history=%+v", got)
	}
	if got, err := h.RollbackCommand("model", 0); err != nil || got != "old" {
		t.Fatalf("rollback command=%q err=%v", got, err)
	}
}

func join(v []string) string {
	out := ""
	for i, s := range v {
		if i > 0 {
			out += " "
		}
		out += s
	}
	return out
}

type fakeRunner struct{ calls int }

func (r *fakeRunner) Run(ctx context.Context, c Candidate, _ int) (Run, error) {
	r.calls++
	if r.calls == 4 {
		return Run{}, context.Canceled
	}
	return Run{PromptTokS: 10, GenerationTokS: float64(20 + c.Ubatch/512), Output: "same"}, nil
}

func TestEngineCancellation(t *testing.T) {
	r := &fakeRunner{}
	_, err := (Engine{Runner: r, Repeats: 3}).Run(context.Background(), Candidate{Ubatch: 512}, []Candidate{{Ubatch: 1024}})
	if err != context.Canceled {
		t.Fatalf("error=%v", err)
	}
}

type oomRunner struct{}

func (oomRunner) Run(_ context.Context, c Candidate, _ int) (Run, error) {
	switch c.Ubatch {
	case 1024:
		return Run{}, errors.New("llama-server exited: out of memory")
	case 2048:
		return Run{PromptTokS: 100, GenerationTokS: 30, Output: "ready"}, nil
	}
	return Run{PromptTokS: 100, GenerationTokS: 20, Output: "ready"}, nil
}

func TestEngineSkipsAFailingCandidate(t *testing.T) {
	out, err := (Engine{Runner: oomRunner{}, Repeats: 3}).Run(context.Background(), Candidate{Ubatch: 512}, []Candidate{{Ubatch: 1024}, {Ubatch: 2048}})
	if err != nil || len(out.Skipped) != 1 || !out.Improved || out.Best.Ubatch != 2048 {
		t.Fatalf("out=%+v err=%v", out, err)
	}
}

type winningRunner struct{}

func (winningRunner) Run(_ context.Context, c Candidate, _ int) (Run, error) {
	gen := 20.0
	if c.Ubatch > 512 {
		gen = 24
	}
	return Run{PromptTokS: 100, GenerationTokS: gen, Output: "ready"}, nil
}

func TestEngineKeepsARealWin(t *testing.T) {
	out, err := (Engine{Runner: winningRunner{}, Repeats: 3}).Run(context.Background(), Candidate{Ubatch: 512}, []Candidate{{Ubatch: 1024}})
	if err != nil || !out.Improved || out.Best.Ubatch != 1024 {
		t.Fatalf("out=%+v err=%v", out, err)
	}
}

type cachedOutputRunner struct{}

func (cachedOutputRunner) Run(_ context.Context, c Candidate, _ int) (Run, error) {
	output := "1. Wrong answer"
	if c.MoeCacheMiB > 0 {
		output = "1. Cached answer"
	}
	return Run{PromptTokS: 100, GenerationTokS: 30, Output: output}, nil
}

func TestEngineChecksAnAlreadyCachedDefaultAgainstCacheFreeOutput(t *testing.T) {
	out, err := (Engine{Runner: cachedOutputRunner{}, Repeats: 3}).Run(context.Background(), Candidate{MoeCacheMiB: 4096, MoeCacheSet: true}, []Candidate{{MoeCacheMiB: 4096, MoeCacheSet: true}})
	if err != nil || len(out.Candidates) != 0 || len(out.Skipped) != 1 {
		t.Fatalf("out=%+v err=%v", out, err)
	}
}

func TestNilHistoryIsSafe(t *testing.T) {
	var h *History
	if h.List("m") != nil {
		t.Fatal("nil history listed versions")
	}
	if err := h.Add("m", Version{}); err == nil {
		t.Fatal("nil history accepted a version")
	}
	if _, err := h.RollbackCommand("m", 0); err == nil {
		t.Fatal("nil history returned a rollback command")
	}
}

func TestHistoryRollbackRejectsBadIndexAndListIsACopy(t *testing.T) {
	h, err := OpenHistory(filepath.Join(t.TempDir(), "tune.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := h.Add("model", Version{PreviousCmd: "old"}); err != nil {
		t.Fatal(err)
	}
	for _, index := range []int{-1, 1} {
		if _, err := h.RollbackCommand("model", index); err == nil {
			t.Errorf("RollbackCommand(%d) unexpectedly succeeded", index)
		}
	}
	versions := h.List("model")
	versions[0].PreviousCmd = "mutated"
	if got := h.List("model")[0].PreviousCmd; got != "old" {
		t.Fatalf("List exposed mutable history: %q", got)
	}
}

func TestNumberedListPeriodHandlesUTF8(t *testing.T) {
	for _, tc := range []struct {
		text string
		want bool
	}{
		{"1. First", true},
		{"Step 2. Next", true},
		{"à1. x", false},       // the byte before "1" is part of "à", not a space
		{"Item 3. next", true}, // em space after the period
		{"word. next", false},
		{"x . y", false},
	} {
		period := strings.Index(tc.text, ".")
		if got := numberedListPeriod(tc.text, period); got != tc.want {
			t.Errorf("%q: got %v, want %v", tc.text, got, tc.want)
		}
	}
}
