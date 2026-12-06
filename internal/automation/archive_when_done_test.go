package automation

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/store"
)

type fakeArchiver struct {
	archived    []int64
	unmerged    map[int64]bool
	unmergedErr error
	archiveErr  error
}

func (f *fakeArchiver) ArchiveTask(taskID int64) error {
	if f.archiveErr != nil {
		return f.archiveErr
	}
	f.archived = append(f.archived, taskID)
	return nil
}

func (f *fakeArchiver) HasUnmergedWork(taskID int64) (bool, error) {
	if f.unmergedErr != nil {
		return false, f.unmergedErr
	}
	return f.unmerged[taskID], nil
}

type realStarter struct {
	st   *store.Store
	wsID int64
	next int64
	fs   *fakeStarter
}

func (s *realStarter) Start(ctx context.Context, req StartRequest) (StartResult, error) {
	s.next++
	t, err := s.st.CreateTask(store.Task{WorkspaceID: s.wsID, Title: req.Title, Status: "running"})
	if err != nil {
		return StartResult{}, err
	}
	s.fs.mu.Lock()
	s.fs.started = append(s.fs.started, req)
	s.fs.status[t.ID] = RunStatus{State: "running"}
	s.fs.mu.Unlock()
	return StartResult{TaskID: t.ID, RunID: fmt.Sprintf("run-%d", t.ID)}, nil
}

func (s *realStarter) Status(taskID int64, runID string) (RunStatus, error) {
	return s.fs.Status(taskID, runID)
}
func (s *realStarter) Stop(taskID int64, reason string) error { return s.fs.Stop(taskID, reason) }

