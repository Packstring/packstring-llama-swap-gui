package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/packstring/packstring/internal/llamaswap"
	"github.com/packstring/packstring/internal/logstore"
	"github.com/packstring/packstring/internal/service"
	"github.com/packstring/packstring/internal/supervisor"
)

type LlamaSwapReleaseView struct {
	Version   string `json:"version"`
	Tag       string `json:"tag"`
	URL       string `json:"url"`
	Published string `json:"published"`
}

type LlamaSwapInfo struct {
	Path             string `json:"path"`
	InstalledVersion string `json:"installedVersion"`
	Compatibility    string `json:"compatibility"`
	VersionWarning   string `json:"versionWarning"`
	BackupAvailable  bool   `json:"backupAvailable"`
	// ManagedBy is "winget" or "Scoop" when a package manager owns the file;
	// Packstring then leaves updates and rollback to that package manager.
	ManagedBy       string                `json:"managedBy"`
	UpdateAvailable bool                  `json:"updateAvailable"`
	Latest          *LlamaSwapReleaseView `json:"latest,omitempty"`
}

func releaseView(r llamaswap.Release) LlamaSwapReleaseView {
	return LlamaSwapReleaseView{Version: r.Version, Tag: r.Tag, URL: r.URL, Published: r.Published}
}

func (s *SupervisorService) LlamaSwapInfo() LlamaSwapInfo {
	s.mu.Lock()
	path, version, latest := s.binary, s.version, s.latestLlamaSwap
	s.mu.Unlock()
	if path != "" && version == "" {
		version, _ = supervisor.Version(path)
	}
	view := LlamaSwapInfo{Path: path, InstalledVersion: normalizeVersion(version)}
	if version != "" {
		view.Compatibility = llamaswap.Compatibility(version)
		view.VersionWarning = llamaswap.VersionWarning(version)
	}
	view.ManagedBy = llamaswap.ManagedBy(path)
	if path != "" && view.ManagedBy == "" {
		_, err := os.Stat(path + ".bak")
		view.BackupAvailable = err == nil
	}
	if latest != nil {
		latestView := releaseView(*latest)
		view.Latest = &latestView
		view.UpdateAvailable = view.ManagedBy == "" && version != "" && llamaswap.IsNewer(latest.Version, version)
	}
	return view
}

// CheckLlamaSwap contacts GitHub only after the user asks to check.
func (s *SupervisorService) CheckLlamaSwap() (LlamaSwapReleaseView, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	rel, err := llamaswap.Latest(ctx, downloadClient, llamaswap.DefaultAPI)
	if err != nil {
		return LlamaSwapReleaseView{}, err
	}
	s.mu.Lock()
	s.latestLlamaSwap = &rel
	s.mu.Unlock()
	return releaseView(rel), nil
}

func llamaSwapInstallPath() (string, error) {
	root, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(root, "Packstring", "llama-swap", "llama-swap.exe"), nil
}

func (s *SupervisorService) selectedLlamaSwap() (llamaswap.Release, string, error) {
	s.mu.Lock()
	rel := s.latestLlamaSwap
	binary := s.binary
	remote := s.remote
	s.mu.Unlock()
	if rel == nil {
		return llamaswap.Release{}, "", errors.New("check for a llama-swap release before downloading")
	}
	if remote != nil && binary == "" {
		return llamaswap.Release{}, "", service.ErrReloadNeedsReinstall
	}
	if by := llamaswap.ManagedBy(binary); by != "" {
		return llamaswap.Release{}, "", fmt.Errorf("this llama-swap was installed with %s; update it with %s", by, by)
	}
	if binary == "" {
		var err error
		binary, err = llamaSwapInstallPath()
		if err != nil {
			return llamaswap.Release{}, "", err
		}
	}
	return *rel, binary, nil
}

func (s *SupervisorService) stageLlamaSwap(rel llamaswap.Release, target string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Minute)
	defer cancel()
	return llamaswap.DownloadRelease(ctx, downloadClient, rel, target, func(done, total int64, stage string) {
		logEvent("", logstore.Info, "llama-swap: %s (%d/%d bytes)", stage, done, total)
	})
}

func (s *SupervisorService) LlamaSwapInstall() error {
	s.saving.Lock()
	defer s.saving.Unlock()
	rel, target, err := s.selectedLlamaSwap()
	if err != nil {
		return err
	}
	if _, err := os.Stat(target); err == nil {
		return errors.New("llama-swap is already installed; use Update")
	}
	stage, err := s.stageLlamaSwap(rel, target)
	if err != nil {
		return err
	}
	if err := os.Rename(stage, target); err != nil {
		_ = os.Remove(stage)
		return err
	}
	if _, err := s.settings.update(func(set *Settings) { set.LlamaSwapPath = target }); err != nil {
		return err
	}
	s.rebuild()
	return nil
}

