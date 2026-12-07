package energy

import (
	"math"
	"testing"
	"time"
)

func TestIntegratePowerClipsWindowAndDoesNotBridgeMissingSamples(t *testing.T) {
	t0 := time.Unix(0, 0)
	rows := []Sample{
		{At: t0, PowerW: 100, PowerAvailable: true},
		{At: t0.Add(10 * time.Second), PowerW: 200, PowerAvailable: true},
		{At: t0.Add(20 * time.Second)},
		{At: t0.Add(30 * time.Second), PowerW: 400, PowerAvailable: true},
	}
	if got := IntegratePower(rows, t0.Add(5*time.Second), t0.Add(15*time.Second)); got != 750 {
		t.Fatalf("joules = %v, want 750", got)
	}
	if got := IntegratePower(rows, t0, t0.Add(30*time.Second)); got != 1500 {
		t.Fatalf("missing sample was bridged: %v J", got)
	}
}

func TestCounterEnergyHandlesWrapAroundAndMissingSamples(t *testing.T) {
	t0 := time.Unix(0, 0)
	rows := []Sample{
		{At: t0, EnergyMilliJoules: 90, EnergyCounterKnown: true},
		{At: t0.Add(time.Second), EnergyMilliJoules: 5, EnergyCounterKnown: true},
		{At: t0.Add(2 * time.Second)},
		{At: t0.Add(3 * time.Second), EnergyMilliJoules: 20, EnergyCounterKnown: true},
	}
	got, ok := CounterEnergyJoules(rows, t0, t0.Add(time.Second), 100)
	if !ok || got != 0.015 {
		t.Fatalf("wrap energy = %v, %v; want 0.015, true", got, ok)
	}
	if got, ok := CounterEnergyJoules(rows, t0, t0.Add(3*time.Second), 100); !ok || got != 0.015 {
		t.Fatalf("missing counter sample should not bridge: %v, %v", got, ok)
	}
}

func TestConversionsAndTokenMetrics(t *testing.T) {
	if got := JoulesToKWh(3_600_000); got != 1 {
		t.Fatalf("kWh = %v", got)
	}
	if got := Cost(3_600_000, .25); got != .25 {
		t.Fatalf("cost = %v", got)
	}
	if got := CostPerMillionTokens(3_600_000, .25, 1000); got != 250 {
		t.Fatalf("cost per million = %v", got)
	}
	if got := TokensPerWatt(1000, 500); got != 2 {
		t.Fatalf("tok/W = %v", got)
	}
	if got, ok := CounterDelta(math.MaxUint64-2, 1, 0); !ok || got != 4 {
		t.Fatalf("uint64 wrap = %v, %v", got, ok)
	}
}
