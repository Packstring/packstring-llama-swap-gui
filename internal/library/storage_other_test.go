//go:build !windows

package library

import "testing"

func TestStorageForPathIsUnknownOffWindows(t *testing.T) {
	got := StorageForPath("/models/model.gguf")
	if got.Kind != StorageUnknown || got.Bus != "unknown" {
		t.Fatalf("non-Windows storage = %+v", got)
	}
}
