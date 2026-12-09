// Package llamaswap manages Packstring's verified llama-swap binary.
package llamaswap

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/packstring/packstring/internal/builds"
)

const DefaultAPI = "https://api.github.com/repos/mostlygeek/llama-swap"

type Asset struct {
	Name string `json:"name"`
	URL  string `json:"url"`
	Size int64  `json:"size"`
}

// Release is the installable Windows release selected from GitHub.
type Release struct {
	Version   string `json:"version"`
	Tag       string `json:"tag"`
	Published string `json:"published"`
	URL       string `json:"url"`
	Zip       Asset  `json:"zip"`
	Checksums Asset  `json:"checksums"`
}

var zipRE = regexp.MustCompile(`^llama-swap_([^/]+)_windows_amd64\.zip$`)

type githubRelease struct {
	Tag       string `json:"tag_name"`
	Published string `json:"published_at"`
	URL       string `json:"html_url"`
	Assets    []struct {
		Name string `json:"name"`
		URL  string `json:"browser_download_url"`
		Size int64  `json:"size"`
	} `json:"assets"`
}

// Latest reads release metadata only. It does not download a release asset.
func Latest(ctx context.Context, client *http.Client, api string) (Release, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(api, "/")+"/releases?per_page=20", nil)
	if err != nil {
		return Release{}, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "Packstring")
	resp, err := client.Do(req)
	if err != nil {
		return Release{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return Release{}, fmt.Errorf("GitHub: %s", resp.Status)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return Release{}, err
	}
	releases, err := ParseReleases(b)
	if err != nil {
		return Release{}, err
	}
	if len(releases) == 0 {
		return Release{}, errors.New("no llama-swap release has a Windows x64 zip and checksums")
	}
	return releases[0], nil
}

// ParseReleases selects valid releases and orders them newest first. Keeping
// this separate makes asset selection testable without a network.
func ParseReleases(data []byte) ([]Release, error) {
	var raw []githubRelease
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, err
	}
	var out []Release
	for _, r := range raw {
		for _, a := range r.Assets {
			m := zipRE.FindStringSubmatch(a.Name)
			if m == nil || !sameReleaseVersion(r.Tag, m[1]) {
				continue
			}
			checksumName := "llama-swap_" + m[1] + "_checksums.txt"
			matched := false
			for _, c := range r.Assets {
				if c.Name != checksumName {
					continue
				}
				out = append(out, Release{Version: m[1], Tag: r.Tag, Published: r.Published, URL: r.URL,
					Zip: Asset{Name: a.Name, URL: a.URL, Size: a.Size}, Checksums: Asset{Name: c.Name, URL: c.URL, Size: c.Size}})
				matched = true
				break
			}
			if matched {
				break
			}
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, aok := VersionNumber(out[i].Version)
		b, bok := VersionNumber(out[j].Version)
		if aok && bok && a != b {
			return a > b
		}
		return out[i].Version > out[j].Version
	})
	return out, nil
}

func sameReleaseVersion(tag, asset string) bool {
	return strings.TrimLeft(strings.TrimSpace(tag), "vV") == strings.TrimLeft(strings.TrimSpace(asset), "vV")
}

// ParseChecksums parses sha256sum output: "<hex>  <file>".
func ParseChecksums(data []byte) (map[string]string, error) {
	lines := strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n")
	out := map[string]string{}
	for _, line := range lines {
		fields := strings.Fields(line)
		if len(fields) < 2 || len(fields[0]) != 64 {
			continue
		}
		if _, err := hex.DecodeString(fields[0]); err != nil {
			continue
		}
		name := strings.TrimPrefix(strings.Join(fields[1:], " "), "*")
		out[filepath.Base(name)] = strings.ToLower(fields[0])
	}
	return out, nil
}

