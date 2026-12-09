package hostwatch

import (
	"context"
	"testing"
	"time"
)

type clock struct{ t time.Time }

func (c *clock) now() time.Time          { return c.t }
func (c *clock) advance(d time.Duration) { c.t = c.t.Add(d) }

var testTh = AdvisoryThresholds{Load1Multiplier: 2, SustainedSamples: 2, FreeSpaceMinGB: 10, FreeSpaceMinPct: 5}

func okReading() Reading {
	return Reading{Load1: 1, LogicalCPU: 8, LoadKnown: true, FreeGB: 100, FreePct: 40, FreeKnown: true}
}

func loadReading(load float64) Reading {
	r := okReading()
	r.Load1 = load
	return r
}

func advisoriesFor(a *Advisor, chat int64) int {
	n := 0
	for _, adv := range a.Advisories() {
		if adv.ChatID == chat {
			n++
		}
	}
	return n
}

// TestHostAdvisory_RateLimitedPerChat: one advisory per chat inside five
// minutes; a severity increase bypasses the limit; the limit is per chat.
func TestHostAdvisory_RateLimitedPerChat(t *testing.T) {
	clk := &clock{t: time.Date(2026, 12, 9, 15, 0, 0, 0, time.UTC)}
	chats := []ChatRef{{TaskID: 1, ChatID: 10}}
	a := NewAdvisor(testTh, func() []ChatRef { return chats }, clk.now)

	// Load 17 on 8 CPUs breaches 16, but sustainedSamples=2: the first sample alone is quiet.
	if n := a.Observe(loadReading(17)); n != 0 {
		t.Fatalf("first breaching sample raised %d, want 0 (sustained)", n)
	}
	if n := a.Observe(loadReading(17)); n != 1 {
		t.Fatalf("second breaching sample raised %d, want 1", n)
	}
	first := a.Advisories()[0]
	if first.Level != LevelWarn || first.TaskID != 1 {
		t.Fatalf("advisory = %+v, want warn for task 1", first)
	}

	// Same severity inside five minutes: no repeat.
	clk.advance(4 * time.Minute)
	if n := a.Observe(loadReading(18)); n != 0 {
		t.Fatalf("repeat inside 5m raised %d, want 0", n)
	}
	if got := a.Advisories()[0]; !got.At.Equal(first.At) {
		t.Fatalf("advisory refreshed inside the window: %v vs %v", got.At, first.At)
	}

	// Severity increase (load > 2x the threshold = red) bypasses the limit.
	clk.advance(10 * time.Second)
	if n := a.Observe(loadReading(40)); n != 1 {
		t.Fatalf("severity increase raised %d, want 1", n)
	}
	if got := a.Advisories()[0]; got.Level != LevelRed {
		t.Fatalf("level = %v, want red", got.Level)
	}

	// After five minutes the same level may repeat.
	clk.advance(5 * time.Minute)
	if n := a.Observe(loadReading(40)); n != 1 {
		t.Fatalf("repeat after 5m raised %d, want 1", n)
	}

	// A chat that appears later is advised at once; the older chat stays limited.
	chats = append(chats, ChatRef{TaskID: 2, ChatID: 20})
	clk.advance(time.Minute)
	if n := a.Observe(loadReading(40)); n != 1 {
		t.Fatalf("new chat raised %d, want exactly 1", n)
	}
	if advisoriesFor(a, 10) != 1 || advisoriesFor(a, 20) != 1 {
		t.Fatalf("advisories = %+v, want one per chat", a.Advisories())
	}
}

func TestHostAdvisory_Thresholds(t *testing.T) {
	clk := &clock{t: time.Unix(1_800_000_000, 0)}
	a := NewAdvisor(testTh, nil, clk.now)

	if lvl, _ := a.Evaluate(okReading()); lvl != LevelOK {
		t.Fatalf("healthy = %v, want ok", lvl)
	}
	// Free space is not sustained: one low sample trips it.
	low := okReading()
	low.FreeGB, low.FreePct = 8, 3
	if lvl, why := a.Evaluate(low); lvl != LevelWarn || len(why) != 1 {
		t.Fatalf("low space = %v %v, want warn with one reason", lvl, why)
	}
	low.FreeGB = 4
	if lvl, _ := a.Evaluate(low); lvl != LevelRed {
		t.Fatalf("very low space = %v, want red", lvl)
	}
	// A dip resets the sustained counter.
	a.Evaluate(loadReading(17))
	a.Evaluate(loadReading(1))
	if lvl, _ := a.Evaluate(loadReading(17)); lvl != LevelOK {
		t.Fatalf("non-consecutive breach = %v, want ok", lvl)
	}
	// Unknown measurements never trip anything.
	if lvl, _ := a.Evaluate(Reading{}); lvl != LevelOK {
		t.Fatalf("unknown reading = %v, want ok", lvl)
	}
	// diskTpsMax 0 disables the disk check.
	d := okReading()
	d.DiskTps, d.DiskTpsKnown = 99999, true
	a.Evaluate(d)
	if lvl, _ := a.Evaluate(d); lvl != LevelOK {
		t.Fatalf("disk check with max 0 = %v, want ok", lvl)
	}
}

type fakeSource struct {
	r   Reading
	err error
}

func (f fakeSource) Reading(context.Context) (Reading, error) { return f.r, f.err }

func TestHostAdvisory_RunSkipsFailedReads(t *testing.T) {
	a := NewAdvisor(AdvisoryThresholds{Load1Multiplier: 2, SustainedSamples: 1}, func() []ChatRef { return []ChatRef{{1, 1}} }, nil)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { a.Run(ctx, time.Hour, fakeSource{err: context.DeadlineExceeded}); close(done) }()
	cancel()
	<-done
	if len(a.Advisories()) != 0 {
		t.Fatal("a failed read raised an advisory")
	}
}
