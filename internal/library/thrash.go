package library

import (
	"sort"
	"time"
)

// IOStats is a cumulative per-process sample. ReadBytes is the process IO
// counter; HardFaults is supplied by a separately verified Windows source.
type IOStats struct {
	At         time.Time
	ReadBytes  uint64
	HardFaults uint64
	SystemWide bool // true when hard faults came from the PDH fallback
}

// ThrashThresholds is supplied by the caller because #14 has not produced
// measured values yet. Do not turn these into product defaults without that
// measurement.
type ThrashThresholds struct {
	Window             time.Duration
	ReadBytesPerSecond uint64
	HardFaultsPerSec   uint64
	SustainedIntervals int
}

// DetectThrash reports a sustained high read rate or hard-fault rate. Either
// per-process signal is enough: paging reads of a memory-mapped model show up
// as hard faults but not in GetProcessIoCounters, while lazy-mode file reads
// show up as read bytes. A system-wide fault count cannot be pinned on one
// process, so samples marked SystemWide need both signals. It accepts
// cumulative counters and never mutates the caller's samples.
func DetectThrash(samples []IOStats, thresholds ThrashThresholds) bool {
	if len(samples) < 2 || thresholds.Window <= 0 || thresholds.SustainedIntervals <= 0 || thresholds.ReadBytesPerSecond == 0 || thresholds.HardFaultsPerSec == 0 {
		return false
	}
	rows := append([]IOStats(nil), samples...)
	sort.SliceStable(rows, func(i, j int) bool { return rows[i].At.Before(rows[j].At) })
	streak := 0
	for i := 1; i < len(rows); i++ {
		d := rows[i].At.Sub(rows[i-1].At)
		if d <= 0 || d > thresholds.Window || rows[i].ReadBytes < rows[i-1].ReadBytes || rows[i].HardFaults < rows[i-1].HardFaults {
			streak = 0
			continue
		}
		reads := float64(rows[i].ReadBytes-rows[i-1].ReadBytes) / d.Seconds()
		faults := float64(rows[i].HardFaults-rows[i-1].HardFaults) / d.Seconds()
		highReads := reads >= float64(thresholds.ReadBytesPerSecond)
		highFaults := faults >= float64(thresholds.HardFaultsPerSec)
		hot := highReads || highFaults
		if rows[i].SystemWide || rows[i-1].SystemWide {
			hot = highReads && highFaults
		}
		if hot {
			streak++
			if streak >= thresholds.SustainedIntervals {
				return true
			}
		} else {
			streak = 0
		}
	}
	return false
}
