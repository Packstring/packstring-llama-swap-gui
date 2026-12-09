package hostmem

import (
	"context"
	"sort"
	"time"

	"github.com/packstring/packstring/internal/library"
)

const (
	// ThrashSampleEvery is deliberately short enough to catch a stalled model
	// without making a Windows counter query part of the UI refresh path.
	ThrashSampleEvery = 3 * time.Second

	// Calibrated 2026-12-09 with a cold cache (standby list emptied) and the
	// competing memory locked with VirtualLock down to 0.1-0.7 GB available.
	// gpt-oss-20b with -cmoe and Qwen4-35B-A3B (lazy mode on and off) never
	// slowed by more than 10%: Windows trimmed cold pages first. The highest
	// per-process fault rate held for two 3 s intervals was 129/s (single
	// interval 605/s), and process reads stayed at 0 during generation. The
	// fault threshold is about four times the worst harmless sustained rate.
	ThrashWindow             = 6 * time.Second
	ThrashReadBytesPerSecond = 128 * 1024 * 1024
	ThrashHardFaultsPerSec   = 512
	ThrashSustainedIntervals = 2
)

// DefaultThrashThresholds keeps the calibrated values in one named place.
func DefaultThrashThresholds() library.ThrashThresholds {
	return library.ThrashThresholds{
		Window:             ThrashWindow,
		ReadBytesPerSecond: ThrashReadBytesPerSecond,
		HardFaultsPerSec:   ThrashHardFaultsPerSec,
		SustainedIntervals: ThrashSustainedIntervals,
	}
}

// ThrashEvent is emitted only when a process enters or leaves a thrash
// episode. This keeps the persistent log useful instead of writing every tick.
type ThrashEvent struct {
	PID       int
	Thrashing bool
	Started   bool
	Cleared   bool
}

// ThrashSampler owns the short per-process rings and episode state. It is
// intentionally synchronous; the service loop supplies cancellation and one
// batched probe call per tick.
type ThrashSampler struct {
	Probe      IOProbe
	Thresholds library.ThrashThresholds
	MaxSamples int
	samples    map[int][]library.IOStats
	active     map[int]bool
}

func NewThrashSampler(probe IOProbe, thresholds library.ThrashThresholds, maxSamples int) *ThrashSampler {
	if maxSamples < 2 {
		maxSamples = 2
	}
	if thresholds.SustainedIntervals >= 1 && maxSamples < thresholds.SustainedIntervals+1 {
		maxSamples = thresholds.SustainedIntervals + 1
	}
	return &ThrashSampler{Probe: probe, Thresholds: thresholds, MaxSamples: maxSamples,
		samples: map[int][]library.IOStats{}, active: map[int]bool{}}
}

// Tick samples the requested PIDs and returns only episode transitions. PIDs
// missing from the next request are discarded, which also handles process exit
// and PID reuse without retaining old counters.
func (s *ThrashSampler) Tick(pids []int, at time.Time) ([]ThrashEvent, error) {
	return s.TickContext(context.Background(), pids, at)
}

// TickContext lets service-mode named-pipe calls stop with the service
// lifecycle while keeping small fake probes synchronous in unit tests.
func (s *ThrashSampler) TickContext(ctx context.Context, pids []int, at time.Time) ([]ThrashEvent, error) {
	if s == nil || s.Probe == nil {
		return nil, nil
	}
	wanted := map[int]bool{}
	for _, pid := range pids {
		if pid > 0 {
			wanted[pid] = true
		}
	}
	for pid := range s.samples {
		if !wanted[pid] {
			delete(s.samples, pid)
			delete(s.active, pid)
		}
	}
	var rows map[int]ProcessIO
	var err error
	if probe, ok := s.Probe.(interface {
		SampleIOContext(context.Context, []int) (map[int]ProcessIO, error)
	}); ok {
		rows, err = probe.SampleIOContext(ctx, sortedPIDs(wanted))
	} else {
		rows, err = s.Probe.SampleIO(sortedPIDs(wanted))
	}
	if err != nil {
		return nil, err
	}
	events := make([]ThrashEvent, 0)
	for pid := range wanted {
		if _, ok := rows[pid]; !ok {
			// A process can disappear after the process-tree snapshot but before
			// its counters are opened. Do not carry its episode into a reused PID.
			delete(s.samples, pid)
			delete(s.active, pid)
		}
	}
	for pid, row := range rows {
		if !wanted[pid] {
			continue
		}
		stamp := row.At
		if stamp.IsZero() {
			stamp = at
		}
		series := append(s.samples[pid], library.IOStats{At: stamp, ReadBytes: row.ReadBytes, HardFaults: row.HardFaults, SystemWide: row.HardFaultsSystemWide})
		if len(series) > s.MaxSamples {
			series = series[len(series)-s.MaxSamples:]
		}
		s.samples[pid] = series
		// Detect only the newest sustained window. Looking through the whole
		// ring would keep an old episode active until every old high-rate sample
		// aged out, even after the current interval fell back.
		window := s.Thresholds.SustainedIntervals + 1
		if window > len(series) {
			window = len(series)
		}
		thrashing := library.DetectThrash(series[len(series)-window:], s.Thresholds)
		was := s.active[pid]
		if thrashing != was {
			s.active[pid] = thrashing
			events = append(events, ThrashEvent{PID: pid, Thrashing: thrashing, Started: thrashing, Cleared: !thrashing})
		}
	}
	sort.Slice(events, func(i, j int) bool { return events[i].PID < events[j].PID })
	return events, nil
}

func (s *ThrashSampler) Thrashing(pid int) bool { return s != nil && s.active[pid] }

func sortedPIDs(pids map[int]bool) []int {
	out := make([]int, 0, len(pids))
	for pid := range pids {
		out = append(out, pid)
	}
	sort.Ints(out)
	return out
}
