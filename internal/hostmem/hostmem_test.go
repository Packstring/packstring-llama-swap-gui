package hostmem

import (
	"encoding/binary"
	"testing"
	"time"

	"github.com/packstring/packstring/internal/library"
)

func TestCommitCheck(t *testing.T) {
	stats := CommitStats{CommitTotalBytes: 6 << 30, CommitLimitBytes: 10 << 30, PhysicalTotalBytes: 8 << 30}
	if got := Check(stats, 2<<30, 1<<30, 1<<30); got.State != CommitOK || got.AvailableBytes != 4<<30 {
		t.Fatalf("fit = %+v", got)
	}
	if got := Check(stats, 4<<30, 1, 1<<30); got.State != CommitBlock || got.RequiredBytes != (4<<30)+1 {
		t.Fatalf("block = %+v", got)
	}
	noPage := CommitStats{CommitLimitBytes: 8 << 30, PhysicalTotalBytes: 8 << 30}
	if got := Check(noPage, 0, 0, 1<<30); got.State != CommitWarning || !got.PageFileWarning {
		t.Fatalf("page file warning = %+v", got)
	}
}

func TestSharedGrowth(t *testing.T) {
	samples := []ProcessMemory{
		{Shared: []SharedUsage{{LUID: "luid_a", SharedBytes: 10}, {LUID: "luid_b", SharedBytes: 50}}},
		{Shared: []SharedUsage{{LUID: "luid_a", SharedBytes: 20}, {LUID: "luid_b", SharedBytes: 40}}},
		{Shared: []SharedUsage{{LUID: "luid_a", SharedBytes: 35}, {LUID: "luid_b", SharedBytes: 50}}},
	}
	got := SharedGrowth(samples)
	if got["luid_a"] != 25 || got["luid_b"] != 0 {
		t.Fatalf("growth = %#v", got)
	}
}

func TestMemoryPoolRules(t *testing.T) {
	stats := CommitStats{CommitLimitBytes: 85 << 30, PhysicalTotalBytes: 63 << 30}
	if got := CommitPoolMiB(stats, 8192); got != 78848 {
		t.Fatalf("commit pool = %d MiB, want 78848", got)
	}
	if !PoolFits(40000, 30000, 70000) || PoolFits(40000, 30001, 70000) {
		t.Fatal("two GPU-fitting MoE spill reservations were not bounded by the RAM pool")
	}
	if !MappedFitsPhysical(stats, 8192, 55*1024) || MappedFitsPhysical(stats, 8192, 56*1024) {
		t.Fatal("mapped physical-RAM boundary was not enforced")
	}
	if !LockedFits(stats, 8192, 55*1024) || LockedFits(stats, 8192, 56*1024) {
		t.Fatal("mlock physical-RAM boundary was not enforced")
	}
}

func TestSystemProcessInformationWalk(t *testing.T) {
	rowSize := 320
	buf := make([]byte, rowSize*2)
	binary.LittleEndian.PutUint32(buf[0:], uint32(rowSize))
	binary.LittleEndian.PutUint32(buf[16:], 7)
	binary.LittleEndian.PutUint64(buf[80:], 1234)
	binary.LittleEndian.PutUint32(buf[rowSize+16:], 19)
	binary.LittleEndian.PutUint64(buf[rowSize+80:], 5678)
	got, err := parseSystemProcessInformation(buf)
	if err != nil || got[1234] != 7 || got[5678] != 19 {
		t.Fatalf("walk = %#v, err %v", got, err)
	}
}

type fakeIOProbe struct {
	rows []map[int]ProcessIO
	call int
}

func (p *fakeIOProbe) SampleIO(pids []int) (map[int]ProcessIO, error) {
	if len(pids) == 0 {
		return map[int]ProcessIO{}, nil
	}
	if p.call >= len(p.rows) {
		return map[int]ProcessIO{}, nil
	}
	row := p.rows[p.call]
	p.call++
	return row, nil
}

func TestThrashSamplerEpisodesAndVanishedPID(t *testing.T) {
	base := time.Unix(100, 0)
	rows := []map[int]ProcessIO{
		{7: {PID: 7, At: base, ReadBytes: 0, HardFaults: 0}},
		{7: {PID: 7, At: base.Add(time.Second), ReadBytes: 200, HardFaults: 20}},
		{7: {PID: 7, At: base.Add(2 * time.Second), ReadBytes: 400, HardFaults: 40}},
		{7: {PID: 7, At: base.Add(3 * time.Second), ReadBytes: 410, HardFaults: 40}},
		{7: {PID: 7, At: base.Add(4 * time.Second), ReadBytes: 610, HardFaults: 60}},
		{7: {PID: 7, At: base.Add(5 * time.Second), ReadBytes: 810, HardFaults: 80}},
		{7: {PID: 7, At: base.Add(6 * time.Second), ReadBytes: 1010, HardFaults: 100}},
	}
	probe := &fakeIOProbe{rows: rows}
	s := NewThrashSampler(probe, library.ThrashThresholds{Window: 2 * time.Second, ReadBytesPerSecond: 100, HardFaultsPerSec: 10, SustainedIntervals: 2}, 5)
	if events, _ := s.Tick([]int{7}, base); len(events) != 0 || s.Thrashing(7) {
		t.Fatalf("first sample = %+v", events)
	}
	if events, _ := s.Tick([]int{7}, base.Add(time.Second)); len(events) != 0 {
		t.Fatalf("one interval = %+v", events)
	}
	if events, _ := s.Tick([]int{7}, base.Add(2*time.Second)); len(events) != 1 || !events[0].Started || !s.Thrashing(7) {
		t.Fatalf("start = %+v", events)
	}
	if events, _ := s.Tick([]int{7}, base.Add(3*time.Second)); len(events) != 1 || !events[0].Cleared || s.Thrashing(7) {
		t.Fatalf("clear = %+v", events)
	}
	if events, _ := s.Tick(nil, base.Add(4*time.Second)); len(events) != 0 || s.Thrashing(7) {
		t.Fatalf("vanished PID = %+v", events)
	}
	if events, _ := s.Tick([]int{7}, base.Add(4*time.Second)); len(events) != 0 {
		t.Fatalf("new PID baseline = %+v", events)
	}
	if events, _ := s.Tick([]int{7}, base.Add(5*time.Second)); len(events) != 0 {
		t.Fatalf("new PID first interval = %+v", events)
	}
	if events, _ := s.Tick([]int{7}, base.Add(6*time.Second)); len(events) != 1 || !events[0].Started {
		t.Fatalf("second episode = %+v", events)
	}
}
