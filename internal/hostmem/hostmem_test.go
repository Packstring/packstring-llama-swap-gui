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
