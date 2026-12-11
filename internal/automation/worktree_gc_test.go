package automation

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/store"
)

type fakeGC struct {
	facts      map[int64]GCFacts
	factsErr   map[int64]error
	lookup     map[int64]string
	archiveErr map[int64]error
	deleted    map[int64]bool
	st         *store.Store // archives for real, so a parent sees its child gone

	archived []int64
	removed  []int64
	cleanups []int64
	// checkpointFails[id] is how many checkpoint attempts fail before one succeeds.
	checkpointFails map[int64]int
	afterFacts      func(id int64)
	factsCalls      int
	lookups         int
}

func newFakeGC() *fakeGC {
	return &fakeGC{facts: map[int64]GCFacts{}, factsErr: map[int64]error{}, lookup: map[int64]string{}, archiveErr: map[int64]error{}, deleted: map[int64]bool{}, checkpointFails: map[int64]int{}}
}

func (f *fakeGC) Facts(id int64) (GCFacts, error) {
	f.factsCalls++
	defer func() {
		if f.afterFacts != nil {
			f.afterFacts(id)
		}
	}()
	if err := f.factsErr[id]; err != nil {
		return GCFacts{}, err
	}
	return f.facts[id], nil
}

func (f *fakeGC) LookupPR(id int64) string {
	f.lookups++
	return f.lookup[id]
}

func (f *fakeGC) Archive(id int64) (bool, error) {
	if err := f.archiveErr[id]; err != nil {
		return false, err
	}
	if f.st != nil {
		if _, err := f.st.ArchiveTaskUnlessKept(id); err != nil {
			return false, err
		}
	}
	f.archived = append(f.archived, id)
	if f.checkpointFails[id] > 0 { // the archive committed, the checkpoint failed
		f.checkpointFails[id]--
		return false, fmt.Errorf("task %d: %w: checkpoint failed", id, store.ErrCleanupPending)
	}
	f.removed = append(f.removed, id) // worktree and branch go only after the archive committed
	if f.st != nil {
		_ = f.st.ClearGCCleanup(id)
	}
	return f.deleted[id], nil
}

// Cleanup is the retry: the same checkpoint step, failing while the test says so.
func (f *fakeGC) Cleanup(id int64) error {
	f.cleanups = append(f.cleanups, id)
	if f.checkpointFails[id] > 0 {
		f.checkpointFails[id]--
		return errors.New("checkpoint failed again")
	}
	f.removed = append(f.removed, id)
	return f.st.ClearGCCleanup(id)
}

type gcEnv struct {
	t    *testing.T
	st   *store.Store
	eng  *Engine
	gc   *fakeGC
	cfg  Config
	ws   store.Workspace
	live map[int64]bool
}

func newGCEnv(t *testing.T) *gcEnv {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "smind.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	ws, err := st.CreateWorkspace(store.Workspace{Path: "/tmp/ws", Title: "ws"})
	if err != nil {
		t.Fatal(err)
	}
	fake := newFakeGC()
	fake.st = st
	e := &gcEnv{t: t, st: st, gc: fake, ws: ws, live: map[int64]bool{},
		cfg: Config{Enabled: true, WorktreeGC: true, Limits: Limits{MaxBudgetUSD: 10}}}
	// The clock is well past every task's updated_at, so the idle grace is met.
	later := time.Now().Add(3 * gcMinIdle)
	e.eng = New(Deps{Store: st, Starter: newFakeStarter(), Memory: Memory{Home: t.TempDir()}, Sink: &fakeSink{},
		Config: func() Config { return e.cfg }, Now: func() time.Time { return later }, GC: e.gc,
		TreeLive: func(id int64) (bool, error) { return e.live[id], nil }})
	return e
}

func (e *gcEnv) task(title string, parent *int64) store.Task {
	e.t.Helper()
	tk, err := e.st.CreateTask(store.Task{WorkspaceID: e.ws.ID, ParentTaskID: parent, Title: title, Status: "created"})
	if err != nil {
		e.t.Fatal(err)
	}
	return tk
}