func (s *SupervisorService) llamaSwapHealth(ctx context.Context, target, expected string) error {
	s.mu.Lock()
	sup := s.sup
	s.mu.Unlock()
	if sup == nil {
		return errors.New("llama-swap supervisor is unavailable")
	}
	url := sup.Status().URL
	if url == "" {
		return errors.New("llama-swap has no listen URL")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(url, "/")+"/v1/models", nil)
	if err != nil {
		return err
	}
	resp, err := (&http.Client{Timeout: 5 * time.Second}).Do(req)
	if err != nil {
		return err
	}
	resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("/v1/models returned %s", resp.Status)
	}
	got, err := supervisor.Version(target)
	if err != nil {
		return err
	}
	if c, ok := llamaswap.CompareVersions(got, expected); !ok || c != 0 {
		return fmt.Errorf("llama-swap reported version %q, want %q", got, expected)
	}
	return nil
}

func (s *SupervisorService) updateLlamaSwapRemote(ctx context.Context, rel llamaswap.Release, target string) error {
	client := s.serviceClient()
	if client == nil {
		return service.ErrUnavailable
	}
	status, err := client.StatusInfo(ctx)
	if err != nil {
		return err
	}
	if status.Binary == "" || !strings.EqualFold(filepath.Clean(status.Binary), filepath.Clean(target)) {
		return service.ErrReloadNeedsReinstall
	}
	if err := service.GrantServiceUpdateAccess(target); err != nil {
		return fmt.Errorf("service cannot update the existing llama-swap folder: %w", err)
	}
	stage, err := s.stageLlamaSwap(rel, target)
	if err != nil {
		return err
	}
	if err := client.UpdateLlamaSwap(ctx, stage, rel.Version); err != nil {
		// The service owns cleanup after a failed or rolled-back swap. A
		// leftover stage is harmless but should not become a second update.
		_ = os.Remove(stage)
		return err
	}
	s.mu.Lock()
	s.version = rel.Version
	s.mu.Unlock()
	return nil
}

func (s *SupervisorService) LlamaSwapUpdate() error {
	s.saving.Lock()
	defer s.saving.Unlock()
	rel, target, err := s.selectedLlamaSwap()
	if err != nil {
		return err
	}
	if _, err := os.Stat(target); err != nil {
		return errors.New("llama-swap is not installed; use Install")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Minute)
	defer cancel()
	if client := s.serviceClient(); client != nil {
		return s.updateLlamaSwapRemote(ctx, rel, target)
	}
	stage, err := s.stageLlamaSwap(rel, target)
	if err != nil {
		return err
	}
	s.mu.Lock()
	sup := s.sup
	s.mu.Unlock()
	if sup == nil {
		return errors.New("llama-swap supervisor is unavailable")
	}
	err = llamaswap.Update(llamaswap.Hooks{
		Stop:    func() error { return sup.Stop(ctx) },
		Swap:    func() error { return llamaswap.SwapFile(stage, target) },
		Start:   func() error { return sup.Start(ctx) },
		Health:  func() error { return s.llamaSwapHealth(ctx, target, rel.Version) },
		Restore: func() error { return llamaswap.RestoreBackup(target) },
	})
	if err != nil {
		return err
	}
	s.mu.Lock()
	s.version = rel.Version
	s.versionWarning = llamaswap.VersionWarning(rel.Version)
	s.mu.Unlock()
	s.emit()
	return nil
}

func (s *SupervisorService) LlamaSwapRollback() error {
	s.saving.Lock()
	defer s.saving.Unlock()
	s.mu.Lock()
	target, sup := s.binary, s.sup
	s.mu.Unlock()
	if target == "" {
		return errors.New("llama-swap is not installed")
	}
	if by := llamaswap.ManagedBy(target); by != "" {
		return fmt.Errorf("this llama-swap was installed with %s; roll it back with %s", by, by)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	if client := s.serviceClient(); client != nil {
		return client.RollbackLlamaSwap(ctx)
	}
	if sup == nil {
		return errors.New("llama-swap supervisor is unavailable")
	}
	if err := llamaswap.Rollback(llamaswap.Hooks{
		Stop:    func() error { return sup.Stop(ctx) },
		Swap:    func() error { return nil },
		Start:   func() error { return sup.Start(ctx) },
		Health:  func() error { return nil },
		Restore: func() error { return llamaswap.RestoreBackup(target) },
	}); err != nil {
		return err
	}
	version, _ := supervisor.Version(target)
	s.mu.Lock()
	s.version = version
	s.versionWarning = llamaswap.VersionWarning(version)
	s.mu.Unlock()
	s.emit()
	return nil
}
