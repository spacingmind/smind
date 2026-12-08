package prwatch

import (
	"context"
	"fmt"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/forge"
	"github.com/spacingmind/smind/internal/store"
)

// fakeForge is a scripted forge client that counts its calls.
type fakeForge struct {
	forge.Provider
	mu       sync.Mutex
	open     []forge.PR
	byNumber map[int]forge.PR
	details  forge.PRDetails
	listErr  error
	status   forge.AuthStatus
	lists    int
	prs      int
	dets     int
	repos    int
	statuses int
}

func (f *fakeForge) Name() string { return "fake" }
func (f *fakeForge) Repo(context.Context, string) (forge.Repo, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.repos++
	return forge.Repo{Host: "github.com", NameWithOwner: "o/r"}, nil
}
func (f *fakeForge) OpenPRs(context.Context, string) ([]forge.PR, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lists++
	if f.listErr != nil {
		return nil, f.listErr
	}
	return append([]forge.PR(nil), f.open...), nil
}
func (f *fakeForge) PR(_ context.Context, _ string, n int) (forge.PR, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.prs++
	return f.byNumber[n], nil
}
func (f *fakeForge) PRDetails(context.Context, string, int) (forge.PRDetails, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.dets++
	return f.details, nil
}
func (f *fakeForge) Status(context.Context) (forge.AuthStatus, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.statuses++
	return f.status, nil
}
func (f *fakeForge) counts() (lists, prs, dets int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.lists, f.prs, f.dets
}

type fakeSink struct {
	mu        sync.Mutex
	events    []store.PRWatchEvent
	completed int
}

func (s *fakeSink) Events(_ store.PRWatch, evs []store.PRWatchEvent) {
	s.mu.Lock()
	s.events = append(s.events, evs...)
	s.mu.Unlock()
}
func (s *fakeSink) Completed(store.PRWatch) { s.mu.Lock(); s.completed++; s.mu.Unlock() }
func (s *fakeSink) names() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []string
	for _, e := range s.events {
		out = append(out, e.Event)
	}
	return out
}

type rig struct {
	t    *testing.T
	db   *store.Store
	ws   store.Workspace
	f    *fakeForge
	sink *fakeSink
	p    *Poller
	now  time.Time
}

