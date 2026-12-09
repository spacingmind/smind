package hostwatch

import (
	"context"
	"encoding/binary"
	"math"
	"testing"
	"time"
)

type fakeReader struct {
	loadAvg    LoadAvg
	loadOK     bool
	logicalCPU int
	disks      []DiskCounter
	disksOK    bool
	volumes    map[string]VolumeStat
}

func (f *fakeReader) ReadLoadAvg(context.Context) (LoadAvg, bool, error) {
	return f.loadAvg, f.loadOK, nil
}

func (f *fakeReader) ReadLogicalCPU(context.Context) (int, error) {
	return f.logicalCPU, nil
}

func (f *fakeReader) ReadDiskCounters(context.Context) ([]DiskCounter, bool, error) {
	return f.disks, f.disksOK, nil
}

func (f *fakeReader) ReadVolumeStat(_ context.Context, path string) (VolumeStat, bool, error) {
	st, ok := f.volumes[path]
	return st, ok, nil
}

func TestHostSampler_LoadsFromFakeReader(t *testing.T) {
	now := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }

	const gib = uint64(1024 * 1024 * 1024)
	reader := &fakeReader{
		loadAvg:    LoadAvg{Load1: 3.5, Load15: 2.25},
		loadOK:     true,
		logicalCPU: 10,
		disks: []DiskCounter{
			{Device: "disk0", Transfers: 1000, TotalMB: 500},
			{Device: "disk6", Transfers: 2000, TotalMB: 1000},
		},
		disksOK: true,
		volumes: map[string]VolumeStat{
			"/scratch/worktrees": {MountPoint: "/Volumes/SN7100", Device: "/dev/disk6s1", FreeBytes: 50 * gib, TotalBytes: 500 * gib},
			"/scratch/home":      {MountPoint: "/", Device: "/dev/disk0s1", FreeBytes: 25 * gib, TotalBytes: 250 * gib},
			"/scratch/gocache":   {MountPoint: "/Volumes/SN7100", Device: "/dev/disk6s1", FreeBytes: 50 * gib, TotalBytes: 500 * gib},
		},
	}

	roots := DefaultRoots("/scratch/worktrees", "/scratch/home", "/scratch/gocache")
	if len(roots) != 3 {
		t.Fatalf("DefaultRoots len = %d, want 3", len(roots))
	}

	sampler := NewSampler(reader, roots, WithClock(clock))

	// First sample: cumulative counters have no prior baseline, so disk rates
	// are unknown while load, CPU, and free space are populated deterministically.
	s1, err := sampler.Sample(context.Background())
	if err != nil {
		t.Fatalf("first Sample: %v", err)
	}
	if s1.Status != StatusOK {
		t.Fatalf("s1.Status = %q, want %q", s1.Status, StatusOK)
	}
	if !s1.SampledAt.Equal(now) {
		t.Fatalf("s1.SampledAt = %v, want %v", s1.SampledAt, now)
	}
	if s1.LogicalCPU != 10 {
		t.Fatalf("s1.LogicalCPU = %d, want 10", s1.LogicalCPU)
	}
	if s1.Load1 == nil || *s1.Load1 != 3.5 {
		t.Fatalf("s1.Load1 = %v, want 3.5", s1.Load1)
	}
	if s1.Load15 == nil || *s1.Load15 != 2.25 {
		t.Fatalf("s1.Load15 = %v, want 2.25", s1.Load15)
	}
	if len(s1.Disks) != 2 || s1.Disks[0].Status != StatusUnknown || s1.Disks[0].TPS != nil {
		t.Fatalf("s1.Disks = %+v, want 2 unknown disks on first cumulative sample", s1.Disks)
	}
	if len(s1.Volumes) != 3 {
		t.Fatalf("s1.Volumes len = %d, want 3", len(s1.Volumes))
	}
	for _, v := range s1.Volumes {
		if v.Status != StatusOK || v.FreeBytes == nil || v.TotalBytes == nil || v.FreePct == nil {
			t.Fatalf("volume %s incomplete: %+v", v.Role, v)
		}
		if math.Abs(*v.FreePct-10.0) > 1e-9 {
			t.Fatalf("volume %s FreePct = %v, want 10.0", v.Role, *v.FreePct)
		}
	}

	// Second sample 10 seconds later: delta TPS and MB/s are computed deterministically
	// and attached to both Disks and matching Volumes.
	now = now.Add(10 * time.Second)
	reader.disks = []DiskCounter{
		{Device: "disk0", Transfers: 2500, TotalMB: 650},   // +1500 xfrs / 10s = 150 tps, +150 MB / 10s = 15 MB/s
		{Device: "disk6", Transfers: 12000, TotalMB: 1560}, // +10000 xfrs / 10s = 1000 tps, +560 MB / 10s = 56 MB/s
	}

	s2, err := sampler.Sample(context.Background())
	if err != nil {
		t.Fatalf("second Sample: %v", err)
	}
	if len(s2.Disks) != 2 {
		t.Fatalf("s2.Disks len = %d, want 2", len(s2.Disks))
	}
	if s2.Disks[0].TPS == nil || math.Abs(*s2.Disks[0].TPS-150.0) > 1e-9 || s2.Disks[0].MBPerSec == nil || math.Abs(*s2.Disks[0].MBPerSec-15.0) > 1e-9 {
		t.Fatalf("s2.Disks[0] = %+v, want 150 tps / 15 MB/s", s2.Disks[0])
	}
	if s2.Disks[1].TPS == nil || math.Abs(*s2.Disks[1].TPS-1000.0) > 1e-9 || s2.Disks[1].MBPerSec == nil || math.Abs(*s2.Disks[1].MBPerSec-56.0) > 1e-9 {
		t.Fatalf("s2.Disks[1] = %+v, want 1000 tps / 56 MB/s", s2.Disks[1])
	}
	if s2.Volumes[0].DiskTPS == nil || math.Abs(*s2.Volumes[0].DiskTPS-1000.0) > 1e-9 {
		t.Fatalf("worktrees volume DiskTPS = %v, want 1000", s2.Volumes[0].DiskTPS)
	}
	if s2.Volumes[1].DiskTPS == nil || math.Abs(*s2.Volumes[1].DiskTPS-150.0) > 1e-9 {
		t.Fatalf("smind_home volume DiskTPS = %v, want 150", s2.Volumes[1].DiskTPS)
	}
}

