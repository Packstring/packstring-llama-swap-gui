// Package hostmem provides the small host-memory surface needed by Packstring.
// The Windows implementation is deliberately separate from placement logic so
// the commit decision and shared-memory warning remain testable on every OS.
package hostmem

import (
	"errors"
	"time"
)

var ErrUnsupported = errors.New("host memory probes are not supported on this OS")

// CommitStats is the system commit state reported by Windows, in bytes.
// CommitLimit includes physical memory and the page file.
type CommitStats struct {
	CommitTotalBytes   uint64 `json:"commitTotalBytes"`
	CommitLimitBytes   uint64 `json:"commitLimitBytes"`
	PhysicalTotalBytes uint64 `json:"physicalTotalBytes"`
}

// PageFileBytes is the part of the commit limit not backed by physical RAM.
func (s CommitStats) PageFileBytes() uint64 {
	if s.CommitLimitBytes <= s.PhysicalTotalBytes {
		return 0
	}
	return s.CommitLimitBytes - s.PhysicalTotalBytes
}

// SharedUsage is one adapter's system-memory allocation for a process. LUID
// is the current Windows adapter identity and is joined to the live GPU list
// by the caller; it is not persisted as a placement identity.
type SharedUsage struct {
	LUID        string `json:"luid"`
	SharedBytes uint64 `json:"sharedBytes"`
}

// ProcessMemory is one process's host memory and per-adapter shared usage.
type ProcessMemory struct {
	PID             int           `json:"pid"`
	PrivateBytes    uint64        `json:"privateBytes"`
	WorkingSetBytes uint64        `json:"workingSetBytes"`
	Shared          []SharedUsage `json:"shared,omitempty"`
}

// ProcessIO is a cumulative per-process I/O sample. HardFaults comes from
// SYSTEM_PROCESS_INFORMATION when possible; the fallback is the integrated
// system-wide \\Memory\\Pages Input/sec counter and is marked below.
type ProcessIO struct {
	PID                  int       `json:"pid"`
	At                   time.Time `json:"at"`
	ReadBytes            uint64    `json:"readBytes"`
	HardFaults           uint64    `json:"hardFaults"`
	HardFaultsSystemWide bool      `json:"hardFaultsSystemWide"`
}

// Probe is implemented by the Windows collector and the other-OS stub.
type Probe interface {
	Commit() (CommitStats, error)
	Process(pid int) (ProcessMemory, error)
}

// IOProbe samples all requested processes with one system process query.
// Keeping this separate from Probe lets the existing memory path stay small.
type IOProbe interface {
	SampleIO(pids []int) (map[int]ProcessIO, error)
}

const (
	// SmallPageFileMiB is a warning threshold, not a fit limit.
	// The #14 machine had a 22 GiB page file, so 4 GiB is a conservative
	// warning boundary rather than a claim about a Windows failure threshold.
	SmallPageFileMiB uint64 = 4096

	// DefaultRAMHeadroomMiB is the unmeasured OS/application reserve for the
	// host pool. #14 measured model growth, not a clean idle Windows baseline,
	// so keep this named and user-adjustable instead of hiding it in a formula.
	DefaultRAMHeadroomMiB uint64 = 8192

	// CommitMarginMiB is headroom for allocator variation on top of the
	// prediction. The prediction already includes --cache-ram (llama.cpp's
	// 8 GiB default when unset, which grew 6.7 GiB in six prompts in #14), so
	// the cache is not added again here.
	CommitMarginMiB uint64 = 1024

	CommitOK      = "ok"
	CommitWarning = "warning"
	CommitBlock   = "block"
)

// CommitPoolMiB is the total host pool available to model reservations. It is
// based on Windows' commit limit, not physical RAM; the current commit is used
// separately by the before-load check.
func CommitPoolMiB(stats CommitStats, headroomMiB uint64) uint64 {
	if stats.CommitLimitBytes <= headroomMiB<<20 {
		return 0
	}
	return (stats.CommitLimitBytes - headroomMiB<<20) >> 20
}