func newRig(t *testing.T) *rig {
	t.Helper()
	db, err := store.Open(filepath.Join(t.TempDir(), "smind.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	ws, err := db.CreateWorkspace(store.Workspace{Path: t.TempDir(), Title: "w"})
	if err != nil {
		t.Fatal(err)
	}
	r := &rig{t: t, db: db, ws: ws, f: &fakeForge{byNumber: map[int]forge.PR{}}, sink: &fakeSink{}, now: time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC)}
	r.p = &Poller{DB: db, Provider: func() forge.Provider { return r.f }, Now: func() time.Time { return r.now }, Sink: r.sink}
	return r
}

func (r *rig) watch(n int) store.PRWatch {
	r.t.Helper()
	task, err := r.db.CreateTask(store.Task{WorkspaceID: r.ws.ID, Title: fmt.Sprintf("t%d", n)})
	if err != nil {
		r.t.Fatal(err)
	}
	w, _, err := r.db.CreatePRWatch(store.PRWatch{TaskID: task.ID, WorkspaceID: r.ws.ID, Repo: "o/r", PRNumber: n, CreatedBy: "human", PollMinutes: 5}, r.now)
	if err != nil {
		r.t.Fatal(err)
	}
	return w
}

func pr(n int, sha, checks string, failed int) forge.PR {
	return forge.PR{Number: n, Repo: "o/r", URL: fmt.Sprintf("https://github.com/o/r/pull/%d", n), State: forge.PRStateOpen, HeadSha: sha, BaseRef: "develop",
		Mergeable: forge.MergeableYes, ReviewDecision: forge.ReviewNone, Checks: &forge.Checks{State: checks, Failed: failed, Total: 2}, UpdatedAt: "t0"}
}

func (r *rig) tick(advance time.Duration) {
	r.now = r.now.Add(advance)
	r.p.Tick(context.Background())
}

func TestWatchPoller_NoWatchesNoCalls(t *testing.T) {
	r := newRig(t)
	r.f.open = []forge.PR{pr(1, "a", forge.ChecksPending, 0)}
	for i := 0; i < 5; i++ {
		r.tick(10 * time.Minute)
	}
	if l, p, d := r.f.counts(); l+p+d+r.f.repos != 0 {
		t.Fatalf("calls with zero watches: lists=%d prs=%d details=%d repos=%d", l, p, d, r.f.repos)
	}
}

func TestWatchPoller_PollsWithoutClients(t *testing.T) {
	r := newRig(t)
	r.watch(1)
	r.f.open = []forge.PR{pr(1, "a", forge.ChecksFailure, 1)}
	r.tick(0) // no client, no subscription: the persisted watch alone drives the poll
	if l, _, _ := r.f.counts(); l != 1 {
		t.Fatalf("list calls = %d, want 1", l)
	}
	if got := r.sink.names(); len(got) != 1 || got[0] != EvCheckFailed {
		t.Fatalf("events = %v", got)
	}
}

func TestWatchPoller_CallsPerTick(t *testing.T) {
	r := newRig(t)
	for n := 1; n <= 3; n++ {
		r.watch(n)
	}
	r.f.open = []forge.PR{pr(1, "a", forge.ChecksPending, 0), pr(2, "b", forge.ChecksPending, 0), pr(3, "c", forge.ChecksPending, 0)}
	r.tick(0)
	// First observation: one list call, and one details call per primed PR.
	if l, _, d := r.f.counts(); l != 1 || d != 3 {
		t.Fatalf("first tick: lists=%d details=%d, want 1 and 3", l, d)
	}
	// Nothing changed: one list call, no details.
	r.tick(6 * time.Minute)
	if l, _, d := r.f.counts(); l != 2 || d != 3 {
		t.Fatalf("unchanged tick: lists=%d details=%d, want 2 and 3", l, d)
	}
	// One PR changes: one more list call and exactly one details call.
	r.f.open[1] = pr(2, "b", forge.ChecksSuccess, 0)
	r.tick(6 * time.Minute)
	if l, _, d := r.f.counts(); l != 3 || d != 4 {
		t.Fatalf("one changed: lists=%d details=%d, want 3 and 4", l, d)
	}
}

func TestWatchPoller_BudgetFloorBackoff(t *testing.T) {
	r := newRig(t)
	w := r.watch(1)
	r.f.open = []forge.PR{pr(1, "a", forge.ChecksPending, 0)}
	// The ledger is its own: the prwatch lane, plus the host's.
	r.tick(0)
	if c, _, _ := r.db.GetForgeBudget("prwatch:github.com", r.now); c != 3 { // list + the two gh calls of the details payload
		t.Fatalf("prwatch ledger = %d, want 3", c)
	}
	if c, _, _ := r.db.GetForgeBudget("automations:github.com", r.now); c != 0 {
		t.Fatalf("automations ledger touched: %d", c)
	}
	// 15 s repo floor: a second watch group polled 5 s later is deferred.
	r.watch(2)
	r.f.open = append(r.f.open, pr(2, "b", forge.ChecksPending, 0))
	r.tick(5 * time.Second)
	if l, _, _ := r.f.counts(); l != 1 {
		t.Fatalf("a list call inside the 15 s floor: %d", l)
	}
	r.tick(20 * time.Second)
	if l, _, _ := r.f.counts(); l != 2 {
		t.Fatalf("after the floor: lists = %d, want 2", l)
	}
	// 429: backs off at least ten minutes, no hammering.
	r.f.listErr = forge.NewError(forge.CodeRateLimited, "slow down")
	r.tick(6 * time.Minute)
	l1, _, _ := r.f.counts()
	r.tick(9 * time.Minute)
	if l, _, _ := r.f.counts(); l != l1 {
		t.Fatalf("polled again inside the 10 min backoff: %d -> %d", l1, l)
	}
	got, _ := r.db.GetPRWatch(w.ID)
	if got.LastErrorCode != forge.CodeRateLimited || got.NextAllowedAt == nil || got.NextAllowedAt.Sub(got.UpdatedAt) < 9*time.Minute {
		t.Fatalf("watch state after 429: %+v", got)
	}
	// forge_unauthenticated suspends until forge.status says signed in.
	r.f.listErr = forge.NewError(forge.CodeUnauthenticated, "sign in")
	r.tick(11 * time.Minute)
	l2, _, _ := r.f.counts()
	r.f.listErr = nil
	for i := 0; i < 3; i++ {
		r.tick(6 * time.Minute)
	}
	if l, _, _ := r.f.counts(); l != l2 {
		t.Fatalf("listed while suspended: %d -> %d", l2, l)
	}
	r.f.status = forge.AuthStatus{Hosts: []forge.AuthHost{{Host: "github.com", Authenticated: true}}}
	r.tick(6 * time.Minute)
	r.tick(6 * time.Minute)
	if l, _, _ := r.f.counts(); l <= l2 {
		t.Fatalf("never resumed after sign-in: lists %d", l)
	}
}

func TestWatchPoller_BudgetCap(t *testing.T) {
	r := newRig(t)
	r.watch(1)
	r.f.open = []forge.PR{pr(1, "a", forge.ChecksPending, 0)}
	if _, err := r.db.AddForgeCalls("prwatch:github.com", WatchHourlyCalls, r.now); err != nil {
		t.Fatal(err)
	}
	r.tick(0)
	if l, _, _ := r.f.counts(); l != 0 {
		t.Fatalf("called past the 30-call lane: %d", l)
	}
}

func TestWatchPoller_RestartSafe(t *testing.T) {
	r := newRig(t)
	for n := 1; n <= 3; n++ {
		r.watch(n)
	}
	r.f.open = []forge.PR{pr(1, "a", forge.ChecksPending, 0), pr(2, "b", forge.ChecksPending, 0), pr(3, "c", forge.ChecksPending, 0)}
	r.tick(0)
	l0, _, d0 := r.f.counts()
	// A restart: a fresh poller over the same database, a minute later.
	r.p = &Poller{DB: r.db, Provider: func() forge.Provider { return r.f }, Now: func() time.Time { return r.now }, Sink: r.sink}
	r.tick(time.Minute)
	if l, _, d := r.f.counts(); l != l0 || d != d0 {
		t.Fatalf("burst after restart: lists %d->%d details %d->%d", l0, l, d0, d)
	}
	r.tick(5 * time.Minute)
	if l, _, _ := r.f.counts(); l != l0+1 {
		t.Fatalf("lists after the interval = %d, want %d", l, l0+1)
	}
}

func TestWatchPoller_ArchivedTaskEndsWatch(t *testing.T) {
	r := newRig(t)
	w := r.watch(1)
	r.f.open = []forge.PR{pr(1, "a", forge.ChecksPending, 0)}
	if _, err := r.db.ArchiveTask(w.TaskID); err != nil {
		t.Fatal(err)
	}
	r.tick(0)
	if got, _ := r.db.GetPRWatch(w.ID); got.Status != store.PRWatchEnded {
		t.Fatalf("status = %q, want ended", got.Status)
	}
	if l, _, _ := r.f.counts(); l != 0 {
		t.Fatalf("polled an archived task: %d", l)
	}
}
