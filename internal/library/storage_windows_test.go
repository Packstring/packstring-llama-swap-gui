//go:build windows

package library

import "testing"

func TestStorageForPathUNCIsNetwork(t *testing.T) {
	got := StorageForPath(`\\server\share\model.gguf`)
	if got.Kind != StorageNetwork || !got.Network || got.Bus != "network" {
		t.Fatalf("UNC storage = %+v", got)
	}
}