// merged makes a task look landed: merged PR, a worktree to reclaim.
func (e *gcEnv) merged(id int64) {
	e.gc.facts[id] = GCFacts{HasWorktree: true, PRState: "merged", Merged: "merged"}
}

func (e *gcEnv) audits() []store.WorktreeGCAudit {
	e.t.Helper()
	rows, err := e.st.ListWorktreeGCAudit(100)
	if err != nil {
		e.t.Fatal(err)
	}
	return rows
}

func (e *gcEnv) auditFor(id int64) (store.WorktreeGCAudit, bool) {
	for _, r := range e.audits() {
		if r.TaskID == id {
			return r, true
		}
	}
	return store.WorktreeGCAudit{}, false
}

func intp(n int) *int { return &n }

// AC1: a merged task with an idle tree is archived, leaf-first, and audited.
func TestWorktreeGC_MergedIdle_Archives(t *testing.T) {
	e := newGCEnv(t)
	root := e.task("lead", nil)
	child := e.task("peer", &root.ID)
	e.merged(root.ID)
	e.merged(child.ID)
	e.gc.deleted[child.ID] = true

	e.eng.SweepWorktreeGC()

	if len(e.gc.archived) != 2 || e.gc.archived[0] != child.ID || e.gc.archived[1] != root.ID {
		t.Fatalf("archived = %v, want leaf first [%d %d]", e.gc.archived, child.ID, root.ID)
	}
	r, ok := e.auditFor(child.ID)
	if !ok || r.Decision != store.GCArchived || r.DryRun || !strings.Contains(r.Reason, "branch deleted") {
		t.Fatalf("child audit = %+v, ok = %v", r, ok)
	}
	if r, ok := e.auditFor(root.ID); !ok || r.Decision != store.GCArchived {
		t.Fatalf("root audit = %+v, ok = %v", r, ok)
	}

	// A branch with nothing beyond the integration branch needs no PR.
	e2 := newGCEnv(t)
	tk := e2.task("empty", nil)
	e2.gc.facts[tk.ID] = GCFacts{HasWorktree: true, AheadOfBase: intp(0)}
	e2.eng.SweepWorktreeGC()
	if len(e2.gc.archived) != 1 {
		t.Fatalf("a branch with no commits beyond base was not archived: %v", e2.gc.archived)
	}
}

// AC2: a live run, pending permission, unpushed commits or an open PR skips
// the task with a reason, and nothing is archived.
func TestWorktreeGC_LiveOrUnpushedOrOpenPR_Skips(t *testing.T) {
	e := newGCEnv(t)
	liveT := e.task("live", nil)
	e.merged(liveT.ID)
	e.live[liveT.ID] = true // running run, queued prompt or pending permission/question

	openPR := e.task("open pr", nil)
	e.gc.facts[openPR.ID] = GCFacts{HasWorktree: true, PRState: "open", AheadOfBase: intp(2)}

	unpushed := e.task("unpushed", nil)
	e.merged(unpushed.ID)
	e.gc.archiveErr[unpushed.ID] = errors.New("archive guard: task has 2 commit(s) not on its pushed branch")

	noPR := e.task("no pr", nil)
	e.gc.facts[noPR.ID] = GCFacts{HasWorktree: true, Merged: "unmerged", AheadOfBase: intp(3)}

	parent := e.task("parent", nil)
	e.merged(parent.ID)
	kid := e.task("active kid", &parent.ID)
	e.live[kid.ID] = true
	e.merged(kid.ID)

	target := e.task("target", nil)
	e.merged(target.ID)
	if _, err := e.st.InsertAutomation(store.Automation{Name: "t", WorkspaceID: e.ws.ID, SignalKind: KindPR, TargetTaskID: &target.ID}); err != nil {
		t.Fatal(err)
	}

	e.eng.SweepWorktreeGC()

	if len(e.gc.archived) != 0 {
		t.Fatalf("archived = %v, want nothing", e.gc.archived)
	}
	cases := map[int64]string{
		liveT.ID:    "running or waiting run",
		openPR.ID:   "pull request is open",
		unpushed.ID: "not on its pushed branch",
		noPR.ID:     "3 commit(s) beyond",
		parent.ID:   "active child",
		kid.ID:      "running or waiting run",
		target.ID:   "target task of an automation",
	}
	for id, want := range cases {
		r, ok := e.auditFor(id)
		if !ok || r.Decision != store.GCSkipped || !strings.Contains(r.Reason, want) {
			t.Errorf("task %d audit = %+v (ok %v), want a skip containing %q", id, r, ok, want)
		}
	}
	if len(e.audits()) < len(cases) {
		t.Errorf("not every skip was audited: %d rows", len(e.audits()))
	}
}

