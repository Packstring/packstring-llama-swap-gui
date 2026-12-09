package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"sync"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/packstring/packstring/internal/logstore"
	"github.com/packstring/packstring/internal/updates"
)

const (
	latestPackstringReleaseURL = "https://api.github.com/repos/Packstring/packstring-llama-swap-gui/releases/latest"
	packstringReleaseURL       = "https://github.com/Packstring/packstring-llama-swap-gui/releases"
	updateCheckInterval        = 24 * time.Hour
	// updateDuePoll only decides whether the daily check is due; it makes no
	// request by itself, so a long-running app checks about 24h after the last one.
	updateDuePoll = time.Hour
)

type updateRelease struct {
	Tag        string `json:"tag_name"`
	URL        string `json:"html_url"`
	Draft      bool   `json:"draft"`
	Prerelease bool   `json:"prerelease"`
}

type releaseFetcher interface {
	Fetch(context.Context, string) (updateRelease, error)
}

type githubReleaseFetcher struct {
	client *http.Client
	url    string
}

func (f githubReleaseFetcher) Fetch(ctx context.Context, userAgent string) (updateRelease, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, f.url, nil)
	if err != nil {
		return updateRelease{}, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", userAgent)
	resp, err := f.client.Do(req)
	if err != nil {
		return updateRelease{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return updateRelease{}, fmt.Errorf("GitHub: %s", resp.Status)
	}
	var release updateRelease
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&release); err != nil {
		return updateRelease{}, err
	}
	if release.Draft || release.Prerelease {
		return updateRelease{}, nil
	}
	return release, nil
}

// UpdateInfo is the release offer and the settings status shown by the UI.
type UpdateInfo struct {
	Enabled        bool   `json:"enabled"`
	Available      bool   `json:"available"`
	Version        string `json:"version"`
	ReleaseURL     string `json:"releaseUrl"`
	PackageManager string `json:"packageManager"`
	Command        string `json:"command"`
	LastCheckedAt  string `json:"lastCheckedAt"`
}

// UpdateService checks the public Packstring release record when the user has
// opted in. It never downloads or installs a release.
type UpdateService struct {
	settings *settingsStore
	fetcher  releaseFetcher
	now      func() time.Time

	mu      sync.Mutex
	release updateRelease
	checkMu sync.Mutex
	cancel  context.CancelFunc
	wg      sync.WaitGroup
}

func NewUpdateService(settings *settingsStore) *UpdateService {
	return &UpdateService{
		settings: settings,
		fetcher:  githubReleaseFetcher{client: &http.Client{Timeout: 10 * time.Second}, url: latestPackstringReleaseURL},
		now:      time.Now,
	}
}

func (s *UpdateService) ServiceStartup(ctx context.Context, _ application.ServiceOptions) error {
	s.ServiceShutdown()
	checkCtx, cancel := context.WithCancel(ctx)
	s.mu.Lock()
	s.cancel = cancel
	s.mu.Unlock()
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		timer := time.NewTimer(2 * time.Second)
		defer timer.Stop()
		select {
		case <-timer.C:
			s.checkDue(checkCtx)
		case <-checkCtx.Done():
			return
		}
		ticker := time.NewTicker(updateDuePoll)
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				s.checkDue(checkCtx)
			case <-checkCtx.Done():
				return
			}
		}
	}()
	return nil
}

func (s *UpdateService) ServiceShutdown() error {
	s.mu.Lock()
	cancel := s.cancel
	s.cancel = nil
	s.mu.Unlock()
	if cancel != nil {
		cancel()
		s.wg.Wait()
	}
	return nil
}

// Info returns the latest cached offer. It performs no network request.
func (s *UpdateService) Info() UpdateInfo {
	set := s.settings.get()
	s.mu.Lock()
	release := s.release
	s.mu.Unlock()
	info := UpdateInfo{Enabled: set.UpdateCheckEnabled, LastCheckedAt: formatUpdateTime(set.UpdateLastCheckedAt)}
	if release.Draft || release.Prerelease || !updates.IsNewerRelease(release.Tag, packstringVersion) || release.Tag == set.UpdateCheckDismissedVersion {
		return info
	}
	info.Available = true
	info.Version = release.Tag
	info.ReleaseURL = release.URL
	if info.ReleaseURL == "" {
		info.ReleaseURL = packstringReleaseURL + "/tag/" + release.Tag
	}
	info.PackageManager = packageManagerForUpdate()
	info.Command = updateCommand(info.PackageManager)
	return info
}

// CheckNow is an explicit user request and bypasses the daily limit, even if
// the opt-in setting is off.
func (s *UpdateService) CheckNow() UpdateInfo {
	return s.check(context.Background(), true)
}

func (s *UpdateService) checkDue(ctx context.Context) UpdateInfo {
	set := s.settings.get()
	if !set.UpdateCheckEnabled || !updateCheckDue(set.UpdateLastCheckedAt, s.now()) {
		return s.Info()
	}
	return s.check(ctx, false)
}

func (s *UpdateService) check(ctx context.Context, force bool) UpdateInfo {
	s.checkMu.Lock()
	defer s.checkMu.Unlock()
	set := s.settings.get()
	if !force && (!set.UpdateCheckEnabled || !updateCheckDue(set.UpdateLastCheckedAt, s.now())) {
		return s.Info()
	}
	now := s.now()
	if s.settings != nil {
		if _, err := s.settings.update(func(set *Settings) { set.UpdateLastCheckedAt = &now }); err != nil {
			logEvent("", logstore.Debug, "Packstring release check could not save its check time: %v", err)
			return s.Info()
		}
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	release, err := s.fetcher.Fetch(ctx, "Packstring/"+packstringVersion)
	if err != nil {
		logEvent("", logstore.Debug, "Packstring release check failed: %v", err)
		return s.Info()
	}
	s.mu.Lock()
	s.release = release
	s.mu.Unlock()
	return s.Info()
}

// SetEnabled saves only the opt-in toggle, so turning it on or off never
// applies other unsaved Settings edits. Turning it on runs a check if one is
// due; the daily limit still applies.
func (s *UpdateService) SetEnabled(enabled bool) (UpdateInfo, error) {
	if s.settings == nil {
		return s.Info(), nil
	}
	if _, err := s.settings.update(func(set *Settings) { set.UpdateCheckEnabled = enabled }); err != nil {
		return s.Info(), err
	}
	if enabled {
		return s.checkDue(context.Background()), nil
	}
	return s.Info(), nil
}

// Dismiss hides the currently offered version until a different release is
// found.
func (s *UpdateService) Dismiss() error {
	s.mu.Lock()
	version := s.release.Tag
	s.mu.Unlock()
	if version == "" {
		return nil
	}
	if s.settings == nil {
		return nil
	}
	_, err := s.settings.update(func(set *Settings) { set.UpdateCheckDismissedVersion = version })
	return err
}

func updateCheckDue(last *time.Time, now time.Time) bool {
	return last == nil || !now.Before(last.Add(updateCheckInterval))
}

func formatUpdateTime(at *time.Time) string {
	if at == nil || at.IsZero() {
		return ""
	}
	return at.Format(time.RFC3339)
}

func packageManagerForUpdate() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	return packageManager(exe)
}

func updateCommand(manager string) string {
	switch manager {
	case "Scoop":
		return "scoop update packstring"
	case "winget":
		return "winget upgrade Packstring.Packstring"
	default:
		return ""
	}
}
