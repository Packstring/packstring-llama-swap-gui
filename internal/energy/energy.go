// Package energy contains the vendor-neutral maths used by the performance
// page. It deliberately knows nothing about GPU APIs or settings storage.
package energy

import (
	"math"
	"sort"
	"time"
)

// Sample is one measured GPU energy or power reading.
type Sample struct {
	At                 time.Time
	PowerW             float64
	PowerAvailable     bool
	EnergyMilliJoules  uint64
	EnergyCounterKnown bool
}

// JoulesToKWh converts SI joules to billed kilowatt-hours.
func JoulesToKWh(joules float64) float64 {
	if joules <= 0 || math.IsNaN(joules) || math.IsInf(joules, 0) {
		return 0
	}
	return joules / 3_600_000
}

// Cost returns the cost for measured joules at price per kWh.
func Cost(joules, pricePerKWh float64) float64 {
	if pricePerKWh <= 0 || math.IsNaN(pricePerKWh) || math.IsInf(pricePerKWh, 0) {
		return 0
	}
	return JoulesToKWh(joules) * pricePerKWh
}

// CostPerMillionTokens returns the cost of one million generated tokens.
// Zero is returned when either input is unavailable.
func CostPerMillionTokens(joules, pricePerKWh float64, generatedTokens int) float64 {
	if generatedTokens <= 0 {
		return 0
	}
	return Cost(joules, pricePerKWh) * 1_000_000 / float64(generatedTokens)
}

// TokensPerWatt is the energy-normalised throughput for a window, in the same
// unit as the power sweep's score: (tokens/s) per watt, which is tokens per
// joule because a watt is a joule per second.
func TokensPerWatt(generatedTokens int, joules float64) float64 {
	if generatedTokens <= 0 || joules <= 0 {
		return 0
	}
	return float64(generatedTokens) / joules
}

// CounterDelta returns the increase between two monotonically increasing
// counters. modulus is the first value after the counter wraps; zero means a
// full uint64 counter whose wrap point cannot be represented.
func CounterDelta(previous, current, modulus uint64) (uint64, bool) {
	if current >= previous {
		return current - previous, true
	}
	if modulus == 0 {
		// A zero modulus denotes a full uint64 counter. The +1 is kept
		// separate so the arithmetic remains correct at MaxUint64.
		return ^uint64(0) - previous + 1 + current, true
	}
	if previous >= modulus {
		return 0, false
	}
	return modulus - previous + current, true
}

// IntegratePower applies trapezoids only between adjacent, valid samples.
// Gaps and missing readings are not bridged or guessed. The result is clipped
// to the requested window, but never extrapolated beyond a sample pair.
func IntegratePower(samples []Sample, start, end time.Time) float64 {
	if !end.After(start) {
		return 0
	}
	rows := ordered(samples)
	var joules float64
	for i := 1; i < len(rows); i++ {
		a, b := rows[i-1], rows[i]
		if !a.PowerAvailable || !b.PowerAvailable || !b.At.After(a.At) {
			continue
		}
		from, to := maxTime(a.At, start), minTime(b.At, end)
		if !to.After(from) {
			continue
		}
		watts := (a.PowerW + b.PowerW) / 2
		if watts > 0 && !math.IsNaN(watts) && !math.IsInf(watts, 0) {
			joules += watts * to.Sub(from).Seconds()
		}
	}
	return joules
}

// CounterEnergyJoules converts counter deltas to joules and clips each delta
// to the window. A partial interval is prorated because the counter supplies
// only its start/end totals.
func CounterEnergyJoules(samples []Sample, start, end time.Time, modulus uint64) (float64, bool) {
	if !end.After(start) {
		return 0, false
	}
	rows := ordered(samples)
	var joules float64
	used := false
	for i := 1; i < len(rows); i++ {
		a, b := rows[i-1], rows[i]
		if !a.EnergyCounterKnown || !b.EnergyCounterKnown || !b.At.After(a.At) {
			continue
		}
		delta, ok := CounterDelta(a.EnergyMilliJoules, b.EnergyMilliJoules, modulus)
		if !ok {
			continue
		}
		from, to := maxTime(a.At, start), minTime(b.At, end)
		if !to.After(from) {
			continue
		}
		fraction := to.Sub(from).Seconds() / b.At.Sub(a.At).Seconds()
		joules += float64(delta) / 1000 * fraction
		used = true
	}
	return joules, used
}

func ordered(samples []Sample) []Sample {
	rows := append([]Sample(nil), samples...)
	sort.SliceStable(rows, func(i, j int) bool { return rows[i].At.Before(rows[j].At) })
	return rows
}

func maxTime(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}

func minTime(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}
