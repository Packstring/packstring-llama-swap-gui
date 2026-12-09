// Package updates contains the pure release-update decisions.
package updates

import "strings"

type version struct {
	major, minor, patch string
	pre                 []string
}

// Compare orders two SemVer 2.0 versions. A leading v and build metadata are
// accepted because GitHub tags commonly use both conventions.
func Compare(a, b string) (int, bool) {
	aa, ok := parse(a)
	if !ok {
		return 0, false
	}
	bb, ok := parse(b)
	if !ok {
		return 0, false
	}
	if c := compareNumeric(aa.major, bb.major); c != 0 {
		return c, true
	}
	if c := compareNumeric(aa.minor, bb.minor); c != 0 {
		return c, true
	}
	if c := compareNumeric(aa.patch, bb.patch); c != 0 {
		return c, true
	}
	return comparePrerelease(aa.pre, bb.pre), true
}

// IsDevelopment identifies versions that should never produce a release badge.
func IsDevelopment(raw string) bool {
	v, ok := parse(raw)
	if !ok {
		return strings.EqualFold(strings.TrimSpace(raw), "dev")
	}
	for _, id := range v.pre {
		if strings.EqualFold(id, "dev") {
			return true
		}
	}
	return false
}

// IsNewerRelease accepts only a stable latest release and refuses to show an
// offer for a development build of the app.
func IsNewerRelease(latest, running string) bool {
	if IsDevelopment(running) {
		return false
	}
	l, ok := parse(latest)
	if !ok || len(l.pre) != 0 {
		return false
	}
	c, ok := Compare(latest, running)
	return ok && c > 0
}

func parse(raw string) (version, bool) {
	raw = strings.TrimSpace(raw)
	if strings.HasPrefix(raw, "v") || strings.HasPrefix(raw, "V") {
		raw = raw[1:]
	}
	if raw == "" {
		return version{}, false
	}
	if build := strings.IndexByte(raw, '+'); build >= 0 {
		if !validMetadata(raw[build+1:]) {
			return version{}, false
		}
		raw = raw[:build]
	}
	core := raw
	var pre []string
	if dash := strings.IndexByte(raw, '-'); dash >= 0 {
		core, pre = raw[:dash], strings.Split(raw[dash+1:], ".")
		if len(pre) == 0 {
			return version{}, false
		}
		for _, id := range pre {
			if id == "" || !validIdentifier(id) {
				return version{}, false
			}
			if allDigits(id) && len(id) > 1 && id[0] == '0' {
				return version{}, false
			}
		}
	}
	parts := strings.Split(core, ".")
	if len(parts) != 3 {
		return version{}, false
	}
	for _, part := range parts {
		if part == "" || (len(part) > 1 && part[0] == '0') {
			return version{}, false
		}
		if !allDigits(part) {
			return version{}, false
		}
	}
	return version{major: parts[0], minor: parts[1], patch: parts[2], pre: pre}, true
}

func validIdentifier(id string) bool {
	for _, r := range id {
		if (r < '0' || r > '9') && (r < 'A' || r > 'Z') && (r < 'a' || r > 'z') && r != '-' {
			return false
		}
	}
	return true
}

func validMetadata(raw string) bool {
	if raw == "" {
		return false
	}
	for _, id := range strings.Split(raw, ".") {
		if id == "" || !validIdentifier(id) {
			return false
		}
	}
	return true
}

func allDigits(raw string) bool {
	for _, r := range raw {
		if r < '0' || r > '9' {
			return false
		}
	}
	return raw != ""
}

func comparePrerelease(a, b []string) int {
	if len(a) == 0 && len(b) == 0 {
		return 0
	}
	if len(a) == 0 {
		return 1
	}
	if len(b) == 0 {
		return -1
	}
	for i := 0; i < len(a) && i < len(b); i++ {
		if a[i] == b[i] {
			continue
		}
		an, aNumeric := a[i], numericIdentifier(a[i])
		bn, bNumeric := b[i], numericIdentifier(b[i])
		switch {
		case aNumeric && bNumeric:
			return compareNumeric(an, bn)
		case aNumeric:
			return -1
		case bNumeric:
			return 1
		case a[i] < b[i]:
			return -1
		default:
			return 1
		}
	}
	if len(a) < len(b) {
		return -1
	}
	if len(a) > len(b) {
		return 1
	}
	return 0
}

func numericIdentifier(id string) bool {
	if len(id) > 1 && id[0] == '0' {
		return false
	}
	return allDigits(id)
}

func compareNumeric(a, b string) int {
	if len(a) != len(b) {
		if len(a) < len(b) {
			return -1
		}
		return 1
	}
	if a < b {
		return -1
	}
	if a > b {
		return 1
	}
	return 0
}