func TestDarwinParse_LoadavgAndIOStat(t *testing.T) {
	// 1. Raw 64-bit Darwin struct loadavg (24 bytes, fscale = 2048).
	raw := make([]byte, 24)
	const fscale = 2048
	binary.LittleEndian.PutUint32(raw[0:4], uint32(2.5*fscale))  // load1 = 2.5
	binary.LittleEndian.PutUint32(raw[4:8], uint32(1.75*fscale)) // load5 = 1.75
	binary.LittleEndian.PutUint32(raw[8:12], uint32(1.25*fscale))
	binary.LittleEndian.PutUint64(raw[16:24], fscale)

	la, err := ParseDarwinLoadavgRaw(raw)
	if err != nil {
		t.Fatalf("ParseDarwinLoadavgRaw: %v", err)
	}
	if math.Abs(la.Load1-2.5) > 1e-9 || math.Abs(la.Load15-1.25) > 1e-9 {
		t.Fatalf("ParseDarwinLoadavgRaw = %+v, want {2.5, 1.25}", la)
	}
	if _, err := ParseDarwinLoadavgRaw([]byte{1, 2, 3}); err == nil {
		t.Fatal("expected error for short raw loadavg")
	}

	// 2. Text fixture from `sysctl -n vm.loadavg`.
	textLA, err := ParseDarwinLoadavgText("{ 1.34 1.55 2.21 }\n")
	if err != nil {
		t.Fatalf("ParseDarwinLoadavgText: %v", err)
	}
	if math.Abs(textLA.Load1-1.34) > 1e-9 || math.Abs(textLA.Load15-2.21) > 1e-9 {
		t.Fatalf("ParseDarwinLoadavgText = %+v, want {1.34, 2.21}", textLA)
	}
	if _, err := ParseDarwinLoadavgText("{ bad }"); err == nil {
		t.Fatal("expected error for malformed loadavg text")
	}

	// 3. Cumulative `iostat -d -I` fixture.
	iostatCumulative := `
              disk0               disk6
    KB/t xfrs   MB     KB/t xfrs   MB
   26.96 5337203 140529.48     5.02 73838213 362202.83
`
	counters, err := ParseDarwinIOStat(iostatCumulative)
	if err != nil {
		t.Fatalf("ParseDarwinIOStat cumulative: %v", err)
	}
	if len(counters) != 2 {
		t.Fatalf("counters len = %d, want 2", len(counters))
	}
	if counters[0].Device != "disk0" || counters[0].HasRates || counters[0].Transfers != 5337203 || math.Abs(counters[0].TotalMB-140529.48) > 1e-6 {
		t.Fatalf("counters[0] = %+v", counters[0])
	}
	if counters[1].Device != "disk6" || counters[1].HasRates || counters[1].Transfers != 73838213 || math.Abs(counters[1].TotalMB-362202.83) > 1e-6 {
		t.Fatalf("counters[1] = %+v", counters[1])
	}

	// 4. Rate `iostat -d` fixture.
	iostatRates := `
              disk0               disk6
    KB/t  tps  MB/s     KB/t  tps  MB/s
   26.96  401 10.57     5.02 5552 27.23
`
	rates, err := ParseDarwinIOStat(iostatRates)
	if err != nil {
		t.Fatalf("ParseDarwinIOStat rates: %v", err)
	}
	if len(rates) != 2 || !rates[0].HasRates || rates[0].TPS != 401 || math.Abs(rates[0].MBPerSec-10.57) > 1e-6 {
		t.Fatalf("rates[0] = %+v", rates[0])
	}
	if !rates[1].HasRates || rates[1].TPS != 5552 || math.Abs(rates[1].MBPerSec-27.23) > 1e-6 {
		t.Fatalf("rates[1] = %+v", rates[1])
	}

	// 5. BaseDiskName normalization.
	if got := BaseDiskName("/dev/disk3s1s1"); got != "disk3" {
		t.Fatalf("BaseDiskName(/dev/disk3s1s1) = %q, want disk3", got)
	}
	if got := BaseDiskName("/dev/rdisk12s2"); got != "disk12" {
		t.Fatalf("BaseDiskName(/dev/rdisk12s2) = %q, want disk12", got)
	}
	if got := BaseDiskName("tmpfs"); got != "" {
		t.Fatalf("BaseDiskName(tmpfs) = %q, want empty", got)
	}
}

