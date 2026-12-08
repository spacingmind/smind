package connectivity

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"
)

// fakeProbe records probe calls and answers per host.
type fakeProbe struct {
	mu    sync.Mutex
	calls []string
	errs  map[string]error
}

func (f *fakeProbe) probe(_ context.Context, host string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, host)
	return f.errs[host]
}

func (f *fakeProbe) setErr(host string, err error) {
	f.mu.Lock()
	f.errs[host] = err
	f.mu.Unlock()
}

func (f *fakeProbe) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.calls)
}

// clock is a settable time source for the tracker and the prober.
type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) now() time.Time  { c.mu.Lock(); defer c.mu.Unlock(); return c.t }
func (c *clock) set(t time.Time) { c.mu.Lock(); c.t = t; c.mu.Unlock() }
func (c *clock) add(d time.Duration) time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
	return c.t
}

var testEpoch = time.Date(2026, 12, 8, 14, 0, 0, 0, time.UTC)

func TestConnectivity_ProberOnlyWhileActive(t *testing.T) {
	clk := &clock{t: testEpoch}
	tr := New()
	tr.SetNow(clk.now)
	tr.MarkDown("down.example", "prov", "boom")

	var notices []HostState
	f := &fakeProbe{errs: map[string]error{"down.example": errors.New("still down")}}
	active := false
	p := NewProber(ProberOptions{
		Tracker: tr, Probe: f.probe, Now: clk.now,
		Active:      func() bool { return active },
		OnNotice:    func(h HostState) { notices = append(notices, h) },
		NoticeAfter: time.Minute,
	})

	// Inactive: no probe, no notice, even long past the notice window.
	p.Tick(clk.add(10 * time.Minute))
	if f.count() != 0 {
		t.Fatalf("probes while inactive = %d, want 0", f.count())
	}
	if len(notices) != 0 {
		t.Fatalf("notices while inactive = %d, want 0", len(notices))
	}

	// Active: the known host is probed and the overdue notice fires once.
	active = true
	p.Tick(clk.add(time.Second))
	if f.count() != 1 {
		t.Fatalf("probes while active = %d, want 1", f.count())
	}
	if len(notices) != 1 || notices[0].Host != "down.example" {
		t.Fatalf("notices = %+v, want one for down.example", notices)
	}
}

func TestConnectivity_ProberBackoff(t *testing.T) {
	clk := &clock{t: testEpoch}
	tr := New()
	tr.SetNow(clk.now)
	tr.MarkDown("flaky.example", "prov", "boom")

	f := &fakeProbe{errs: map[string]error{"flaky.example": errors.New("nxdomain")}}
	p := NewProber(ProberOptions{
		Tracker: tr, Probe: f.probe, Now: clk.now,
		BackoffBase: time.Second, BackoffMax: 4 * time.Second, OKRefresh: time.Minute,
	})

	p.Tick(clk.now())
	if f.count() != 1 {
		t.Fatalf("first probe = %d calls, want 1", f.count())
	}
	// First failure backs off 1s: not due before then.
	p.Tick(clk.add(500 * time.Millisecond))
	if f.count() != 1 {
		t.Fatalf("probe before backoff = %d calls, want 1", f.count())
	}
	// Second failure backs off 2s, then 4s, then the 4s cap.
	for i, wait := range []time.Duration{time.Second, 2 * time.Second, 4 * time.Second, 4 * time.Second} {
		p.Tick(clk.add(wait))
		if got, want := f.count(), i+2; got != want {
			t.Fatalf("after backoff step %d: probes = %d, want %d", i, got, want)
		}
	}
	if got := p.backoff(1); got != time.Second {
		t.Fatalf("backoff(1) = %s, want 1s", got)
	}
	if got := p.backoff(20); got != 4*time.Second {
		t.Fatalf("backoff(20) = %s, want the 4s cap", got)
	}

	// A success resets the schedule to the healthy refresh.
	f.setErr("flaky.example", nil)
	p.Tick(clk.add(4 * time.Second))
	if got := tr.Snapshot()[0].State; got != StateOK {
		t.Fatalf("state after a successful probe = %s, want ok", got)
	}
	before := f.count()
	p.Tick(clk.add(30 * time.Second))
	if f.count() != before {
		t.Fatalf("probe before the healthy refresh: %d -> %d", before, f.count())
	}
	p.Tick(clk.add(time.Minute))
	if f.count() != before+1 {
		t.Fatalf("probe at the healthy refresh = %d, want %d", f.count(), before+1)
	}
}

func TestConnectivity_ProberDegradedThenDown(t *testing.T) {
	clk := &clock{t: testEpoch}
	tr := New()
	tr.SetNow(clk.now)
	// A known, currently healthy host.
	tr.MarkDown("host.example", "prov", "earlier")
	tr.MarkUp("host.example")
	var ups int
	tr.OnUp(func(HostState) { ups++ })

	f := &fakeProbe{errs: map[string]error{"host.example": errors.New("no answer")}}
	p := NewProber(ProberOptions{Tracker: tr, Probe: f.probe, Now: clk.now})

	p.Tick(clk.now())
	if got := tr.Snapshot()[0].State; got != StateDegraded {
		t.Fatalf("state after one failed probe = %s, want degraded", got)
	}
	if tr.IsDown("host.example") {
		t.Fatal("one failed probe must not declare the host down")
	}
	p.Tick(clk.add(DefaultBackoffBase))
	if got := tr.Snapshot()[0].State; got != StateDown {
		t.Fatalf("state after two failed probes = %s, want down", got)
	}

	// Recovery: a successful probe marks it ok and fires OnUp.
	f.setErr("host.example", nil)
	p.Tick(clk.add(DefaultBackoffMax))
	if got := tr.Snapshot()[0].State; got != StateOK {
		t.Fatalf("state after recovery = %s, want ok", got)
	}
	if ups != 1 {
		t.Fatalf("OnUp calls = %d, want 1", ups)
	}
}

func TestConnectivity_NoticeAfterThreshold(t *testing.T) {
	clk := &clock{t: testEpoch}
	tr := New()
	tr.SetNow(clk.now)
	tr.MarkDown("down.example", "prov", "boom")

	var notices []HostState
	f := &fakeProbe{errs: map[string]error{"down.example": errors.New("still down")}}
	p := NewProber(ProberOptions{
		Tracker: tr, Probe: f.probe, Now: clk.now,
		OnNotice: func(h HostState) { notices = append(notices, h) },
	})

	p.Tick(clk.add(4 * time.Minute))
	if len(notices) != 0 {
		t.Fatalf("notices before the window = %d, want 0", len(notices))
	}
	p.Tick(clk.add(time.Minute))
	if len(notices) != 1 {
		t.Fatalf("notices after the window = %d, want 1", len(notices))
	}
	p.Tick(clk.add(time.Minute))
	if len(notices) != 1 {
		t.Fatalf("a later tick re-notified: %d notices, want 1", len(notices))
	}

	// Recovery ends the down period; a new one notifies again.
	p.Tick(clk.add(DefaultBackoffMax))
	f.setErr("down.example", nil)
	p.Tick(clk.add(DefaultBackoffMax))
	if got := tr.Snapshot()[0].State; got != StateOK {
		t.Fatalf("state after recovery = %s, want ok", got)
	}
	tr.MarkDown("down.example", "prov", "boom again")
	f.setErr("down.example", errors.New("down again"))
	p.Tick(clk.add(DefaultNoticeAfter + time.Second))
	if len(notices) != 2 {
		t.Fatalf("notices after a second outage = %d, want 2", len(notices))
	}
}
