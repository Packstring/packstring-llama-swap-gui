package llamaswap

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func zipBytes(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var b bytes.Buffer
	w := zip.NewWriter(&b)
	for name, text := range files {
		f, err := w.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = f.Write([]byte(text))
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestParseReleasesSelectsWindowsZipAndChecksums(t *testing.T) {
	data := `[
  {"tag_name":"v280","html_url":"https://github.com/mostlygeek/llama-swap/releases/tag/v280","assets":[
    {"name":"llama-swap_280_windows_amd64.zip","browser_download_url":"https://github.com/a.zip","size":10},
    {"name":"llama-swap_280_checksums.txt","browser_download_url":"https://github.com/a.txt","size":20}]},
  {"tag_name":"v279","assets":[{"name":"llama-swap_279_windows_arm64.zip","browser_download_url":"https://github.com/a.zip"}]}
]`
	releases, err := ParseReleases([]byte(data))
	if err != nil || len(releases) != 1 {
		t.Fatalf("releases = %#v, %v", releases, err)
	}
	if releases[0].Version != "280" || releases[0].Checksums.Name != "llama-swap_280_checksums.txt" {
		t.Fatalf("release = %#v", releases[0])
	}
}

func TestChecksumParsingRequiresTheNamedLine(t *testing.T) {
	digest := strings.Repeat("a", 64)
	got, err := ChecksumFor([]byte(digest+"  llama-swap_280_windows_amd64.zip\n"), "llama-swap_280_windows_amd64.zip")
	if err != nil || got != digest {
		t.Fatalf("checksum = %q, %v", got, err)
	}
	if _, err := ChecksumFor([]byte(digest+"  other.zip\n"), "llama-swap_280_windows_amd64.zip"); err == nil {
		t.Fatal("missing checksum line was accepted")
	}
	if _, err := ChecksumFor([]byte("not-a-digest  llama-swap_280_windows_amd64.zip\n"), "llama-swap_280_windows_amd64.zip"); err == nil {
		t.Fatal("invalid digest was accepted")
	}
}

func TestExtractExecutableRejectsUnsafeEntriesAndOnlyWritesExecutable(t *testing.T) {
	dir := t.TempDir()
	unsafe := filepath.Join(dir, "unsafe.zip")
	if err := os.WriteFile(unsafe, zipBytes(t, map[string]string{"../escape.txt": "x", "llama-swap.exe": "bad"}), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := extractExecutable(unsafe, filepath.Join(dir, "llama-swap.exe.new")); err == nil {
		t.Fatal("unsafe zip was accepted")
	}

	safe := filepath.Join(dir, "safe.zip")
	if err := os.WriteFile(safe, zipBytes(t, map[string]string{"folder/llama-swap.exe": "good", "README.txt": "ignored"}), 0o600); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(dir, "llama-swap.exe.new")
	if err := extractExecutable(safe, target); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(target)
	if string(b) != "good" {
		t.Fatalf("extracted %q", b)
	}
}

func TestDownloadReleaseVerifiesAndStagesOnlyTheExecutable(t *testing.T) {
	archive := zipBytes(t, map[string]string{"bin/llama-swap.exe": "new", "README.txt": "ignored"})
	digest := sha256.Sum256(archive)
	checksums := []byte(hex.EncodeToString(digest[:]) + "  llama-swap_280_windows_amd64.zip\n")
	clientFor := func(manifest []byte) *http.Client {
		return &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			body := checksums
			if !strings.HasSuffix(r.URL.Path, ".zip") {
				body = manifest
			}
			if strings.HasSuffix(r.URL.Path, ".zip") {
				body = archive
			}
			return &http.Response{StatusCode: http.StatusOK, Status: "200 OK", Body: io.NopCloser(bytes.NewReader(body)), Header: make(http.Header)}, nil
		})}
	}
	rel := Release{Version: "280", Zip: Asset{Name: "llama-swap_280_windows_amd64.zip", URL: "https://github.com/mostlygeek/llama-swap/releases/download/v280/llama-swap_280_windows_amd64.zip", Size: int64(len(archive))}, Checksums: Asset{Name: "llama-swap_280_checksums.txt", URL: "https://github.com/mostlygeek/llama-swap/releases/download/v280/llama-swap_280_checksums.txt", Size: int64(len(checksums))}}
	target := filepath.Join(t.TempDir(), "llama-swap.exe")
	stage, err := DownloadRelease(t.Context(), clientFor(checksums), rel, target, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(target); !os.IsNotExist(err) {
		t.Fatalf("download changed installed target: %v", err)
	}
	got, err := os.ReadFile(stage)
	if err != nil || string(got) != "new" {
		t.Fatalf("staged executable = %q, err=%v", got, err)
	}

	wrong := []byte(strings.Repeat("0", 64) + "  llama-swap_280_windows_amd64.zip\n")
	if _, err := DownloadRelease(t.Context(), clientFor(wrong), rel, filepath.Join(t.TempDir(), "llama-swap.exe"), nil); err == nil {
		t.Fatal("checksum mismatch was accepted")
	}
}
