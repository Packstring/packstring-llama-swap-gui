package main

import (
	"testing"
	"time"

	"github.com/packstring/packstring/internal/gpu"
)

func TestCaptureEnergyDoesNotRepeatHistory(t *testing.T) {
	s := NewPerfService(nil)
	base := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	card := gpu.GPU{Index: 0, Name: "Test GPU", PCIBus: 1}
	history := []gpu.TelemetryPoint{
		{At: base, PowerW: 100, PowerAvailable: true},
		{At: base.Add(5 * time.Second), PowerW: 200, PowerAvailable: true},
	}
	sample := gpu.Sample{Name: "Test GPU", PCIBus: 1, PowerW: 200, PowerAvailable: true, History: history}
	for i := 0; i < 20; i++ {
		s.captureEnergy([]gpu.GPU{card}, []gpu.Sample{sample}, base.Add(time.Duration(6+i)*time.Second))
	}
	rows := s.energy[gpu.IdentityKey(gpu.IdentityOf(card))]
	if len(rows) != 22 {
		t.Fatalf("got %d rows, want 22 (2 history + 20 refreshes)", len(rows))
	}
	for i := 1; i < len(rows); i++ {
		if !rows[i].At.After(rows[i-1].At) {
			t.Fatalf("rows not strictly ordered at %d", i)
		}
	}
}

func TestSameGPUNameDropsVendorWordsOnly(t *testing.T) {
	if !sameGPUName("NVIDIA GeForce RTX 4070 Ti SUPER", "GeForce RTX 4070 Ti SUPER") {
		t.Fatal("vendor prefix should be ignored")
	}
	if !sameGPUName("AMD Radeon(TM) RX 7900 XTX", "Radeon RX 7900 XTX") {
		t.Fatal("trademark and vendor should be ignored")
	}
	if sameGPUName("AMD Radeon RX 7900 XTX", "AMD Radeon RX 7900 XT") {
		t.Fatal("different models must not match")
	}
}