func newArchiveEnv(t *testing.T) (*env, *fakeArchiver, *realStarter) {
	t.Helper()
	home := t.TempDir()
	st, err := store.Open(filepath.Join(home, "smind.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	ws, err := st.CreateWorkspace(store.Workspace{Path: "/tmp/ws", Title: "ws"})
	if err != nil {
		t.Fatal(err)
	}
	prof, err := st.CreateAgentProfile(store.AgentProfile{Name: "lead", Provider: "claude-native", PermissionMode: "default"})
	if err != nil {
		t.Fatal(err)
	}
	e := &env{t: t, st: st, home: home, now: time.Date(2026, 10, 27, 12, 0, 0, 0, time.UTC),
		cfg: Config{Enabled: true, Limits: Limits{MaxBudgetUSD: 10}},
		fs:  newFakeStarter(), sink: &fakeSink{}, src: &fakeSource{cursor: "100"}, ws: ws, prof: prof}
	arch := &fakeArchiver{unmerged: map[int64]bool{}}
	rs := &realStarter{st: st, wsID: ws.ID, fs: e.fs}
	e.eng = New(Deps{Store: st, Starter: rs, Memory: Memory{Home: home}, Sources: []Source{e.src},
		Config: func() Config { return e.cfg }, Sink: e.sink, Now: func() time.Time { return e.now },
		Archiver: arch, TreeLive: func(taskID int64) (bool, error) {
			busy, err := st.SubtreeBusy(taskID)
			if err != nil || busy {
				return busy, err
			}
			// also check fake starter in-memory running state
			stack := []int64{taskID}
			seen := map[int64]bool{}
			for len(stack) > 0 {
				id := stack[len(stack)-1]
				stack = stack[:len(stack)-1]
				if id == 0 || seen[id] {
					continue
				}
				seen[id] = true
				e.fs.mu.Lock()
				stt, ok := e.fs.status[id]
				e.fs.mu.Unlock()
				if ok && stt.State == "running" {
					return true, nil
				}
				kids, err := st.ListTasksByParent(id)
				if err != nil {
					return true, err
				}
				for _, k := range kids {
					if k.ArchivedAt == nil {
						stack = append(stack, k.ID)
					}
				}
			}
			return false, nil
		}})
	return e, arch, rs
}

func fireCron(e *env, id int64) {
	e.tick() // schedule
	cur, err := e.st.GetAutomation(id)
	if err != nil || cur.NextRunAt == nil {
		e.t.Fatalf("next run: %v %v", cur.NextRunAt, err)
	}
	e.now = cur.NextRunAt.Add(30 * time.Second)
	e.tick() // fire
}

func hasDecision(rows []store.AutomationAudit, decision string) bool {
	for _, r := range rows {
		if r.Decision == decision {
			return true
		}
	}
	return false
}

func TestAutomation_ArchiveWhenDone_ArchivesFinishedTree(t *testing.T) {
	e, arch, _ := newArchiveEnv(t)
	a := e.create(e.def(KindCron), true)
	fireCron(e, a.ID)
	if e.fs.count() != 1 {
		t.Fatalf("starts=%d", e.fs.count())
	}
	taskID := e.fs.started[0].AuditID // wrong, get actual task
	_ = taskID
	// find the task started by the fire
	rows := e.audit(a.ID)
	var firedTask int64
	for _, r := range rows {
		if r.Decision == store.AuditFire && r.TaskID != nil {
			firedTask = *r.TaskID
		}
	}
	if firedTask == 0 {
		t.Fatalf("no fired task: %+v", rows)
	}
	e.fs.set(firedTask, RunStatus{State: "done"})
	e.advance(time.Minute)
	e.tick()
	if len(arch.archived) != 1 || arch.archived[0] != firedTask {
		t.Fatalf("archived=%v want [%d]", arch.archived, firedTask)
	}
	rows = e.audit(a.ID)
	if !hasDecision(rows, store.AuditArchived) {
		t.Fatalf("decisions=%s", decisions(rows))
	}
}

func TestAutomation_ArchiveWhenDone_KeepsTreeWithLiveChild(t *testing.T) {
	e, arch, _ := newArchiveEnv(t)
	a := e.create(e.def(KindCron), true)
	fireCron(e, a.ID)
	rows := e.audit(a.ID)
	var firedTask int64
	for _, r := range rows {
		if r.Decision == store.AuditFire && r.TaskID != nil {
			firedTask = *r.TaskID
		}
	}
	if firedTask == 0 {
		t.Fatal("no fired task")
	}
	// Add a live child task.
	child, err := e.st.CreateTask(store.Task{WorkspaceID: e.ws.ID, ParentTaskID: &firedTask, Title: "child", Status: "running"})
	if err != nil {
		t.Fatal(err)
	}
	_, err = e.st.CreateRun(store.Run{ID: "child-run", TaskID: child.ID, Provider: "claude-native", Prompt: "p", Status: "running", StartedAt: e.now})
	if err != nil {
		t.Fatal(err)
	}
	e.fs.set(firedTask, RunStatus{State: "done"})
	e.tick()
	if len(arch.archived) != 0 {
		t.Fatalf("archived=%v", arch.archived)
	}
}

func TestAutomation_ArchiveWhenDone_KeepsPendingPermission(t *testing.T) {
	e, arch, _ := newArchiveEnv(t)
	// TreeLive reports pending permission.
	e.eng = New(Deps{Store: e.st, Starter: &realStarter{st: e.st, wsID: e.ws.ID, fs: e.fs}, Memory: Memory{Home: e.home}, Sources: []Source{e.src},
		Config: func() Config { return e.cfg }, Sink: e.sink, Now: func() time.Time { return e.now },
		Archiver: arch, TreeLive: func(int64) (bool, error) { return true, nil }})
	a := e.create(e.def(KindCron), true)
	fireCron(e, a.ID)
	var firedTask int64
	for _, r := range e.audit(a.ID) {
		if r.Decision == store.AuditFire && r.TaskID != nil {
			firedTask = *r.TaskID
		}
	}
	e.fs.set(firedTask, RunStatus{State: "done"})
	e.tick()
	if len(arch.archived) != 0 {
		t.Fatalf("archived=%v", arch.archived)
	}
}

func TestAutomation_ArchiveWhenDone_KeepsUnmergedWork_AuditRow(t *testing.T) {
	e, arch, _ := newArchiveEnv(t)
	a := e.create(e.def(KindCron), true)
	fireCron(e, a.ID)
	var firedTask int64
	for _, r := range e.audit(a.ID) {
		if r.Decision == store.AuditFire && r.TaskID != nil {
			firedTask = *r.TaskID
		}
	}
	arch.unmerged[firedTask] = true
	e.fs.set(firedTask, RunStatus{State: "done"})
	e.tick()
	if len(arch.archived) != 0 {
		t.Fatalf("archived=%v", arch.archived)
	}
	rows := e.audit(a.ID)
	found := false
	for _, r := range rows {
		if r.Decision == store.AuditKept && r.Reason == "kept: unmerged work" {
			found = true
		}
	}
	if !found {
		t.Fatalf("decisions=%s reasons=%v", decisions(rows), auditReasons(rows))
	}
}

func auditReasons(rows []store.AutomationAudit) []string {
	out := make([]string, 0, len(rows))
	for _, r := range rows {
		out = append(out, fmt.Sprintf("%s:%s", r.Decision, r.Reason))
	}
	return out
}

func TestAutomation_ArchiveWhenDone_SweepAtStart(t *testing.T) {
	e, arch, _ := newArchiveEnv(t)
	a := e.create(e.def(KindCron), true)
	fireCron(e, a.ID)
	var firedTask int64
	for _, r := range e.audit(a.ID) {
		if r.Decision == store.AuditFire && r.TaskID != nil {
			firedTask = *r.TaskID
		}
	}
	e.fs.set(firedTask, RunStatus{State: "done"})
	// Simulate restart: new engine, same store.
	eng2 := New(Deps{Store: e.st, Starter: &realStarter{st: e.st, wsID: e.ws.ID, fs: e.fs}, Memory: Memory{Home: e.home},
		Config: func() Config { return e.cfg }, Now: func() time.Time { return e.now },
		Archiver: arch, TreeLive: func(taskID int64) (bool, error) { return e.st.SubtreeBusy(taskID) }})
	eng2.SweepArchiveWhenDone()
	if len(arch.archived) != 1 || arch.archived[0] != firedTask {
		t.Fatalf("archived=%v want [%d]", arch.archived, firedTask)
	}
}

func TestAutomation_ArchiveWhenDone_DefaultTrueForNew_FalseForExisting(t *testing.T) {
	e, _, _ := newArchiveEnv(t)
	// New automation: default true.
	a := e.create(e.def(KindCron), false)
	def, err := DefOf(a)
	if err != nil {
		t.Fatal(err)
	}
	if !def.Rails.ArchiveWhenDoneEnabled() {
		t.Fatal("new automation should default archiveWhenDone=true")
	}
	// Existing automation without the field stays false.
	raw, err := e.st.GetAutomation(a.ID)
	if err != nil {
		t.Fatal(err)
	}
	raw.Rails = `{"maxRunsPerHour":2,"pauseAfterFailures":3,"memoryEnabled":false,"memoryMaxBytes":16384}`
	if err := e.st.UpdateAutomationDefinition(raw); err != nil {
		t.Fatal(err)
	}
	got, err := e.st.GetAutomation(a.ID)
	if err != nil {
		t.Fatal(err)
	}
	def2, err := DefOf(got)
	if err != nil {
		t.Fatal(err)
	}
	if def2.Rails.ArchiveWhenDoneEnabled() {
		t.Fatal("existing automation without field should be false")
	}
}
