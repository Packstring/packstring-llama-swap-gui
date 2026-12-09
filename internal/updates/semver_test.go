package updates

import "testing"

func TestCompareSemver(t *testing.T) {
	for _, tt := range []struct {
		name, a, b string
		want       int
		ok         bool
	}{
		{"numeric components", "v0.1.10", "v0.1.9", 1, true},
		{"prerelease numeric", "1.0.0-beta.10", "1.0.0-beta.2", 1, true},
		{"stable after prerelease", "1.0.0", "1.0.0-rc.1", 1, true},
		{"build metadata ignored", "1.2.3+one", "v1.2.3+two", 0, true},
		{"invalid core", "1.2", "1.2.0", 0, false},
		{"leading zero rejected", "1.02.3", "1.2.3", 0, false},
		{"numeric prerelease leading zero rejected", "1.2.3-01", "1.2.3-1", 0, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := Compare(tt.a, tt.b)
			if got != tt.want || ok != tt.ok {
				t.Fatalf("Compare(%q, %q) = %d/%v, want %d/%v", tt.a, tt.b, got, ok, tt.want, tt.ok)
			}
		})
	}
}

func TestIsNewerRelease(t *testing.T) {
	for _, tt := range []struct {
		latest, running string
		want            bool
	}{
		{"v0.1.10", "v0.1.9", true},
		{"v0.1.9", "v0.1.10", false},
		{"v0.1.10", "v0.1.10", false},
		{"v0.1.10-rc.1", "v0.1.9", false},
		{"v0.1.10", "0.0.0-dev", false},
	} {
		if got := IsNewerRelease(tt.latest, tt.running); got != tt.want {
			t.Errorf("IsNewerRelease(%q, %q) = %v, want %v", tt.latest, tt.running, got, tt.want)
		}
	}
}
