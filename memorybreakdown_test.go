package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPreviewMemoryBreakdownRaisesExistingVerbosity(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	current := "models:\n  chat:\n    cmd: |\n      llama-server --model m.gguf --verbosity 2\n"
	if err := writeTestFile(path, current); err != nil {
		t.Fatal(err)
	}
	settings := &settingsStore{path: filepath.Join(dir, "settings.json"), s: Settings{ConfigPath: path}}
	m := NewModelsService(settings, NewSupervisorService(settings), nil, nil, nil)
	preview, err := m.PreviewMemoryBreakdown("chat")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(preview.Text, "--verbosity 4") {
		t.Fatalf("preview did not raise verbosity:\n%s", preview.Text)
	}
	if len(preview.Notes) != 1 || !strings.Contains(preview.Notes[0], "next load") || !strings.Contains(preview.Notes[0], "250") {
		t.Fatalf("preview notes = %v", preview.Notes)
	}
}

func TestPreviewMemoryBreakdownRefusesNonLlamaModel(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	if err := writeTestFile(path, "models:\n  chat:\n    cmd: koboldcpp --model m.gguf\n"); err != nil {
		t.Fatal(err)
	}
	settings := &settingsStore{path: filepath.Join(dir, "settings.json"), s: Settings{ConfigPath: path}}
	m := NewModelsService(settings, NewSupervisorService(settings), nil, nil, nil)
	if _, err := m.PreviewMemoryBreakdown("chat"); err == nil {
		t.Fatal("non-llama model was accepted")
	}
}

func writeTestFile(path, text string) error {
	return os.WriteFile(path, []byte(text), 0o644)
}
