package main

import (
	"path/filepath"
	"testing"
)

// Models that were in config.yaml before adoption existed keep their forms;
// adding a model first must not leave the older ones unadopted.
func TestSeedAdoptedKeepsExistingModels(t *testing.T) {
	st := &settingsStore{path: filepath.Join(t.TempDir(), "settings.json"), s: Settings{}}
	m := &ModelsService{st: st}
	src := "models:\n  old-a:\n    cmd: llama-server -m a.gguf\n  old-b:\n    cmd: llama-server -m b.gguf\n"
	if err := m.seedAdopted(src); err != nil {
		t.Fatal(err)
	}
	got := st.get().AdoptedModels
	if !got["old-a"] || !got["old-b"] {
		t.Fatalf("existing models not adopted: %v", got)
	}
	// Seeding happens once: a later import's models stay unadopted.
	if err := m.seedAdopted("models:\n  imported:\n    cmd: llama-server -m c.gguf\n"); err != nil {
		t.Fatal(err)
	}
	if st.get().AdoptedModels["imported"] {
		t.Fatal("a later config must not be adopted automatically")
	}
}