// AC3: a keep-marked task is never archived, even merged and idle; clearing
// the marker (a Human act) makes it collectable again.
func TestWorktreeGC_KeepTask_Never(t *testing.T) {
	e := newGCEnv(t)
	sup := e.task("standing supervisor", nil)
	e.merged(sup.ID)
	if err := e.st.SetTaskKeep(sup.ID, true); err != nil {
		t.Fatal(err)
	}

	e.eng.SweepWorktreeGC()
	if len(e.gc.archived) != 0 || e.gc.factsCalls != 0 {
		t.Fatalf("a kept task was examined or archived: archived %v, facts calls %d", e.gc.archived, e.gc.factsCalls)
	}
	r, ok := e.auditFor(sup.ID)
	if !ok || r.Decision != store.GCSkipped || !strings.Contains(r.Reason, "keep") {
		t.Fatalf("kept audit = %+v, ok = %v", r, ok)
	}

	// Even in dry-run it is not reported as collectable.
	e.cfg.WorktreeGCDryRun = true
	e.eng.SweepWorktreeGC()
	for _, r := range e.audits() {
		if r.Decision == store.GCWouldArchive {
			t.Fatalf("dry run reported a kept task: %+v", r)
		}
	}

	e.cfg.WorktreeGCDryRun = false
	if err := e.st.SetTaskKeep(sup.ID, false); err != nil {
		t.Fatal(err)
	}
	e.eng.SweepWorktreeGC()
	if len(e.gc.archived) != 1 {
		t.Fatalf("an unkept merged idle task was not archived: %v", e.gc.archived)
	}
}

// AC4: off until a human enables it; the kill switch and the pause stop it.
func TestWorktreeGC_OffUntilEnabled_KillSwitch(t *testing.T) {
	for name, mut := range map[string]func(*Config){
		"worktreeGc off (default)": func(c *Config) { c.WorktreeGC = false },
		"kill switch off":          func(c *Config) { c.Enabled = false },
		"engine paused":            func(c *Config) { c.Paused = true },
	} {
		t.Run(name, func(t *testing.T) {
			e := newGCEnv(t)
			tk := e.task("done", nil)
			e.merged(tk.ID)
			mut(&e.cfg)
			e.eng.SweepWorktreeGC()
			e.eng.Tick(context.Background())
			if len(e.gc.archived) != 0 || e.gc.factsCalls != 0 || len(e.audits()) != 0 {
				t.Fatalf("GC ran: archived %v, facts calls %d, audits %d", e.gc.archived, e.gc.factsCalls, len(e.audits()))
			}
		})
	}
	if (Config{}).WorktreeGC {
		t.Fatal("the zero Config must have the GC off")
	}
}

// The tick runs the GC, paced: a second tick inside the interval does not.
func TestWorktreeGC_TickPaced(t *testing.T) {
	e := newGCEnv(t)
	a := e.task("a", nil)
	e.merged(a.ID)
	e.eng.Tick(context.Background())
	if len(e.gc.archived) != 1 {
		t.Fatalf("the tick did not collect: %v", e.gc.archived)
	}
	b := e.task("b", nil)
	e.merged(b.ID)
	e.eng.Tick(context.Background())
	if len(e.gc.archived) != 1 {
		t.Fatalf("a tick inside the interval collected again: %v", e.gc.archived)
	}
}

