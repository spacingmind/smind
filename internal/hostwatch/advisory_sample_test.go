package hostwatch

import (
	"context"
	"math"
	"strings"
	"testing"
	"time"
)

func readSample(t *testing.T, src ReadingSource) Reading {
	t.Helper()
	r, err := src.Reading(context.Background())
	if err != nil {
		t.Fatalf("Reading: %v", err)
	}
	return r
}

// TestHostAdvisory_SampleReadingMapsWorstValue: a Sample becomes the Reading
// the evaluator needs, taking the worst free space and disk tps over the
// volumes and disks and leaving unmeasured fields unknown (so they never trip
// a threshold).
func TestHostAdvisory_SampleReadingMapsWorstValue(t *testing.T) {
	load, tps := 4.5, 120.0
	bigFree, bigPct := uint64(500<<30), 40.0
	lowFree, lowPct := uint64(3<<30), 2.0
	s := Sample{
		Status:     StatusOK,
		Load1:      &load,
		LogicalCPU: 8,
		Volumes: []VolumeSample{
			{Status: StatusOK, FreeBytes: &bigFree, FreePct: &bigPct},
			{Status: StatusUnknown}, // unmeasured: ignored
			{Status: StatusOK, FreeBytes: &lowFree, FreePct: &lowPct},
		},
		Disks: []DiskSample{
			{Status: StatusOK, TPS: &tps},
			{Status: StatusUnknown}, // unmeasured: ignored
		},
	}
	r := SampleReading(s)
	if !r.LoadKnown || r.Load1 != load || r.LogicalCPU != 8 {
		t.Fatalf("load = %+v, want known 4.5 on 8 CPUs", r)
	}
	if !r.FreeKnown || math.Abs(r.FreeGB-3) > 1e-9 || r.FreePct != 2 {
		t.Fatalf("free = %v GB %v%% (known %v), want the worst volume 3 GB 2%%", r.FreeGB, r.FreePct, r.FreeKnown)
	}
	if !r.DiskTpsKnown || r.DiskTps != tps {
		t.Fatalf("disk tps = %v (known %v), want 120", r.DiskTps, r.DiskTpsKnown)
	}

	// Nothing measured: every field unknown, nothing to evaluate.
	u := SampleReading(Sample{Status: StatusUnknown})
	if u.LoadKnown || u.FreeKnown || u.DiskTpsKnown {
		t.Fatalf("unknown sample mapped to known fields: %+v", u)
	}
}

// TestHostAdvisory_ConsumesSampledPressure: live Samples from #1458's Source
// (here a Sampler over the fake Reader) drive the advisory evaluator with the
// configured thresholds; a source that measures nothing never raises.
func TestHostAdvisory_ConsumesSampledPressure(t *testing.T) {
	clk := &clock{t: time.Date(2026, 12, 9, 15, 0, 0, 0, time.UTC)}
	reader := &fakeReader{
		loadAvg:    LoadAvg{Load1: 20},
		loadOK:     true,
		logicalCPU: 8,
		disks:      []DiskCounter{{Device: "disk0", HasRates: true, TPS: 500}},
		disksOK:    true,
		volumes:    map[string]VolumeStat{"/wt": {FreeBytes: 50 << 30, TotalBytes: 100 << 30}},
	}
	sampler := NewSampler(reader, DefaultRoots("/wt", "", ""), WithClock(clk.now))
	src := SampleSource(sampler)
	chats := []ChatRef{{TaskID: 7, ChatID: 70}}
	adv := NewAdvisor(AdvisoryThresholds{Load1Multiplier: 2, SustainedSamples: 2, FreeSpaceMinGB: 10, FreeSpaceMinPct: 5, DiskTpsMax: 100},
		func() []ChatRef { return chats }, clk.now)

	// The first breaching sample is not sustained yet; the second is.
	if n := adv.Observe(readSample(t, src)); n != 0 {
		t.Fatalf("first breaching sample raised %d, want 0 (sustained)", n)
	}
	if n := adv.Observe(readSample(t, src)); n != 1 {
		t.Fatalf("second breaching sample raised %d, want 1", n)
	}
	got := adv.Advisories()[0]
	if got.Level != LevelRed || got.TaskID != 7 || got.ChatID != 70 {
		t.Fatalf("advisory = %+v, want red for task 7 chat 70", got)
	}
	for _, want := range []string{"load 20.0 on 8 CPUs", "disk 500 tps"} {
		if !strings.Contains(got.Summary, want) {
			t.Fatalf("summary %q misses %q", got.Summary, want)
		}
	}

	// A source that reports nothing is not pressure, however often it runs.
	stub := NewAdvisor(AdvisoryThresholds{Load1Multiplier: 2, SustainedSamples: 1}, func() []ChatRef { return chats }, clk.now)
	unknown := SampleSource(NewStubSource(nil))
	for i := 0; i < 3; i++ {
		if n := stub.Observe(readSample(t, unknown)); n != 0 {
			t.Fatalf("unknown sample raised %d advisories, want 0", n)
		}
	}
}