// PoolFits reports whether one more model reservation fits in a capacity pool.
// Keeping this arithmetic unsigned avoids an underflow when existing models
// have already exhausted the pool.
func PoolFits(usedMiB, needMiB, poolMiB uint64) bool {
	return usedMiB <= poolMiB && needMiB <= poolMiB-usedMiB
}

// MappedFitsPhysical keeps file-mapped pages from consuming all physical RAM.
// They do not consume commit, so this is a separate warning check.
func MappedFitsPhysical(stats CommitStats, headroomMiB, mappedMiB uint64) bool {
	if stats.PhysicalTotalBytes <= headroomMiB<<20 {
		return false
	}
	return mappedMiB <= (stats.PhysicalTotalBytes-(headroomMiB<<20))>>20
}

// LockedFits guards --mlock and mmap+mlock. Locked model memory must stay well
// below physical RAM even though normal mapped pages can be reclaimed.
func LockedFits(stats CommitStats, headroomMiB, lockedMiB uint64) bool {
	return MappedFitsPhysical(stats, headroomMiB, lockedMiB)
}

// CommitResult is the pure result used both before a load and for the global
// page-file warning shown in the UI.
type CommitResult struct {
	State           string `json:"state"`
	PredictedBytes  uint64 `json:"predictedBytes"`
	MarginBytes     uint64 `json:"marginBytes"`
	AvailableBytes  uint64 `json:"availableBytes"`
	RequiredBytes   uint64 `json:"requiredBytes"`
	PageFileBytes   uint64 `json:"pageFileBytes"`
	PageFileWarning bool   `json:"pageFileWarning"`
	Warning         string `json:"warning,omitempty"`
}

// Check compares predicted private commit plus a margin with current commit
// headroom. A zero prediction is useful for the page-file-only status view.
func Check(stats CommitStats, predictedBytes, marginBytes uint64, smallPageFileBytes uint64) CommitResult {
	available := uint64(0)
	if stats.CommitLimitBytes > stats.CommitTotalBytes {
		available = stats.CommitLimitBytes - stats.CommitTotalBytes
	}
	pageFile := stats.PageFileBytes()
	pageFileWarning := pageFile < smallPageFileBytes
	required := predictedBytes + marginBytes
	result := CommitResult{State: CommitOK, PredictedBytes: predictedBytes, MarginBytes: marginBytes,
		AvailableBytes: available, RequiredBytes: required, PageFileBytes: pageFile, PageFileWarning: pageFileWarning}
	if predictedBytes > 0 && required > available {
		result.State = CommitBlock
		result.Warning = "the predicted model commit plus margin exceeds current Windows commit headroom"
	} else if pageFileWarning {
		result.State = CommitWarning
		if pageFile == 0 {
			result.Warning = "Windows has no page file; model loads have little commit headroom"
		} else {
			result.Warning = "Windows has a small page file; model loads may exhaust commit headroom"
		}
	}
	return result
}

// SharedGrowth reports whether shared usage for an adapter increased across
// the observed samples. It intentionally does not invent a byte threshold:
// the driver counter is the evidence, and callers decide which adapter names
// are worth calling out.
func SharedGrowth(samples []ProcessMemory) map[string]uint64 {
	if len(samples) < 3 {
		return nil
	}
	first := map[string]uint64{}
	last := map[string]uint64{}
	for _, usage := range samples[0].Shared {
		first[usage.LUID] = usage.SharedBytes
	}
	for _, usage := range samples[len(samples)-1].Shared {
		last[usage.LUID] = usage.SharedBytes
	}
	out := map[string]uint64{}
	for luid, end := range last {
		if start := first[luid]; end > start {
			out[luid] = end - start
		}
	}
	return out
}

// Windows reads commit and per-process memory on Windows; other OSes get a stub.
type Windows struct{}
