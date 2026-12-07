package configstore_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/packstring/packstring/internal/configstore"
	"github.com/packstring/packstring/internal/lanes"
)

func TestImportedConfigSaveWithNoEditsIsByteIdentical(t *testing.T) {
	src, err := os.ReadFile(filepath.Join("testdata", "import-large.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(path, src, 0o644); err != nil {
		t.Fatal(err)
	}
	store := configstore.New(path)
	doc, err := store.Load()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Save(doc.Text, doc.Hash); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(src) {
		t.Fatal("a no-edit import save changed the source bytes")
	}
}

func TestImportedFormEditTouchesOnlyThatModelEntry(t *testing.T) {
	src := "models:\n  chat:\n    cmd: |\n      llama-server --port ${PORT} --device Vulkan0 -m D:\\models\\chat.gguf -c 8192 # keep\n  shell:\n    cmd: powershell -File start.ps1\ngroups:\n  keep:\n    members: [chat, shell]\n"
	raw := `llama-server --port ${PORT} --device Vulkan0 -m D:\models\chat.gguf -c 8192 # keep`
	rewritten, err := lanes.Rewrite(raw, lanes.Tuning{Ctx: "16384"})
	if err != nil {
		t.Fatal(err)
	}
	got, err := configstore.SetValue(src, []string{"models", "chat", "cmd"}, rewritten)
	if err != nil {
		t.Fatal(err)
	}
	start := strings.Index(src, "  chat:")
	gotStart := strings.Index(got, "  chat:")
	if start < 0 || gotStart < 0 || got[:gotStart] != src[:start] {
		t.Fatal("editing chat changed text before the edited model")
	}
	if !strings.Contains(got[strings.Index(got, "  shell:"):], "cmd: powershell -File start.ps1") || !strings.Contains(got, "members: [chat, shell]") {
		t.Fatal("editing chat changed another model or routing")
	}
	if !strings.Contains(got, "-c 16384 # keep") || strings.Contains(got, "-c 8192 # keep") {
		t.Fatalf("chat command was not span-rewritten: %s", got)
	}
}