// Dry run reports would_archive and changes nothing; the same answer is not
// audited twice.
func TestWorktreeGC_DryRun_ReportsOnly(t *testing.T) {
	e := newGCEnv(t)
	tk := e.task("done", nil)
	e.merged(tk.ID)
	e.cfg.WorktreeGCDryRun = true
	e.eng.SweepWorktreeGC()
	e.eng.SweepWorktreeGC()
	if len(e.gc.archived) != 0 {
		t.Fatalf("dry run archived %v", e.gc.archived)
	}
	rows := e.audits()
	if len(rows) != 1 || rows[0].Decision != store.GCWouldArchive || !rows[0].DryRun {
		t.Fatalf("audits = %+v, want one would_archive dry-run row", rows)
	}
}

// The forge is asked at most gcMaxLookups times per sweep, never for an open
// PR, and a merged answer lets the task be collected.
func TestWorktreeGC_LookupBounded(t *testing.T) {
	e := newGCEnv(t)
	var ids []int64
	for i := 0; i < gcMaxLookups+2; i++ {
		tk := e.task("squash", nil)
		e.gc.facts[tk.ID] = GCFacts{HasWorktree: true, Merged: "unmerged", AheadOfBase: intp(1)}
		e.gc.lookup[tk.ID] = "merged"
		ids = append(ids, tk.ID)
	}
	open := e.task("open", nil)
	e.gc.facts[open.ID] = GCFacts{HasWorktree: true, PRState: "open", AheadOfBase: intp(1)}
	e.eng.SweepWorktreeGC()
	if e.gc.lookups != gcMaxLookups {
		t.Fatalf("lookups = %d, want %d", e.gc.lookups, gcMaxLookups)
	}
	if len(e.gc.archived) != gcMaxLookups {
		t.Fatalf("archived %d, want %d (the rest wait for the next sweep)", len(e.gc.archived), gcMaxLookups)
	}
	_ = ids
}

// A task with no worktree (in place, none) and a recently touched task are skipped.
func TestWorktreeGC_NoWorktreeAndRecent_Skip(t *testing.T) {
	e := newGCEnv(t)
	inplace := e.task("in place", nil)
	e.gc.facts[inplace.ID] = GCFacts{PRState: "merged"}
	e.eng.SweepWorktreeGC()
	if r, ok := e.auditFor(inplace.ID); !ok || !strings.Contains(r.Reason, "no worktree") || len(e.gc.archived) != 0 {
		t.Fatalf("audit = %+v, archived %v", r, e.gc.archived)
	}

	e2 := newGCEnv(t)
	fresh := e2.task("fresh", nil)
	e2.merged(fresh.ID)
	now := time.Now()
	e2.eng.d.Now = func() time.Time { return now }
	e2.eng.SweepWorktreeGC()
	if r, ok := e2.auditFor(fresh.ID); !ok || !strings.Contains(r.Reason, "minimum idle") || len(e2.gc.archived) != 0 {
		t.Fatalf("audit = %+v, archived %v", r, e2.gc.archived)
	}
}

