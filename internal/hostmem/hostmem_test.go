package hostmem

import "testing"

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