func ChecksumFor(data []byte, filename string) (string, error) {
	checksums, err := ParseChecksums(data)
	if err != nil {
		return "", err
	}
	want, ok := checksums[filepath.Base(filename)]
	if !ok {
		return "", fmt.Errorf("checksums file has no entry for %s", filename)
	}
	return want, nil
}

func VersionNumber(version string) (int, bool) {
	version = strings.TrimLeft(strings.TrimSpace(version), "vV")
	if version == "" {
		return 0, false
	}
	i := 0
	for i < len(version) && version[i] >= '0' && version[i] <= '9' {
		i++
	}
	if i == 0 {
		return 0, false
	}
	n, err := strconv.Atoi(version[:i])
	return n, err == nil
}

func CompareVersions(a, b string) (int, bool) {
	x, ok := VersionNumber(a)
	if !ok {
		return 0, false
	}
	y, ok := VersionNumber(b)
	if !ok {
		return 0, false
	}
	if x < y {
		return -1, true
	}
	if x > y {
		return 1, true
	}
	return 0, true
}

func allowedURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" {
		return false
	}
	host := strings.ToLower(u.Hostname())
	return host == "github.com" || host == "api.github.com" || strings.HasSuffix(host, ".githubusercontent.com")
}

// DownloadRelease downloads and verifies the zip, then stages only
// llama-swap.exe beside target as target.new. It never changes target.
func DownloadRelease(ctx context.Context, client *http.Client, rel Release, target string, progress func(done, total int64, stage string)) (string, error) {
	if !allowedURL(rel.Zip.URL) || !allowedURL(rel.Checksums.URL) {
		return "", errors.New("llama-swap release uses an unexpected download address")
	}
	if err := osMkdirAll(filepath.Dir(target)); err != nil {
		return "", err
	}
	work, err := osMkdirTemp(filepath.Dir(target), ".llama-swap-download-")
	if err != nil {
		return "", err
	}
	defer osRemoveAll(work)
	zipName, err := safeAssetName(rel.Zip.Name)
	if err != nil {
		return "", err
	}
	checksumName, err := safeAssetName(rel.Checksums.Name)
	if err != nil {
		return "", err
	}
	manifest := filepath.Join(work, checksumName)
	zipPath := filepath.Join(work, zipName)
	if progress != nil {
		progress(0, rel.Checksums.Size+rel.Zip.Size, "downloading checksums")
	}
	if _, err := builds.DownloadRaw(ctx, client, builds.Asset{Name: rel.Checksums.Name, URL: rel.Checksums.URL, Size: rel.Checksums.Size}, manifest, func(n int64) {
		if progress != nil {
			progress(n, rel.Checksums.Size+rel.Zip.Size, "downloading checksums")
		}
	}); err != nil {
		return "", err
	}
	checksum, err := ChecksumFor(readFile(manifest), rel.Zip.Name)
	if err != nil {
		return "", err
	}
	offset := rel.Checksums.Size
	if _, err := builds.Download(ctx, client, builds.Asset{Name: rel.Zip.Name, URL: rel.Zip.URL, Size: rel.Zip.Size, SHA256: checksum}, zipPath, func(n int64) {
		if progress != nil {
			progress(offset+n, offset+rel.Zip.Size, "downloading release")
		}
	}); err != nil {
		return "", err
	}
	stage := target + ".new"
	if err := extractExecutable(zipPath, stage); err != nil {
		return "", err
	}
	return stage, nil
}

func safeAssetName(name string) (string, error) {
	if name == "" || filepath.Base(name) != name || strings.ContainsAny(name, `/\\`) || name == "." || name == ".." {
		return "", fmt.Errorf("unsafe release asset name %q", name)
	}
	return name, nil
}

// These small variables keep filesystem effects injectable in tests without
// putting Windows-specific behavior into the release parser.
var (
	osMkdirAll  = mkdirAll
	osMkdirTemp = mkdirTemp
	osRemoveAll = removeAll
	readFile    = fileRead
)