func TestStubSource_ReturnsUnknownNoError(t *testing.T) {
	fixed := time.Date(2026, 12, 9, 12, 30, 0, 0, time.UTC)
	roots := DefaultRoots("/scratch/wt", "/scratch/home", "/scratch/gocache")
	src := NewStubSource(roots, WithClock(func() time.Time { return fixed }))

	s, err := src.Sample(context.Background())
	if err != nil {
		t.Fatalf("StubSource.Sample returned error: %v", err)
	}
	if s.Status != StatusUnknown {
		t.Fatalf("s.Status = %q, want %q", s.Status, StatusUnknown)
	}
	if s.Load1 != nil || s.Load15 != nil {
		t.Fatalf("expected nil loads on stub, got load1=%v load15=%v", s.Load1, s.Load15)
	}
	if s.LogicalCPU != 0 {
		t.Fatalf("expected LogicalCPU=0 on stub, got %d", s.LogicalCPU)
	}
	if len(s.Disks) != 0 {
		t.Fatalf("expected no disks on stub, got %+v", s.Disks)
	}
	if len(s.Volumes) != 3 {
		t.Fatalf("expected 3 unknown volume entries, got %d", len(s.Volumes))
	}
	for _, v := range s.Volumes {
		if v.Status != StatusUnknown || v.FreeBytes != nil || v.TotalBytes != nil || v.FreePct != nil {
			t.Fatalf("stub volume %s should be unknown: %+v", v.Role, v)
		}
	}
}
