package llamaswap

import (
	"archive/zip"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
)

const maxExtractedBytes uint64 = 256 << 20

func mkdirAll(path string) error                    { return os.MkdirAll(path, 0o755) }
func mkdirTemp(dir, pattern string) (string, error) { return os.MkdirTemp(dir, pattern) }
func removeAll(path string) error                   { return os.RemoveAll(path) }
func fileRead(path string) []byte                   { b, _ := os.ReadFile(path); return b }

func extractExecutable(zipPath, target string) error {
	r, err := zip.OpenReader(zipPath)
	if err != nil {
		return err
	}
	defer r.Close()
	var found *zip.File
	for _, f := range r.File {
		name, err := safeEntry(f.Name)
		if err != nil {
			return err
		}
		if f.FileInfo().Mode()&os.ModeSymlink != 0 || f.FileInfo().Mode()&os.ModeType != 0 && !f.FileInfo().IsDir() {
			return fmt.Errorf("unsupported special file in zip: %s", f.Name)
		}
		if !f.FileInfo().IsDir() && strings.EqualFold(path.Base(name), "llama-swap.exe") {
			if found != nil {
				return errors.New("zip contains more than one llama-swap.exe")
			}
			found = f
		}
	}
	if found == nil {
		return errors.New("the download has no llama-swap.exe")
	}
	if found.UncompressedSize64 > maxExtractedBytes {
		return errors.New("llama-swap.exe is too large")
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return err
	}
	out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		return err
	}
	rc, err := found.Open()
	if err != nil {
		out.Close()
		return err
	}
	_, copyErr := io.Copy(out, io.LimitReader(rc, int64(maxExtractedBytes)+1))
	rc.Close()
	closeErr := out.Close()
	if copyErr != nil || closeErr != nil {
		_ = os.Remove(target)
		if copyErr != nil {
			return copyErr
		}
		return closeErr
	}
	return nil
}

func safeEntry(name string) (string, error) {
	name = strings.ReplaceAll(name, `\`, "/")
	if name == "" || strings.HasPrefix(name, "/") || (len(name) > 1 && name[1] == ':') {
		return "", fmt.Errorf("unsafe path in zip: %s", name)
	}
	for _, part := range strings.Split(name, "/") {
		if part == ".." {
			return "", fmt.Errorf("unsafe path in zip: %s", name)
		}
	}
	clean := path.Clean(name)
	if clean == "." || strings.HasPrefix(clean, "../") || strings.HasPrefix(clean, "/") {
		return "", fmt.Errorf("unsafe path in zip: %s", name)
	}
	return clean, nil
}

// SwapFile preserves the installed binary as target.bak before placing stage.
func SwapFile(stage, target string) error {
	if filepath.Clean(stage) == filepath.Clean(target) {
		return errors.New("staged and installed paths are the same")
	}
	if _, err := os.Stat(stage); err != nil {
		return fmt.Errorf("staged llama-swap: %w", err)
	}
	// os.Rename replaces an existing .bak (MoveFileEx with
	// MOVEFILE_REPLACE_EXISTING on Windows). If the second rename fails, the
	// caller's Restore hook puts the backup back.
	backup := target + ".bak"
	if _, err := os.Stat(target); err == nil {
		if err := os.Rename(target, backup); err != nil {
			return err
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return os.Rename(stage, target)
}

// RestoreBackup puts target.bak back at target. The caller must have obtained
// the user's confirmation for a manual rollback.
func RestoreBackup(target string) error {
	backup := target + ".bak"
	if _, err := os.Stat(backup); err != nil {
		return errors.New("no llama-swap backup is available")
	}
	return os.Rename(backup, target)
}

func SHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