// The archive committed but the checkpoint failed: the next sweep retries the
// cleanup (not the archive), audits each attempt, and never touches a kept task.
func TestWorktreeGC_CheckpointFailure_RetriedNextSweep(t *testing.T) {
	e := newGCEnv(t)
	tk := e.task("checkpoint fails once", nil)
	e.merged(tk.ID)
	kept := e.task("standing", nil)
	e.merged(kept.ID)
	if err := e.st.SetTaskKeep(kept.ID, true); err != nil {
		t.Fatal(err)
	}
	e.gc.checkpointFails[tk.ID] = 1

	e.eng.SweepWorktreeGC() // archive commits, checkpoint fails
	got, err := e.st.GetTask(tk.ID)
	if err != nil || got.ArchivedAt == nil {
		t.Fatalf("task not archived: %+v err=%v", got, err)
	}
	if len(e.gc.removed) != 0 {
		t.Fatalf("worktree removed despite the failed checkpoint: %v", e.gc.removed)
	}
	if pend, _ := e.st.ListGCCleanupPending(); len(pend) != 1 || pend[0] != tk.ID {
		t.Fatalf("pending cleanups = %v, want [%d]", pend, tk.ID)
	}
	r, ok := e.auditFor(tk.ID)
	if !ok || r.Decision != store.GCArchived || !strings.Contains(r.Reason, "cleanup pending") {
		t.Fatalf("first audit = %+v, ok = %v", r, ok)
	}

	e.eng.SweepWorktreeGC() // the retry succeeds
	if len(e.gc.removed) != 1 || e.gc.removed[0] != tk.ID {
		t.Fatalf("worktree not removed on the second sweep: %v", e.gc.removed)
	}
	if len(e.gc.archived) != 1 {
		t.Fatalf("the archive decision was repeated: %v", e.gc.archived)
	}
	if pend, _ := e.st.ListGCCleanupPending(); len(pend) != 0 {
		t.Fatalf("cleanup still pending after success: %v", pend)
	}
	var rows []store.WorktreeGCAudit
	for _, a := range e.audits() {
		if a.TaskID == tk.ID {
			rows = append(rows, a)
		}
	}
	if len(rows) != 2 || rows[0].Decision != store.GCCleanupDone || rows[1].Decision != store.GCArchived {
		t.Fatalf("want one audit row per attempt (archive, retry), got %+v", rows)
	}

	e.eng.SweepWorktreeGC()                              // nothing left to do
	if len(e.gc.cleanups) != 1 || len(e.audits()) != 3 { // 2 for tk + the keep skip
		t.Fatalf("a finished cleanup was retried or re-audited: cleanups=%v audits=%+v", e.gc.cleanups, e.audits())
	}
	for _, id := range append(append([]int64{}, e.gc.archived...), e.gc.removed...) {
		if id == kept.ID {
			t.Fatalf("kept task touched")
		}
	}
}

// A retry that fails again is audited as a failure, stays pending, and succeeds later.
func TestWorktreeGC_CheckpointFailure_RetryFailsThenSucceeds(t *testing.T) {
	e := newGCEnv(t)
	tk := e.task("flaky", nil)
	e.merged(tk.ID)
	e.gc.checkpointFails[tk.ID] = 2

	e.eng.SweepWorktreeGC()
	e.eng.SweepWorktreeGC()
	if pend, _ := e.st.ListGCCleanupPending(); len(pend) != 1 {
		t.Fatalf("pending = %v, want the task still pending", pend)
	}
	e.eng.SweepWorktreeGC()
	if pend, _ := e.st.ListGCCleanupPending(); len(pend) != 0 || len(e.gc.removed) != 1 {
		t.Fatalf("pending = %v removed = %v", pend, e.gc.removed)
	}
	var decisions []string
	for _, a := range e.audits() {
		decisions = append(decisions, a.Decision)
	}
	if strings.Join(decisions, ",") != store.GCCleanupDone+","+store.GCCleanupFailed+","+store.GCArchived {
		t.Fatalf("audit decisions (newest first) = %v", decisions)
	}
}

// A keep set after the GC read the task's facts but before it archives wins:
// the conditional archive refuses, nothing is removed, the audit says kept.
func TestWorktreeGC_KeepSetDuringFacts_NotArchived(t *testing.T) {
	e := newGCEnv(t)
	tk := e.task("racy", nil)
	e.merged(tk.ID)
	e.gc.afterFacts = func(id int64) {
		if err := e.st.SetTaskKeep(id, true); err != nil {
			t.Fatal(err)
		}
	}

	e.eng.SweepWorktreeGC()

	got, err := e.st.GetTask(tk.ID)
	if err != nil || got.ArchivedAt != nil {
		t.Fatalf("kept task was archived: %+v err=%v", got, err)
	}
	if len(e.gc.removed) != 0 || len(e.gc.archived) != 0 {
		t.Fatalf("worktree/branch touched for a kept task: removed=%v archived=%v", e.gc.removed, e.gc.archived)
	}
	r, ok := e.auditFor(tk.ID)
	if !ok || r.Decision != store.GCSkipped || !strings.Contains(r.Reason, "keep") {
		t.Fatalf("audit = %+v, ok = %v", r, ok)
	}
}
