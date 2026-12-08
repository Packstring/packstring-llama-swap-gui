package main

import (
	"strings"
	"testing"

	"github.com/packstring/packstring/internal/estimator"
	flagcatalogue "github.com/packstring/packstring/internal/flags"
)

func TestAddLookupFlagsUsesBuildCapabilities(t *testing.T) {
	cat := flagcatalogue.Parse("-ot, --override-tensor PATTERN\n--load-mode MODE\n-lzm, --lazy-mode MODE\n")
	var issues []string
	extra := addLookupFlags("--model m.gguf", estimator.Result{LookupPatterns: []string{"*per_layer_token_embd*"}}, BackendView{
		FlagsChecked: true, Flags: cat,
	}, func(level, message string) { issues = append(issues, level+": "+message) })
	if len(issues) != 0 {
		t.Fatalf("unexpected issues: %v", issues)
	}
	for _, want := range []string{"-ot per_layer_token_embd=CPU", "--lazy-mode on", "--load-mode mmap"} {
		if !strings.Contains(extra, want) {
			t.Errorf("lookup command %q does not contain %q", extra, want)
		}
	}
}

func TestAddLookupFlagsRejectsUnsupportedBuild(t *testing.T) {
	cat := flagcatalogue.Parse("--load-mode MODE\n")
	var got []string
	_ = addLookupFlags("", estimator.Result{LookupPatterns: []string{"*per_layer_token_embd*"}}, BackendView{
		FlagsChecked: true, Flags: cat,
	}, func(level, message string) { got = append(got, level+": "+message) })
	joined := strings.Join(got, "\n")
	if !strings.Contains(joined, "cannot keep lookup tables on the CPU") || !strings.Contains(joined, "cannot select lazy loading") {
		t.Fatalf("unsupported build message = %q", joined)
	}
}
