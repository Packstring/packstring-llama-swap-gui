package main

import (
	"context"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type fakeReleaseFetcher struct {
	release updateRelease
	err     error
	calls   int
	agents  []string
}

func (f *fakeReleaseFetcher) Fetch(_ context.Context, userAgent string) (updateRelease, error) {
	f.calls++
	f.agents = append(f.agents, userAgent)
	return f.release, f.err
}

func newTestUpdateService(t *testing.T, fetcher releaseFetcher) *UpdateService {
	t.Helper()
	st := &settingsStore{path: filepath.Join(t.TempDir(), "settings.json"), s: defaultSettings()}
	s := NewUpdateService(st)
	s.fetcher = fetcher
	s.now = func() time.Time { return time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC) }
	return s
}

func setUpdateEnabled(t *testing.T, s *UpdateService, enabled bool) {
	t.Helper()
	if _, err := s.settings.update(func(set *Settings) { set.UpdateCheckEnabled = enabled }); err != nil {
		t.Fatal(err)
	}
}

func TestUpdateCheckOffMakesNoRequest(t *testing.T) {
	f := &fakeReleaseFetcher{release: updateRelease{Tag: "v0.1.10"}}
	s := newTestUpdateService(t, f)
	if got := s.checkDue(context.Background()); got.Available {
		t.Fatal("disabled update check offered an update")
	}
	if f.calls != 0 {
		t.Fatalf("disabled update check made %d requests", f.calls)
	}
}

func TestUpdateCheckIsLimitedToOnceADay(t *testing.T) {
	f := &fakeReleaseFetcher{}
	s := newTestUpdateService(t, f)
	setUpdateEnabled(t, s, true)
	if s.checkDue(context.Background()).LastCheckedAt == "" {
		t.Fatal("check did not save its timestamp")
	}
	s.checkDue(context.Background())
	if f.calls != 1 {
		t.Fatalf("same-day checks = %d, want 1", f.calls)
	}
	s.now = func() time.Time { return time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC) }
	s.checkDue(context.Background())
	if f.calls != 2 {
		t.Fatalf("next-day checks = %d, want 2", f.calls)
	}
}

func TestUpdateCheckNowWorksWhenOff(t *testing.T) {
	f := &fakeReleaseFetcher{}
	s := newTestUpdateService(t, f)
	s.CheckNow()
	if f.calls != 1 {
		t.Fatalf("explicit check calls = %d, want 1", f.calls)
	}
}

func TestUpdateOfferAndDismissal(t *testing.T) {
	oldVersion := packstringVersion
	packstringVersion = "v0.1.9"
	t.Cleanup(func() { packstringVersion = oldVersion })
	f := &fakeReleaseFetcher{release: updateRelease{Tag: "v0.1.10", URL: "https://github.com/Packstring/packstring-llama-swap-gui/releases/tag/v0.1.10"}}
	s := newTestUpdateService(t, f)
	setUpdateEnabled(t, s, true)
	if got := s.CheckNow(); !got.Available || got.Version != "v0.1.10" {
		t.Fatalf("update info = %+v", got)
	}
	if err := s.Dismiss(); err != nil {
		t.Fatal(err)
	}
	if got := s.Info(); got.Available {
		t.Fatal("dismissed version still offered")
	}
}

func TestUpdateCheckIgnoresOlderEqualAndPrerelease(t *testing.T) {
	oldVersion := packstringVersion
	packstringVersion = "v0.1.10"
	t.Cleanup(func() { packstringVersion = oldVersion })
	for _, tag := range []string{"v0.1.9", "v0.1.10", "v0.1.11-rc.1"} {
		t.Run(tag, func(t *testing.T) {
			f := &fakeReleaseFetcher{release: updateRelease{Tag: tag}}
			s := newTestUpdateService(t, f)
			if got := s.CheckNow(); got.Available {
				t.Fatalf("%s was offered", tag)
			}
		})
	}
}

func TestGitHubReleaseFetcherUsesPackstringUserAgentAndNoAuth(t *testing.T) {
	var method, requestURL, userAgent, authorization string
	client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		method, requestURL = r.Method, r.URL.String()
		userAgent, authorization = r.Header.Get("User-Agent"), r.Header.Get("Authorization")
		return &http.Response{StatusCode: http.StatusOK, Status: "200 OK", Body: io.NopCloser(strings.NewReader(`{"tag_name":"v0.1.10","html_url":"https://example.test/release"}`)), Header: make(http.Header)}, nil
	})}
	f := githubReleaseFetcher{client: client, url: "https://api.github.test/releases/latest"}
	release, err := f.Fetch(context.Background(), "Packstring/v0.1.9")
	if err != nil || release.Tag != "v0.1.10" {
		t.Fatalf("release = %+v, err %v", release, err)
	}
	if method != http.MethodGet || requestURL != "https://api.github.test/releases/latest" || userAgent != "Packstring/v0.1.9" || authorization != "" {
		t.Fatalf("request: method %q url %q user-agent %q authorization %q", method, requestURL, userAgent, authorization)
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestSetEnabledSavesOnlyTheToggle(t *testing.T) {
	f := &fakeReleaseFetcher{}
	s := newTestUpdateService(t, f)
	if _, err := s.settings.update(func(set *Settings) { set.LlamaSwapPath = `C:\saved\llama-swap.exe` }); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SetEnabled(true); err != nil {
		t.Fatal(err)
	}
	set := s.settings.get()
	if !set.UpdateCheckEnabled || set.LlamaSwapPath != `C:\saved\llama-swap.exe` {
		t.Fatalf("SetEnabled changed more than the toggle: %+v", set)
	}
	if f.calls != 1 {
		t.Fatalf("turning on with no previous check made %d requests, want 1", f.calls)
	}
	if _, err := s.SetEnabled(false); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SetEnabled(true); err != nil {
		t.Fatal(err)
	}
	if f.calls != 1 {
		t.Fatalf("re-enabling within a day made %d requests, want 1", f.calls)
	}
	if s.settings.get().UpdateCheckEnabled != true {
		t.Fatal("toggle not saved")
	}
}
