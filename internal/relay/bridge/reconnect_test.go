package bridge

import (
	"sync"
	"testing"
	"time"
)

func TestReconnect_RelayAndFleet_BackoffThenResume(t *testing.T) {
	// Relay: a fake relay connection drops; the hub redials with jittered
	// exponential backoff and resumes the session after reconnect.
	clock := newFakeClock()
	var (
		mu         sync.Mutex
		jitterSeen []time.Duration
	)
	f := newHubFixture(t, Options{Clock: clock, Jitter: func(d time.Duration) time.Duration {
		mu.Lock()
		jitterSeen = append(jitterSeen, d)
		mu.Unlock()
		return d
	}})
	proxy := f.viaProxy()
	approvedWindow(t, f, 1)
	f.start(nil)
	d := f.newDevice(false, "d")
	d.connect()
	d.mustList()
	before := f.hub.snapshotSessions()

	// Drop the connection (host sleep / dropped connection).
	proxy.setBlackhole(true)
	clock.Advance(30 * time.Second)
	mu.Lock()
	n := len(jitterSeen)
	mu.Unlock()
	if n != 0 {
		t.Fatalf("reconnect started after 30 s of silence (jitter calls %d); the rule is 75 s", n)
	}
	advanceUntil(t, clock, time.Second, 60, "the 75 s dead-stream rule to start a reconnect", func() bool {
		mu.Lock()
		defer mu.Unlock()
		return len(jitterSeen) > 0
	})
	mu.Lock()
	first := append([]time.Duration(nil), jitterSeen...)
	mu.Unlock()
	if len(first) == 0 || first[0] != time.Second {
		t.Fatalf("first reconnect backoff = %v, want 1s (jittered exponential backoff, min bound)", first)
	}

	// Heal the path; the daemon reconnects and resumes the session in place.
	proxy.setBlackhole(false)
	proxy.killAll()
	stopAdvancing := make(chan struct{})
	go func() {
		for {
			select {
			case <-stopAdvancing:
				return
			default:
				clock.Advance(time.Second)
				time.Sleep(10 * time.Millisecond)
			}
		}
	}()
	defer close(stopAdvancing)
	waitFor(t, "the session to be resumed on the new relay connection", func() bool { return f.hub.resumedSince(before) })
	d.mustList()
}

func TestReconnect_StopsOnShutdown(t *testing.T) {
	// Relay: when the hub's context is cancelled (daemon shutdown), Run
	// returns and does not keep reconnecting.
	clock := newFakeClock()
	f := newHubFixture(t, Options{Clock: clock, Jitter: func(d time.Duration) time.Duration { return d }})
	proxy := f.viaProxy()
	approvedWindow(t, f, 1)
	f.start(nil)

	// Force a reconnect cycle, then shut down.
	proxy.killAll()
	clock.Advance(time.Second)
	f.cancel()
	select {
	case <-f.done:
	case <-time.After(fixtureTimeout):
		t.Fatal("hub did not stop on shutdown")
	}
}
