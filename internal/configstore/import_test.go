package configstore

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAnalyzeImportKeepsHandWrittenShape(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("testdata", "import-large.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	summary, err := AnalyzeImport(string(b))
	if err != nil {
		t.Fatal(err)
	}
	if len(summary.Models) != 12 {
		t.Fatalf("models = %d, want 12", len(summary.Models))
	}
	if len(summary.Macros) != 3 || len(summary.Groups) != 1 || len(summary.Matrix) != 1 || len(summary.Peers) != 1 || len(summary.Hooks) != 1 {
		t.Fatalf("features = %+v", summary)
	}
	if !strings.Contains(summary.Models[0].Cmd, "setParamsByID") && summary.Models[0].Cmd == "" {
		t.Fatal("first model command was not read")
	}
}

func TestAnalyzeImportFindsNestedRouterFeatures(t *testing.T) {
	summary, err := AnalyzeImport(`models:
  chat:
    cmd: llama-server -m chat.gguf
routing:
  router:
    settings:
      groups:
        vision:
          members: [chat]
      matrix:
        - [chat, vision]
`)
	if err != nil {
		t.Fatal(err)
	}
	if len(summary.Groups) != 1 || summary.Groups[0] != "vision" {
		t.Fatalf("nested groups = %#v", summary.Groups)
	}
	if len(summary.Matrix) != 1 || summary.Matrix[0] != "chat, vision" {
		t.Fatalf("nested matrix = %#v", summary.Matrix)
	}
}
