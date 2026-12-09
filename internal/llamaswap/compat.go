package llamaswap

import (
	"fmt"
	"strconv"
	"strings"
)

// TestedVersions is the single compatibility list shown in Packstring's
// README and Settings. API and log behavior are tested against these releases.
var TestedVersions = []string{"v277", "v279"}

const MinSupportedVersion = "v274"

func Compatibility(version string) string {
	n, ok := VersionNumber(version)
	if !ok {
		return "version could not be compared with Packstring's tested releases"
	}
	for _, tested := range TestedVersions {
		if c, valid := CompareVersions(version, tested); valid && c == 0 {
			return "tested against " + strings.Join(TestedVersions, " and ")
		}
	}
	min, _ := VersionNumber(MinSupportedVersion)
	max, _ := VersionNumber(TestedVersions[len(TestedVersions)-1])
	switch {
	case n < min:
		return fmt.Sprintf("older than Packstring's supported minimum %s", MinSupportedVersion)
	case n > max:
		return "newer than Packstring's tested releases; it may work, but is not verified"
	default:
		return "between Packstring's tested releases; behavior is not directly verified"
	}
}

func VersionWarning(version string) string {
	n, ok := VersionNumber(version)
	min, _ := strconv.Atoi(strings.TrimPrefix(MinSupportedVersion, "v"))
	if !ok || n >= min {
		return ""
	}
	return fmt.Sprintf("older than Packstring's supported minimum (%s); update llama-swap", MinSupportedVersion)
}

// ManagedBy names the package manager that owns a llama-swap path, or "" for
// Packstring's own copy and hand-placed copies. Packstring never replaces a
// package manager's file: winget's Links entry is a symlink, and both would
// lose track of the version they installed.
func ManagedBy(path string) string {
	p := strings.ToLower(strings.ReplaceAll(path, "/", `\`))
	switch {
	case strings.Contains(p, `\winget\packages\`), strings.Contains(p, `\winget\links\`):
		return "winget"
	case strings.Contains(p, `\scoop\apps\`), strings.Contains(p, `\scoop\shims\`):
		return "Scoop"
	}
	return ""
}

// IsNewer reports whether candidate is a newer llama-swap release than
// installed. Unparseable versions never offer an update.
func IsNewer(candidate, installed string) bool {
	c, ok := CompareVersions(candidate, installed)
	return ok && c > 0
}
