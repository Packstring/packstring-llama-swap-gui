package lanes

import (
	"sort"
	"strings"

	"github.com/packstring/packstring/internal/flags"
)

// LoadModeInput contains only the facts that affect Packstring's default.
// dio is a read-speed choice: the issue 14 run showed it uses the same
// committed host memory as none, so CPU-resident weights stay on mmap.
type LoadModeInput struct {
	ModernSupported bool
	FullyGPUOffload bool
	CPUExperts      bool
	LookupTable     bool
	CommitTight     bool
	ModelInfoKnown  bool
}

// DefaultLoadMode chooses a safe per-model default. The build capability is
// detected from --help, not from a release number.
func DefaultLoadMode(in LoadModeInput) (mode, reason string) {
	switch {
	case in.CPUExperts:
		return "mmap", "mmap: CPU experts keep weights in the page cache"
	case in.LookupTable:
		return "mmap", "mmap: lookup tables stay memory-mapped"
	case !in.ModelInfoKnown:
		return "mmap", "mmap: model metadata could not be confirmed"
	case !in.FullyGPUOffload:
		return "mmap", "mmap: partial offload keeps CPU weights in the page cache"
	case !in.ModernSupported:
		return "mmap", "mmap: this build has no --load-mode support, so direct I/O is disabled"
	case in.CommitTight:
		return "mmap", "mmap: commit headroom is tight; direct I/O copies CPU weights into committed host memory"
	default:
		return "dio", "dio: fully GPU-offloaded on a build that supports --load-mode"
	}
}

// TranslateLoadMode keeps the load-mode spelling compatible with the selected
// llama.cpp build. New builds use --load-mode; older builds use deprecated mmap
// switches. An empty catalogue means that the build was not checked yet, so
// the command is left alone.
func TranslateLoadMode(raw string, target flags.Catalogue) string {
	if len(target) == 0 {
		return raw
	}
	modern := target.Has("--load-mode") || target.Has("-lm")
	legacy := target.Has("--mmap") || target.Has("--no-mmap") || target.Has("--direct-io") || target.Has("--mlock")
	if !modern && !legacy {
		return raw
	}

	type occurrence struct {
		start, end int
		kind       string
		value      string
	}
	sp := spans(raw)
	var modernFlags, legacyFlags []occurrence
	mode := ""
	hasMmap, hasMlock := false, false
	for i := 1; i < len(sp); i++ {
		rawToken := raw[sp[i].start:sp[i].end]
		name, value, eq := strings.Cut(rawToken, "=")
		if name == "-lm" || name == "--load-mode" {
			// A missing value must not swallow the next flag as the mode.
			if !eq && i+1 < len(sp) && !strings.HasPrefix(raw[sp[i+1].start:sp[i+1].end], "-") {
				value = unquote(raw[sp[i+1].start:sp[i+1].end])
				modernFlags = append(modernFlags, occurrence{sp[i].start, sp[i+1].end, name, value})
				i++
			} else {
				modernFlags = append(modernFlags, occurrence{sp[i].start, sp[i].end, name, unquote(value)})
			}
			mode = strings.ToLower(unquote(value))
			continue
		}
		kind := ""
		switch name {
		case "--mmap":
			kind, mode, hasMmap = "mmap", "mmap", true
		case "--no-mmap":
			kind, mode, hasMmap = "no-mmap", "none", false
		case "--direct-io", "-dio":
			kind, mode = "direct-io", "dio"
		case "--no-direct-io", "-ndio":
			kind = "no-direct-io"
		case "--mlock":
			kind, mode, hasMlock = "mlock", "mlock", true
		}
		if kind != "" {
			legacyFlags = append(legacyFlags, occurrence{start: sp[i].start, end: sp[i].end, kind: kind})
		}
	}
	if len(modernFlags) == 0 && len(legacyFlags) == 0 {
		return raw
	}
	if len(modernFlags) == 0 && hasMmap && hasMlock {
		// --mmap --mlock together is the modern mmap+mlock mode, not mlock alone.
		mode = "mmap+mlock"
	}

	type edit struct {
		start, end int
		text       string
	}
	remove := func(o occurrence) edit {
		start := o.start
		for start > 0 && (raw[start-1] == ' ' || raw[start-1] == '\t') {
			start--
		}
		return edit{start: start, end: o.end}
	}
	var edits []edit
	if modern {
		// A modern spelling wins when a hand-edited command contains both
		// generations. Remove deprecated switches so they cannot conflict.
		start := 0
		if len(modernFlags) == 0 && mode != "" {
			first := legacyFlags[0]
			edits = append(edits, edit{first.start, first.end, "--load-mode " + mode})
			start = 1
		}
		for _, old := range legacyFlags[start:] {
			edits = append(edits, remove(old))
		}
	} else if len(modernFlags) > 0 {
		replacement := legacyModeArgs(mode, target)
		if replacement == "" {
			if mode == "" {
				return raw // preserve a malformed hand-edited flag for review
			}
			// The selected mode has no safe spelling on this build. Remove
			// the managed modern flag instead of passing an unknown option.
			edits = append(edits, remove(modernFlags[0]))
			for _, next := range modernFlags[1:] {
				edits = append(edits, remove(next))
			}
			for _, old := range legacyFlags {
				edits = append(edits, remove(old))
			}
		} else {
			first := modernFlags[0]
			edits = append(edits, edit{first.start, first.end, replacement})
			for _, next := range modernFlags[1:] {
				edits = append(edits, remove(next))
			}
			for _, old := range legacyFlags {
				edits = append(edits, remove(old))
			}
		}
	} else if len(legacyFlags) > 0 {
		// Normalise legacy direct-I/O too. It may be advertised by a build
		// that predates the Windows-safe --load-mode implementation.
		replacement := legacyModeArgs(mode, target)
		if replacement != "" {
			edits = append(edits, edit{legacyFlags[0].start, legacyFlags[0].end, replacement})
		}
		for _, old := range legacyFlags {
			if replacement != "" && old.start == legacyFlags[0].start {
				continue
			}
			edits = append(edits, remove(old))
		}
	}
	if len(edits) == 0 {
		return raw
	}
	sort.SliceStable(edits, func(i, j int) bool { return edits[i].start > edits[j].start })
	for _, e := range edits {
		raw = raw[:e.start] + e.text + raw[e.end:]
	}
	return raw
}

func legacyModeArgs(mode string, target flags.Catalogue) string {
	add := func(name string) string {
		if target.Has(name) {
			return name
		}
		return ""
	}
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "auto":
		return add("--mmap")
	case "none":
		return add("--no-mmap")
	case "mmap":
		return add("--mmap")
	case "mlock":
		if v := add("--mlock"); v != "" {
			return v
		}
		return add("--mmap")
	case "mmap+mlock":
		mmap, lock := add("--mmap"), add("--mlock")
		return strings.TrimSpace(mmap + " " + lock)
	case "dio":
		// PR #26014 made --load-mode dio work on Windows. Older builds may
		// advertise --direct-io, but using it would violate the measured
		// policy and can silently fall back to cached reads.
		return add("--mmap")
	default:
		return ""
	}
}
