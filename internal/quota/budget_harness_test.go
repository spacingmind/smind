package quota

import (
	"context"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/accounts"
	"github.com/spacingmind/smind/internal/store"
)

// fakeClock is the one clock a test runs on.
type fakeClock struct {
	mu sync.Mutex
	t  time.Time
}

func newFakeClock() *fakeClock {
	return &fakeClock{t: time.Now().UTC().Truncate(time.Millisecond)}
}

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *fakeClock) Advance(d time.Duration) {
	c.mu.Lock()
	c.t = c.t.Add(d)
	c.mu.Unlock()
}

func (c *fakeClock) Set(t time.Time) {
	c.mu.Lock()
	c.t = t
	c.mu.Unlock()
}

func a3aWait(t testing.TB, ch <-chan struct{}, n int, label string) {
	t.Helper()
	for i := 0; i < n; i++ {
		select {
		case <-ch:
		case <-time.After(5 * time.Second):
			t.Fatalf("timed out waiting for %s (%d/%d)", label, i, n)
		}
	}
}

func a3aEventually(t testing.TB, label string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("condition %q not met within 5s", label)
}

// fakeReportFetcher is a ReportFetcher whose behaviour a test scripts.
type fakeReportFetcher struct {
	calls atomic.Int32
	fn    func(ctx context.Context, a accounts.Account) (Report, error)
}

func (f *fakeReportFetcher) Fetch(ctx context.Context, a accounts.Account) (Report, error) {
	f.calls.Add(1)
	if f.fn != nil {
		return f.fn(ctx, a)
	}
	return availableTestReport(), nil
}

func (f *fakeReportFetcher) Calls() int { return int(f.calls.Load()) }

func availableTestReport() Report {
	used := 10.0
	return Report{Status: StatusAvailable, PlanLabel: "pro", Windows: []Window{newWindow("five_hour", "5-hour", "5h", true, &used, nil)}}
}

// env is a store, registry and Poller on a fake clock. restart() rebuilds
// everything over the same database file, like a daemon restart.
type env struct {
	t    testing.TB
	path string
	clk  *fakeClock
	mk   func(reg *accounts.Registry, clk *fakeClock) ReportFetcher
	opts []Option

	st  *store.Store
	reg *accounts.Registry
	p   *Poller
}

func newEnv(t testing.TB, mk func(reg *accounts.Registry, clk *fakeClock) ReportFetcher, opts ...Option) *env {
	t.Helper()
	e := &env{t: t, path: filepath.Join(t.TempDir(), "smind.db"), clk: newFakeClock(), mk: mk}
	e.opts = append([]Option{WithClock(e.clk.Now), WithJitter(func() float64 { return 0 })}, opts...)
	e.open()
	t.Cleanup(func() {
		e.p.Close()
		e.st.Close()
	})
	return e
}

func (e *env) open() {
	e.t.Helper()
	st, err := store.Open(e.path)
	if err != nil {
		e.t.Fatalf("store.Open() error = %v", err)
	}
	e.st = st
	e.reg = accounts.New(st)
	e.p = New(st, e.reg, e.mk(e.reg, e.clk), e.opts...)
}

// restart closes the poller and the store and reopens both at the same path.
func (e *env) restart() {
	e.t.Helper()
	e.p.Close()
	if err := e.st.Close(); err != nil {
		e.t.Fatalf("store.Close() error = %v", err)
	}
	e.open()
}

// addOAuth creates a test API-key account in the registry.
func (e *env) addOAuth(token string) int64 {
	e.t.Helper()
	return e.addOAuthExpiring("anthropic", token, time.Now().Add(100000*time.Hour))
}

func (e *env) addOAuthExpiring(provider, token string, _ time.Time) int64 {
	e.t.Helper()
	a, err := e.reg.AddAPIKey(provider, "acct", token)
	if err != nil {
		e.t.Fatalf("AddAPIKey() error = %v", err)
	}
	return a.ID
}

func (e *env) touch(id int64) Result   { return e.p.Touch(context.Background(), id) }
func (e *env) refresh(id int64) Result { return e.p.Refresh(context.Background(), id) }
