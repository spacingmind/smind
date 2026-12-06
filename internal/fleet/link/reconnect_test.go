package link

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/wsclient"
)

// reconnectClock is a deterministic clock for reconnect tests: Sleep records the
// requested wait and releases only when Advance moves past it.
type reconnectClock struct {
	mu      sync.Mutex
	now     time.Time
	waiters []reconnectWaiter
}

type reconnectWaiter struct {
	at    time.Time
	wake  chan struct{}
	fired bool
}

func newFakeClock() *reconnectClock { return &reconnectClock{now: time.Unix(0, 0)} }

func (c *reconnectClock) Now() time.Time { c.mu.Lock(); defer c.mu.Unlock(); return c.now }

func (c *reconnectClock) Sleep(ctx context.Context, d time.Duration) bool {
	c.mu.Lock()
	at := c.now.Add(d)
	w := reconnectWaiter{at: at, wake: make(chan struct{})}
	c.waiters = append(c.waiters, w)
	c.mu.Unlock()
	select {
	case <-w.wake:
		return true
	case <-ctx.Done():
		return false
	}
}

func (c *reconnectClock) Advance(d time.Duration) {
	c.mu.Lock()
	c.now = c.now.Add(d)
	var keep []reconnectWaiter
	for i := range c.waiters {
		w := c.waiters[i]
		if !w.fired && !c.now.Before(w.at) {
			c.waiters[i].fired = true
			close(w.wake)
		} else if !w.fired {
			keep = append(keep, c.waiters[i])
		}
	}
	c.waiters = keep
	c.mu.Unlock()
}

func (c *reconnectClock) Waiters() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	n := 0
	for _, w := range c.waiters {
		if !w.fired {
			n++
		}
	}
	return n
}

func waitUntil(t *testing.T, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("condition not met")
}

func TestReconnect_RelayAndFleet_BackoffThenResume(t *testing.T) {
	// Fleet: a fake peer drops the connection; the manager redials with
	// jittered exponential backoff and, after reconnect, reports connected
	// again (the onConnected hook fires, which is what triggers state
	// refetch/resubscribe on the real client).
	e := newMgrEnv(t)
	var (
		mu        sync.Mutex
		sleeps    []time.Duration
		connected int
	)
	clk := newFakeClock()
	m := NewManager(ManagerOptions{
		Key: e.self, Registry: e.reg, Dial: e.dial, Version: "test",
		BackoffMin: 100 * time.Millisecond, BackoffMax: 800 * time.Millisecond, ApprovalPoll: 5 * time.Second,
		Jitter: func(d time.Duration) time.Duration { return d }, // deterministic: assert the schedule
		Sleep: func(ctx context.Context, d time.Duration) bool {
			mu.Lock()
			sleeps = append(sleeps, d)
			mu.Unlock()
			return clk.Sleep(ctx, d)
		},
		Now: clk.Now,
		OnConnected: func(string, Conn) {
			mu.Lock()
			connected++
			mu.Unlock()
		},
	})
	t.Cleanup(m.Close)

	// First connect succeeds.
	m.Ensure(e.hostID)
	waitUntil(t, func() bool {
		mu.Lock()
		n := connected
		mu.Unlock()
		return n >= 1 && m.Status(e.hostID).State == StateConnected
	})
	if e.dialCount() != 1 {
		t.Fatalf("dials=%d want 1", e.dialCount())
	}

	// Drop the connection (host sleep / dropped connection).
	e.callee(0).Close()
	// The manager sleeps BackoffMin before redialing after a clean drop.
	waitUntil(t, func() bool { return clk.Waiters() > 0 })
	mu.Lock()
	firstSleep := append([]time.Duration(nil), sleeps...)
	mu.Unlock()
	if len(firstSleep) == 0 || firstSleep[0] != 100*time.Millisecond {
		t.Fatalf("first backoff sleeps=%v want [100ms ...]", firstSleep)
	}

	// Make the next two dial attempts fail with a transient error so we see
	// exponential growth (not a fixed refusal retry).
	e.mu.Lock()
	base := e.dials
	e.script = func(n int, f *fakeCallee) {
		if n >= base && n < base+2 {
			f.helloErr = &wsclient.RPCError{Message: "transient"}
		}
	}
	e.mu.Unlock()

	// Release the post-disconnect sleep -> redial happens, fails, then manager sleeps with backoff.
	clk.Advance(100 * time.Millisecond)
	waitUntil(t, func() bool {
		mu.Lock()
		n := len(sleeps)
		mu.Unlock()
		return n >= 2
	})

	clk.Advance(100 * time.Millisecond) // failure 1 backoff (100ms)
	waitUntil(t, func() bool {
		mu.Lock()
		n := len(sleeps)
		mu.Unlock()
		return n >= 3
	})

	clk.Advance(200 * time.Millisecond) // failure 2 backoff (200ms, doubled)
	waitUntil(t, func() bool {
		mu.Lock()
		n := connected
		mu.Unlock()
		return n >= 2 && m.Status(e.hostID).State == StateConnected
	})

	mu.Lock()
	gotSleeps := append([]time.Duration(nil), sleeps...)
	gotConnected := connected
	mu.Unlock()

	// Schedule: 100ms (post-disconnect reset), 100ms (failure 1, min), 200ms (failure 2, doubled).
	want := []time.Duration{100 * time.Millisecond, 100 * time.Millisecond, 200 * time.Millisecond}
	if len(gotSleeps) < len(want) {
		t.Fatalf("sleeps=%v want prefix %v", gotSleeps, want)
	}
	for i := range want {
		if gotSleeps[i] != want[i] {
			t.Fatalf("sleeps=%v want prefix %v", gotSleeps, want)
		}
	}
	if gotConnected < 2 {
		t.Fatalf("onConnected calls=%d want >=2 (initial connect + refetch after reconnect)", gotConnected)
	}
	if st := m.Status(e.hostID).State; st != StateConnected {
		t.Fatalf("status=%s want connected", st)
	}
}

func TestReconnect_StopsOnShutdown(t *testing.T) {
	// Fleet: when the manager is closed (daemon shutdown), it stops
	// reconnecting and does not dial again.
	e := newMgrEnv(t)
	clk := newFakeClock()
	m := NewManager(ManagerOptions{
		Key: e.self, Registry: e.reg, Dial: e.dial, Version: "test",
		BackoffMin: 100 * time.Millisecond, BackoffMax: 800 * time.Millisecond, ApprovalPoll: 5 * time.Second,
		Jitter: func(d time.Duration) time.Duration { return d },
		Sleep:  func(ctx context.Context, d time.Duration) bool { return clk.Sleep(ctx, d) },
		Now:    clk.Now,
	})
	// Make first dial fail so the loop enters the backoff sleep.
	e.script = func(n int, f *fakeCallee) {
		f.helloErr = &wsclient.RPCError{Message: "down"}
	}
	m.Ensure(e.hostID)
	// Wait until it is sleeping (dial happened).
	waitUntil(t, func() bool { return clk.Waiters() > 0 })
	dialsAtClose := e.dialCount()
	m.cancel()
	// Release pending fake-clock sleepers so a broken shutdown loop would spin.
	for i := 0; i < 10; i++ {
		clk.Advance(200 * time.Millisecond)
		time.Sleep(10 * time.Millisecond)
	}
	// Give it a moment; no further dials should happen.
	time.Sleep(50 * time.Millisecond)
	if got := e.dialCount(); got != dialsAtClose {
		t.Fatalf("dials after shutdown=%d want %d (no reconnect after shutdown)", got, dialsAtClose)
	}
}
