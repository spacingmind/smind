package runs

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/mcpservers"
	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/taskrunner"
	"github.com/spacingmind/smind/internal/taskrunner/fakeclaude"
	"github.com/spacingmind/smind/internal/testutil"
	"github.com/spacingmind/smind/internal/workspace"
)

// fakeACPAgentPath is the compiled internal/taskrunner/fakeagent binary,
// reused here (see internal/wsapi's own test setup for the same pattern)
// so these tests can drive a real Runner.RunPrompt call end to end without
// depending on npx/network access.
var fakeACPAgentPath string

// fakeCodexAgentPath is the compiled internal/codex/fakeagent binary.
var fakeCodexAgentPath string

func TestMain(m *testing.M) {
	// Re-executed as the fake claude CLI by isolated-run tests (see
	// newIsolatedEnv); must win before any suite setup.
	if os.Getenv(fakeClaudeEnv) == "1" {
		fakeclaude.Run()
		return
	}
	g := testutil.GuardHome()
	dir, err := os.MkdirTemp("", "smind-runs-test-")
	if err != nil {
		panic(err)
	}

	fakeCodexAgentPath = filepath.Join(dir, exeName("codex-fakeagent"))
	if out, err := exec.Command("go", "build", "-o", fakeCodexAgentPath, "../codex/fakeagent").CombinedOutput(); err != nil {
		fmt.Fprintln(os.Stderr, err.Error()+": "+string(out))
		_ = os.RemoveAll(dir)
		os.Exit(g.Close(1))
	}

	fakeACPAgentPath = filepath.Join(dir, exeName("fakeagent"))
	build := exec.Command("go", "build", "-o", fakeACPAgentPath, "../taskrunner/fakeagent")
	build.Dir, err = os.Getwd()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		_ = os.RemoveAll(dir)
		os.Exit(g.Close(1))
	}
	if out, err := build.CombinedOutput(); err != nil {
		fmt.Fprintln(os.Stderr, err.Error()+": "+string(out))
		_ = os.RemoveAll(dir)
		os.Exit(g.Close(1))
	}

	os.Setenv(fakeClaudeEnv, "1") // inherited by the re-executed fake CLI
	code := m.Run()
	_ = os.RemoveAll(dir)
	os.Exit(g.Close(code))
}

func newTestStore(t *testing.T) *store.Store {
	t.Helper()
	s, err := store.Open(filepath.Join(t.TempDir(), "smind.db"))
	if err != nil {
		t.Fatalf("store.Open() error = %v", err)
	}
	t.Cleanup(func() {
		if err := s.Close(); err != nil {
			t.Errorf("store.Close() error = %v", err)
		}
	})
	return s
}

// newTestWorkspaceManager also returns the underlying store, since a
// Registry started against a task from wm must persist against that same
// store -- runs.task_id references tasks(id), enforced via foreign_keys
// pragma (see store.sqliteDSN).
func newTestWorkspaceManager(t *testing.T) (*workspace.Manager, *store.Store) {
	t.Helper()
	s := newTestStore(t)
	return workspace.New(s), s
}

func newTestRegistry(t *testing.T, st *store.Store) *Registry {
	t.Helper()
	reg, err := New(st)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	// Drain every in-flight run (and any queue delivery it triggers) before
	// the test returns. Reg.Stop only signals; the run's finish persists
	// session handles, usage and status asynchronously, and without waiting
	// those writes race the store Close and t.TempDir's RemoveAll ("directory
	// not empty" / "database is closed"). Registered here, after the store
	// and (normally) the task worktree, so LIFO cleanup runs it first.
	t.Cleanup(reg.CloseAll)
	return reg
}

func newTestRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()

	runGitT(t, dir, "init")
	runGitT(t, dir, "config", "core.autocrlf", "false")
	runGitT(t, dir, "config", "user.email", "test@example.com")
	runGitT(t, dir, "config", "user.name", "Test")

	readme := filepath.Join(dir, "README.md")
	if err := os.WriteFile(readme, []byte("hello\n"), 0o644); err != nil {
		t.Fatalf("write README: %v", err)
	}
	runGitT(t, dir, "add", "README.md")
	runGitT(t, dir, "commit", "-m", "initial commit")

	return dir
}

func runGitT(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v: %s", args, err, out)
	}
}

// newTestTask creates a workspace and a task with a real git worktree, and
// (if scenario is non-empty) writes it as the "scenario" file inside the
// worktree for the fake agent to read -- see internal/taskrunner/fakeagent.
func newTestTask(t *testing.T, wm *workspace.Manager, scenario string) store.Task {
	t.Helper()

	repo := newTestRepo(t)
	ws, err := wm.CreateWorkspace(repo, "W", "hard", nil)
	if err != nil {
		t.Fatalf("CreateWorkspace() error = %v", err)
	}
	task, err := wm.CreateTask(ws.ID, nil, "Task")
	if err != nil {
		t.Fatalf("CreateTask() error = %v", err)
	}

	if scenario != "" {
		if err := os.WriteFile(filepath.Join(*task.WorktreePath, "scenario"), []byte(scenario), 0o644); err != nil {
			t.Fatalf("write scenario file: %v", err)
		}
	}

	return task
}

// withoutUsage drops the turn's usage event, which these tests aren't about.
func withoutUsage(events []Event) []Event {
	var out []Event
	for _, e := range events {
		if e.Type != taskrunner.EventTypeUsage {
			out = append(out, e)
		}
	}
	return out
}

func newTestRunner(wm *workspace.Manager) *taskrunner.Runner {
	return taskrunner.New(wm, taskrunner.WithACPCommand(taskrunner.ProviderGLM, []string{fakeACPAgentPath}))
}

// drainToClose reads events off ch until it closes, with a timeout, and
// returns everything received.
func drainToClose(t *testing.T, ch <-chan Event, timeout time.Duration) []Event {
	t.Helper()
	var got []Event
	deadline := time.After(timeout)
	for {
		select {
		case e, ok := <-ch:
			if !ok {
				return got
			}
			got = append(got, e)
		case <-deadline:
			t.Fatalf("timed out after %s waiting for events to close, got %d so far: %+v", timeout, len(got), got)
		}
	}
}

func waitForStatus(t *testing.T, reg *Registry, runID string, want Status, timeout time.Duration) RunStatus {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for {
		_, status, err := reg.History(runID)
		if err != nil {
			t.Fatalf("History(%q) error = %v", runID, err)
		}
		if status.Status == want {
			return status
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for run %q to reach status %q, still %q", runID, want, status.Status)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// A run rebuilt from a row that still says running has no driver to stop:
// CloseAll must not wait for it.
func TestCloseAll_IgnoresARebuiltRunThatSaysRunning(t *testing.T) {
	t.Parallel()
	e := newQueuedTestEnv(t, "")
	r := rehydrateMeta(e.st, store.Run{ID: "stale", TaskID: e.task.ID, Status: string(StatusRunning), StartedAt: time.Now()})
	e.reg.mu.Lock()
	e.reg.runs[r.id] = r
	e.reg.mu.Unlock()
	done := make(chan struct{})
	go func() { e.reg.CloseAll(); close(done) }()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		e.reg.mu.Lock()
		delete(e.reg.runs, r.id) // lets the loop end
		e.reg.mu.Unlock()
		t.Fatal("CloseAll did not return")
	}
}

// waitForSettled waits until the journal has the run's run.settled event,
// written a moment after the registry reports the final status. It is what
// starts a follow evaluation outside tests.
func waitForSettled(t *testing.T, st *store.Store, runID string) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		var settled bool
		err := st.DB().QueryRow(`SELECT EXISTS (SELECT 1 FROM events WHERE kind = 'run.settled' AND run_id = ?)`, runID).Scan(&settled)
		if err == nil && settled {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("run %q has no run.settled event (err %v)", runID, err)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// waitForPermissionRequest polls runID's history for its first
// taskrunner.EventTypePermissionRequest event, returning it once found.
func waitForPermissionRequest(t *testing.T, reg *Registry, runID string, timeout time.Duration) taskrunner.Event {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for {
		hist, _, err := reg.History(runID)
		if err != nil {
			t.Fatalf("History(%q) error = %v", runID, err)
		}
		for _, e := range hist {
			if e.Type == taskrunner.EventTypePermissionRequest {
				return e
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for run %q to record a permission request, history so far: %+v", runID, hist)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func waitForHistoryLen(t *testing.T, reg *Registry, runID string, n int, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for {
		hist, _, err := reg.History(runID)
		if err != nil {
			t.Fatalf("History(%q) error = %v", runID, err)
		}
		if len(hist) >= n {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for run %q to have >= %d history events, has %d", runID, n, len(hist))
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestRegistry_Start_RunsToCompletion(t *testing.T) {
	t.Parallel()
	wm, st := newTestWorkspaceManager(t)
	task := newTestTask(t, wm, "")
	runner := newTestRunner(wm)
	reg := newTestRegistry(t, st)

	runID, err := reg.Start(context.Background(), wm, runner, task.ID, 0, taskrunner.ProviderGLM, "hi", taskrunner.PermissionSettings{}, "")
	if err != nil {
		t.Fatalf("Start() error = %v", err)
	}

	status := waitForStatus(t, reg, runID, StatusDone, 5*time.Second)
	if status.StopReason != "end_turn" {
		t.Fatalf("StopReason = %q, want %q", status.StopReason, "end_turn")
	}
	if status.TaskID != task.ID {
		t.Fatalf("TaskID = %d, want %d", status.TaskID, task.ID)
	}
	if status.FinishedAt == nil {
		t.Fatal("FinishedAt is nil, want set on a done run")
	}

	hist, _, err := reg.History(runID)
	if err != nil {
		t.Fatalf("History() error = %v", err)
	}
	hist = withoutUsage(hist)
	if len(hist) != 3 {
		t.Fatalf("got %d history events, want 3: %+v", len(hist), hist)
	}
	if hist[2].Type != taskrunner.EventTypeDone {
		t.Fatalf("last event = %+v, want EventTypeDone", hist[2])
	}
}

func TestRegistry_Start_UnknownTask_FailsSynchronously(t *testing.T) {
	t.Parallel()
	wm, st := newTestWorkspaceManager(t)
	runner := newTestRunner(wm)
	reg := newTestRegistry(t, st)

	_, err := reg.Start(context.Background(), wm, runner, 999999, 0, taskrunner.ProviderGLM, "hi", taskrunner.PermissionSettings{}, "")
	if err == nil {
		t.Fatal("Start() error = nil, want error for unknown task")
	}
	if len(reg.List(0)) != 0 {
		t.Fatalf("List() = %v, want no runs registered after a failed Start", reg.List(0))
	}
}

// TestRegistry_History_OnRunningRun_ReturnsWithoutBlocking proves History
// returns whatever has been recorded so far for a still-running run
// instead of waiting for it to finish -- the "hang" scenario blocks for an
// hour after its first chunk, so this only passes if History didn't wait
// for that.
func TestRegistry_History_OnRunningRun_ReturnsWithoutBlocking(t *testing.T) {
	t.Parallel()
	wm, st := newTestWorkspaceManager(t)
	task := newTestTask(t, wm, "hang")
	runner := newTestRunner(wm)
	reg := newTestRegistry(t, st)

	runID, err := reg.Start(context.Background(), wm, runner, task.ID, 0, taskrunner.ProviderGLM, "hi", taskrunner.PermissionSettings{}, "")
	if err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	t.Cleanup(func() { _ = reg.Stop(runID) })

	waitForHistoryLen(t, reg, runID, 1, 5*time.Second)

	hist, status, err := reg.History(runID)
	if err != nil {
		t.Fatalf("History() error = %v", err)
	}
	if status.Status != StatusRunning {
		t.Fatalf("Status = %q, want %q", status.Status, StatusRunning)
	}
	if len(hist) != 1 || hist[0].Text != "before hang" {
		t.Fatalf("history = %+v, want one chunk %q", hist, "before hang")
	}
}

// TestRegistry_Subscribe_MidRunAttach_BackfillThenLive proves a subscriber
// joining mid-run gets backfilled with what already happened, then the
// remaining live events, in order, ending with the channel closing once
// the run goes terminal.
func TestRegistry_Subscribe_MidRunAttach_BackfillThenLive(t *testing.T) {
	t.Parallel()
	wm, st := newTestWorkspaceManager(t)
	task := newTestTask(t, wm, "")
	runner := newTestRunner(wm)
	reg := newTestRegistry(t, st)

	runID, err := reg.Start(context.Background(), wm, runner, task.ID, 0, taskrunner.ProviderGLM, "hi", taskrunner.PermissionSettings{}, "")
	if err != nil {
		t.Fatalf("Start() error = %v", err)
	}

	// Give the run a moment's head start so there's a real chance some
	// history exists before Subscribe -- not required for correctness
	// (Subscribe is correct at any point per its own doc comment), but
	// makes this test actually exercise the backfill path rather than
	// just the all-live path.
	waitForHistoryLen(t, reg, runID, 1, 5*time.Second)

	events, unsubscribe, err := reg.Subscribe(runID)
	if err != nil {
		t.Fatalf("Subscribe() error = %v", err)
	}
	defer unsubscribe()

	got := withoutUsage(drainToClose(t, events, 5*time.Second))
	if len(got) != 3 {
		t.Fatalf("got %d events, want 3: %+v", len(got), got)
	}
	if got[0].Text != "Hello, " || got[1].Text != "world!" {
		t.Fatalf("got = %+v, want texts %q then %q", got, "Hello, ", "world!")
	}
	if got[2].Type != taskrunner.EventTypeDone {
		t.Fatalf("got[2] = %+v, want EventTypeDone", got[2])
	}

	status := waitForStatus(t, reg, runID, StatusDone, time.Second)
	if status.StopReason != "end_turn" {
		t.Fatalf("StopReason = %q, want %q", status.StopReason, "end_turn")
	}
}

// TestRegistry_Subscribe_AlreadyFinished proves attaching to a run that's
// already terminal by the time Subscribe is called still gets its full
// history, then an immediately-closed channel -- not a hang waiting for
// events that will never come.
func TestRegistry_Subscribe_AlreadyFinished(t *testing.T) {
	t.Parallel()
	wm, st := newTestWorkspaceManager(t)
	task := newTestTask(t, wm, "")
	runner := newTestRunner(wm)
	reg := newTestRegistry(t, st)

	runID, err := reg.Start(context.Background(), wm, runner, task.ID, 0, taskrunner.ProviderGLM, "hi", taskrunner.PermissionSettings{}, "")
	if err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	waitForStatus(t, reg, runID, StatusDone, 5*time.Second)

	events, unsubscribe, err := reg.Subscribe(runID)
	if err != nil {
		t.Fatalf("Subscribe() error = %v", err)
	}
	defer unsubscribe()

	got := withoutUsage(drainToClose(t, events, time.Second))
	if len(got) != 3 {
		t.Fatalf("got %d events, want 3: %+v", len(got), got)
	}
}

// TestRegistry_Stop_FromAnyCaller_CancelsTheRun proves Stop actually
// cancels a running turn (subprocess killed, run reaches StatusStopped)
// with no notion of "which connection started it" baked into Registry
// itself -- Stop just takes a run ID.
func TestRegistry_Stop_FromAnyCaller_CancelsTheRun(t *testing.T) {
	t.Parallel()
	wm, st := newTestWorkspaceManager(t)
	task := newTestTask(t, wm, "hang")
	runner := newTestRunner(wm)
	reg := newTestRegistry(t, st)

	runID, err := reg.Start(context.Background(), wm, runner, task.ID, 0, taskrunner.ProviderGLM, "hi", taskrunner.PermissionSettings{}, "")
	if err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	waitForHistoryLen(t, reg, runID, 1, 5*time.Second)

	start := time.Now()
	if err := reg.Stop(runID); err != nil {
		t.Fatalf("Stop() error = %v", err)
	}
	status := waitForStatus(t, reg, runID, StatusStopped, 5*time.Second)
	if elapsed := time.Since(start); elapsed > 5*time.Second {
		t.Fatalf("Stop() took %s to take effect, want well under the fake agent's 1h hang", elapsed)
	}
	if status.FinishedAt == nil {
		t.Fatal("FinishedAt is nil, want set once stopped")
	}
}

func TestRegistry_Stop_AlreadyFinished_IsNotAnError(t *testing.T) {
	t.Parallel()
	wm, st := newTestWorkspaceManager(t)
	task := newTestTask(t, wm, "")
	runner := newTestRunner(wm)
	reg := newTestRegistry(t, st)

	runID, err := reg.Start(context.Background(), wm, runner, task.ID, 0, taskrunner.ProviderGLM, "hi", taskrunner.PermissionSettings{}, "")
	if err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	waitForStatus(t, reg, runID, StatusDone, 5*time.Second)

	if err := reg.Stop(runID); err != nil {
		t.Fatalf("Stop() on a finished run: error = %v, want nil", err)
	}
	_, status, err := reg.History(runID)
	if err != nil {
		t.Fatalf("History() error = %v", err)
	}
	if status.Status != StatusDone {
		t.Fatalf("Status = %q after Stop() on a finished run, want unchanged %q", status.Status, StatusDone)
	}
}

func TestRegistry_Stop_UnknownRun_ReturnsErrNotFound(t *testing.T) {
	t.Parallel()
	reg := newTestRegistry(t, newTestStore(t))
	if err := reg.Stop("no-such-run"); err != ErrNotFound {
		t.Fatalf("Stop() error = %v, want ErrNotFound", err)
	}
}

// TestRegistry_Unsubscribe_DoesNotStopTheRun proves detaching a subscriber
// (calling unsubscribe) is unrelated to Stop: the run keeps going, and a
// later History/Subscribe on it still works normally.
func TestRegistry_Unsubscribe_DoesNotStopTheRun(t *testing.T) {
	t.Parallel()
	wm, st := newTestWorkspaceManager(t)
	task := newTestTask(t, wm, "hang")
	runner := newTestRunner(wm)
	reg := newTestRegistry(t, st)

	runID, err := reg.Start(context.Background(), wm, runner, task.ID, 0, taskrunner.ProviderGLM, "hi", taskrunner.PermissionSettings{}, "")
	if err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	t.Cleanup(func() { _ = reg.Stop(runID) })

	events, unsubscribe, err := reg.Subscribe(runID)
	if err != nil {
		t.Fatalf("Subscribe() error = %v", err)
	}
	select {
	case <-events:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for the first backfilled/live event")
	}
	unsubscribe()

	// Give the (nonexistent, since detaching doesn't stop anything) stop
	// signal time to have taken effect if it wrongly had one.
	time.Sleep(50 * time.Millisecond)
	_, status, err := reg.History(runID)
	if err != nil {
		t.Fatalf("History() after unsubscribe: error = %v", err)
	}
	if status.Status != StatusRunning {
		t.Fatalf("Status = %q after unsubscribe, want still %q", status.Status, StatusRunning)
	}

	events2, unsubscribe2, err := reg.Subscribe(runID)
	if err != nil {
		t.Fatalf("Subscribe() after prior unsubscribe: error = %v", err)
	}
	defer unsubscribe2()
	select {
	case _, ok := <-events2:
		if !ok {
			t.Fatal("events2 closed immediately, want the still-running run's backfill")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("timed out re-subscribing after a prior unsubscribe")
	}
}

// TestRegistry_TwoRuns_DoNotCrossContaminate proves two concurrently
// running Runs keep fully independent history/subscriber state.
func TestRegistry_TwoRuns_DoNotCrossContaminate(t *testing.T) {
	t.Parallel()
	wm, st := newTestWorkspaceManager(t)
	taskA := newTestTask(t, wm, "")
	taskB := newTestTask(t, wm, "")
	runner := newTestRunner(wm)
	reg := newTestRegistry(t, st)

	runA, err := reg.Start(context.Background(), wm, runner, taskA.ID, 0, taskrunner.ProviderGLM, "hi a", taskrunner.PermissionSettings{}, "")
	if err != nil {
		t.Fatalf("Start(A) error = %v", err)
	}
	runB, err := reg.Start(context.Background(), wm, runner, taskB.ID, 0, taskrunner.ProviderGLM, "hi b", taskrunner.PermissionSettings{}, "")
	if err != nil {
		t.Fatalf("Start(B) error = %v", err)
	}
	if runA == runB {
		t.Fatalf("Start() returned the same run ID twice: %q", runA)
	}

	waitForStatus(t, reg, runA, StatusDone, 5*time.Second)
	waitForStatus(t, reg, runB, StatusDone, 5*time.Second)

	histA, statusA, err := reg.History(runA)
	if err != nil {
		t.Fatalf("History(A) error = %v", err)
	}
	histB, statusB, err := reg.History(runB)
	if err != nil {
		t.Fatalf("History(B) error = %v", err)
	}
	histA, histB = withoutUsage(histA), withoutUsage(histB)
	if len(histA) != 3 || len(histB) != 3 {
		t.Fatalf("len(histA) = %d, len(histB) = %d, want 3 and 3", len(histA), len(histB))
	}
	if statusA.TaskID != taskA.ID || statusB.TaskID != taskB.ID {
		t.Fatalf("statusA.TaskID = %d, statusB.TaskID = %d, want %d and %d", statusA.TaskID, statusB.TaskID, taskA.ID, taskB.ID)
	}
}

func TestRegistry_List_ReflectsCurrentStatus(t *testing.T) {
	t.Parallel()
	wm, st := newTestWorkspaceManager(t)
	taskDone := newTestTask(t, wm, "")
	taskHang := newTestTask(t, wm, "hang")
	runner := newTestRunner(wm)
	reg := newTestRegistry(t, st)

	runDone, err := reg.Start(context.Background(), wm, runner, taskDone.ID, 0, taskrunner.ProviderGLM, "hi", taskrunner.PermissionSettings{}, "")
	if err != nil {
		t.Fatalf("Start(done) error = %v", err)
	}
	waitForStatus(t, reg, runDone, StatusDone, 5*time.Second)

	runStopped, err := reg.Start(context.Background(), wm, runner, taskHang.ID, 0, taskrunner.ProviderGLM, "hi", taskrunner.PermissionSettings{}, "")
	if err != nil {
		t.Fatalf("Start(hang) error = %v", err)
	}
	waitForHistoryLen(t, reg, runStopped, 1, 5*time.Second)
	if err := reg.Stop(runStopped); err != nil {
		t.Fatalf("Stop() error = %v", err)
	}
	waitForStatus(t, reg, runStopped, StatusStopped, 5*time.Second)

	byID := map[string]RunSummary{}
	for _, s := range reg.List(0) {
		byID[s.ID] = s
	}
	if got := byID[runDone].Status; got != StatusDone {
		t.Fatalf("List()[done].Status = %q, want %q", got, StatusDone)
	}
	if got := byID[runStopped].Status; got != StatusStopped {
		t.Fatalf("List()[stopped].Status = %q, want %q", got, StatusStopped)
	}
}

// TestRegistry_PermissionRequest_AppearsInHistoryBlocksThenRespondPermissionUnblocks
// proves the full pending-permission bridge end to end: the fake agent's
// "permission" scenario issues a real session/request_permission call,
// which appears as a taskrunner.EventTypePermissionRequest in the run's
// history (the same path run.attach/run.logs read from) with the options it
// offered; the run stays running (not just "hasn't gotten around to
// finishing yet" -- confirmed by a real wait below) until
// RespondPermission answers it; and once answered, the blocked Decide call
// unblocks with that exact choice, which the fake agent echoes back in its
// final chunk, and a matching EventTypePermissionResolved is recorded
// after the request in history.
func TestRegistry_PermissionRequest_AppearsInHistoryBlocksThenRespondPermissionUnblocks(t *testing.T) {
	t.Parallel()
	wm, st := newTestWorkspaceManager(t)
	task := newTestTask(t, wm, "permission")
	runner := newTestRunner(wm)
	reg := newTestRegistry(t, st)

	runID, err := reg.Start(context.Background(), wm, runner, task.ID, 0, taskrunner.ProviderGLM, "hi", taskrunner.PermissionSettings{}, "")
	if err != nil {
		t.Fatalf("Start() error = %v", err)
	}

	req := waitForPermissionRequest(t, reg, runID, 5*time.Second)
	if req.PermissionRequestID == "" {
		t.Fatal("PermissionRequestID is empty")
	}
	if req.PermissionSummary != "Run a risky command" {
		t.Fatalf("PermissionSummary = %q, want %q", req.PermissionSummary, "Run a risky command")
	}
	wantOpts := []taskrunner.PermissionOption{
		{ID: "allow-1", Label: "Allow", Kind: "allow_once"},
		{ID: "deny-1", Label: "Deny", Kind: "reject_once"},
	}
	if len(req.PermissionOptions) != 2 || req.PermissionOptions[0] != wantOpts[0] || req.PermissionOptions[1] != wantOpts[1] {
		t.Fatalf("PermissionOptions = %+v, want %+v", req.PermissionOptions, wantOpts)
	}

	// Confirm the run is genuinely still blocked on the request, not just
	// not-yet-finished: give it a real moment and check it hasn't gone
	// terminal on its own.
	time.Sleep(100 * time.Millisecond)
	_, status, err := reg.History(runID)
	if err != nil {
		t.Fatalf("History() error = %v", err)
	}
	if status.Status != StatusRunning {
		t.Fatalf("Status = %q before answering the permission request, want still %q", status.Status, StatusRunning)
	}

	if err := reg.RespondPermission(runID, req.PermissionRequestID, "allow-1"); err != nil {
		t.Fatalf("RespondPermission() error = %v", err)
	}

	status = waitForStatus(t, reg, runID, StatusDone, 5*time.Second)
	if status.StopReason != "end_turn" {
		t.Fatalf("StopReason = %q, want %q", status.StopReason, "end_turn")
	}

	hist, _, err := reg.History(runID)
	if err != nil {
		t.Fatalf("History() error = %v", err)
	}
	var sawResolvedAfterRequest, sawFinalChunk bool
	requestIdx, resolvedIdx := -1, -1
	for i, e := range hist {
		switch {
		case e.Type == taskrunner.EventTypePermissionRequest:
			requestIdx = i
		case e.Type == taskrunner.EventTypePermissionResolved:
			resolvedIdx = i
			if e.PermissionRequestID != req.PermissionRequestID {
				t.Fatalf("resolved event's PermissionRequestID = %q, want %q", e.PermissionRequestID, req.PermissionRequestID)
			}
			if e.PermissionOptionID != "allow-1" {
				t.Fatalf("resolved event's PermissionOptionID = %q, want %q", e.PermissionOptionID, "allow-1")
			}
			if e.PermissionResolution != taskrunner.PermissionResolvedByHuman {
				t.Fatalf("resolved event's PermissionResolution = %q, want %q -- a real RespondPermission call must be distinguishable from an auto-resolution", e.PermissionResolution, taskrunner.PermissionResolvedByHuman)
			}
			sawResolvedAfterRequest = requestIdx >= 0 && resolvedIdx > requestIdx
		case e.Type == taskrunner.EventTypeText && e.Text == "chose:allow-1":
			sawFinalChunk = true
		}
	}
	if !sawResolvedAfterRequest {
		t.Fatalf("EventTypePermissionResolved did not appear after EventTypePermissionRequest in history: %+v", hist)
	}
	if !sawFinalChunk {
		t.Fatalf("history does not include the agent's post-decision chunk reflecting the chosen option: %+v", hist)
	}
}

// startedRun starts a GLM run on a fresh task with perm and returns the
// registry and its own *run once the turn has finished, for tests that
// drive runPermissionDecider.Decide directly.
func startedRun(t *testing.T, perm taskrunner.PermissionSettings) (*Registry, *run, string) {
	t.Helper()
	wm, st := newTestWorkspaceManager(t)
	task := newTestTask(t, wm, "")
	reg := newTestRegistry(t, st)
	runID, err := reg.Start(context.Background(), wm, newTestRunner(wm), task.ID, 0, taskrunner.ProviderGLM, "hi", perm, "")
	if err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	waitForStatus(t, reg, runID, StatusDone, 5*time.Second)
	reg.mu.Lock()
	r := reg.runs[runID]
	reg.mu.Unlock()
	if r == nil {
		t.Fatalf("run %q not found in registry", runID)
	}
	return reg, r, runID
}

var allowDenyOptions = []taskrunner.PermissionOption{
	{ID: "allow-1", Label: "Allow", Kind: "allow_once"},
	{ID: "deny-1", Label: "Deny", Kind: "reject_once"},
}

// TestRunPermissionDecider_Decide_AutoAccept_AutoAllows proves an ACP run's
// AutoAccept (the human's own per-run choice, ADR-0019) resolves a request
// to its allow option immediately -- never pending -- and tags the
// resolution PermissionResolvedByAutoAccept, not PermissionResolvedByHuman.
func TestRunPermissionDecider_Decide_AutoAccept_AutoAllows(t *testing.T) {
	t.Parallel()
	reg, r, _ := startedRun(t, taskrunner.PermissionSettings{AutoAccept: true})
	decider := runPermissionDecider{reg: reg, r: r}

	optionID, err := decider.Decide(context.Background(), "Run a risky command", allowDenyOptions)
	if err != nil {
		t.Fatalf("Decide() error = %v", err)
	}
	if optionID != "allow-1" {
		t.Fatalf("Decide() = %q, want allow-1", optionID)
	}

	r.mu.Lock()
	pending := len(r.pendingPermissions)
	hist := append([]taskrunner.Event(nil), r.history...)
	r.mu.Unlock()
	if pending != 0 {
		t.Fatalf("pendingPermissions = %d, want 0", pending)
	}
	var resolved int
	for _, e := range hist {
		if e.Type == taskrunner.EventTypePermissionResolved {
			resolved++
			if e.PermissionResolution != taskrunner.PermissionResolvedByAutoAccept || e.PermissionOptionID != "allow-1" {
				t.Fatalf("resolved = %+v, want auto_accept/allow-1", e)
			}
		}
	}
	if resolved != 1 {
		t.Fatalf("resolved events = %d, want 1", resolved)
	}
}

// TestRunPermissionDecider_Decide_NeverAutoAllows is S3: without
// AutoAccept, nothing is ever auto-allowed -- including commands the
// removed auto-safe allowlist used to wave through (ADR-0019). Each one
// becomes pending and only a real RespondPermission resolves it, with the
// human's choice coming back unchanged.
func TestRunPermissionDecider_Decide_NeverAutoAllows(t *testing.T) {
	t.Parallel()
	reg, r, runID := startedRun(t, taskrunner.PermissionSettings{})
	decider := runPermissionDecider{reg: reg, r: r}

	for _, summary := range []string{"run go test ./...", "run gofmt -l .", "run git commit -m x", "run rm -rf /"} {
		t.Run(summary, func(t *testing.T) {
			type result struct {
				optionID string
				err      error
			}
			resultCh := make(chan result, 1)
			go func() {
				optionID, err := decider.Decide(context.Background(), summary, allowDenyOptions)
				resultCh <- result{optionID, err}
			}()

			var requestID string
			deadline := time.Now().Add(2 * time.Second)
			for requestID == "" && time.Now().Before(deadline) {
				r.mu.Lock()
				for id := range r.pendingPermissions {
					requestID = id
				}
				r.mu.Unlock()
				if requestID == "" {
					time.Sleep(5 * time.Millisecond)
				}
			}
			if requestID == "" {
				t.Fatalf("Decide(%q) never became pending -- it must not be auto-decided", summary)
			}
			if err := reg.RespondPermission(runID, requestID, "deny-1"); err != nil {
				t.Fatalf("RespondPermission() error = %v", err)
			}
			select {
			case res := <-resultCh:
				if res.err != nil || res.optionID != "deny-1" {
					t.Fatalf("Decide(%q) = %q/%v, want the human's deny-1", summary, res.optionID, res.err)
				}
			case <-time.After(2 * time.Second):
				t.Fatalf("Decide(%q) did not unblock after RespondPermission", summary)
			}
		})
	}
}

// TestRegistry_AutoAccept_RealACPRequest proves AutoAccept end to end
// against the fake agent's real session/request_permission: the run
// completes with no human answering, the agent was told the allow option,
// and the history shows an auto_accept resolution.
func TestRegistry_AutoAccept_RealACPRequest(t *testing.T) {
	t.Parallel()
	wm, st := newTestWorkspaceManager(t)
	task := newTestTask(t, wm, "permission")
	reg := newTestRegistry(t, st)

	runID, err := reg.Start(context.Background(), wm, newTestRunner(wm), task.ID, 0, taskrunner.ProviderGLM, "hi", taskrunner.PermissionSettings{AutoAccept: true}, "")
	if err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	status := waitForStatus(t, reg, runID, StatusDone, 5*time.Second)
	if !status.AutoAccept {
		t.Fatalf("RunStatus.AutoAccept = false, want true")
	}
	hist, _, _ := reg.History(runID)
	var sawAuto, sawChoice bool
	for _, e := range hist {
		if e.Type == taskrunner.EventTypePermissionResolved && e.PermissionResolution == taskrunner.PermissionResolvedByAutoAccept {
			sawAuto = true
		}
		if e.Type == taskrunner.EventTypeText && e.Text == "chose:allow-1" {
			sawChoice = true
		}
	}
	if !sawAuto || !sawChoice {
		t.Fatalf("history = %+v, want an auto_accept resolution and chose:allow-1", hist)
	}
}

// TestRegistry_SetAutoAccept_MidRun is S12: turning AutoAccept on while
// the run is live makes the next permission request auto-allowed (the
// fake agent's "permission-edit" scenario sends "ready", waits, then
// asks).
func TestRegistry_SetAutoAccept_MidRun(t *testing.T) {
	t.Parallel()
	wm, st := newTestWorkspaceManager(t)
	task := newTestTask(t, wm, "permission-edit")
	reg := newTestRegistry(t, st)

	runID, err := reg.Start(context.Background(), wm, newTestRunner(wm), task.ID, 0, taskrunner.ProviderGLM, "hi", taskrunner.PermissionSettings{}, "")
	if err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	waitForText(t, reg, runID, "ready", 5*time.Second)
	if err := reg.SetAutoAccept(runID, true); err != nil {
		t.Fatalf("SetAutoAccept() error = %v", err)
	}
	waitForStatus(t, reg, runID, StatusDone, 5*time.Second)
	waitForText(t, reg, runID, "chose:allow-1", time.Second)

	if err := reg.SetAutoAccept(runID, false); err == nil {
		t.Fatal("SetAutoAccept() on a finished run = nil, want error")
	}
}

func waitForText(t *testing.T, reg *Registry, runID, text string, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for {
		hist, _, err := reg.History(runID)
		if err != nil {
			t.Fatalf("History(%q) error = %v", runID, err)
		}
		for _, e := range hist {
			if e.Type == taskrunner.EventTypeText && e.Text == text {
				return
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for text %q in run %q: %+v", text, runID, hist)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// TestRegistry_Start_ValidatesPermissionSettings is S10 at the Registry
// layer: an unknown mode for the provider, or AutoAccept on a non-ACP
// provider, is rejected before anything is spawned; an empty mode records
// the provider's DefaultMode.
func TestRegistry_Start_ValidatesPermissionSettings(t *testing.T) {
	t.Parallel()
	wm, st := newTestWorkspaceManager(t)
	reg := newTestRegistry(t, st)
	runner := newTestRunner(wm)

	for _, tc := range []struct {
		provider taskrunner.Provider
		perm     taskrunner.PermissionSettings
		want     string
	}{
		{taskrunner.ProviderClaudeNative, taskrunner.PermissionSettings{Mode: "auto-safe"}, "invalid permission mode"},
		{taskrunner.ProviderClaudeNative, taskrunner.PermissionSettings{AutoAccept: true}, "autoAccept is not supported"},
		{taskrunner.ProviderCodexNative, taskrunner.PermissionSettings{Mode: "bypassPermissions"}, "invalid permission mode"},
	} {
		task := newTestTask(t, wm, "")
		_, err := reg.Start(context.Background(), wm, runner, task.ID, 0, tc.provider, "hi", tc.perm, "")
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("Start(%s, %+v) error = %v, want %q", tc.provider, tc.perm, err, tc.want)
		}
	}

	task := newTestTask(t, wm, "")
	runID, err := reg.Start(context.Background(), wm, runner, task.ID, 0, taskrunner.ProviderGLM, "hi", taskrunner.PermissionSettings{}, "")
	if err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	status := waitForStatus(t, reg, runID, StatusDone, 5*time.Second)
	if status.PermissionMode != taskrunner.ACPModeDefault {
		t.Fatalf("PermissionMode = %q, want the provider default %q", status.PermissionMode, taskrunner.ACPModeDefault)
	}
	row, err := st.GetRun(runID)
	if err != nil {
		t.Fatalf("GetRun() error = %v", err)
	}
	if row.PermissionMode != taskrunner.ACPModeDefault || row.AutoAccept {
		t.Fatalf("persisted = %q/%v, want default/false", row.PermissionMode, row.AutoAccept)
	}
}

// TestRegistry_SetPermissionMode is S11 at the Registry layer: a live ACP
// run switches via the agent's session/set_mode (validated against the
// modes its session advertised) and reports the new mode; an unknown mode
// is rejected; a finished run and an unknown run both fail.
func TestRegistry_SetPermissionMode(t *testing.T) {
	t.Parallel()
	wm, st := newTestWorkspaceManager(t)
	task := newTestTask(t, wm, "permission")
	reg := newTestRegistry(t, st)
	runner := taskrunner.New(wm, taskrunner.WithACPCommand(taskrunner.ProviderGLM, []string{fakeACPAgentPath, "modes:session"}))

	runID, err := reg.Start(context.Background(), wm, runner, task.ID, 0, taskrunner.ProviderGLM, "hi", taskrunner.PermissionSettings{}, "")
	if err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	req := waitForPermissionRequest(t, reg, runID, 5*time.Second)

	if err := reg.SetPermissionMode(context.Background(), runID, "not-a-mode"); err == nil || !strings.Contains(err.Error(), "invalid permission mode") {
		t.Fatalf("SetPermissionMode(not-a-mode) error = %v, want invalid permission mode", err)
	}
	if err := reg.SetPermissionMode(context.Background(), runID, "accept_edits"); err != nil {
		t.Fatalf("SetPermissionMode(accept_edits) error = %v", err)
	}
	_, status, _ := reg.History(runID)
	if status.PermissionMode != "accept_edits" {
		t.Fatalf("RunStatus.PermissionMode = %q, want accept_edits", status.PermissionMode)
	}
	data, err := os.ReadFile(filepath.Join(*task.WorktreePath, "session-mode"))
	if err != nil || strings.TrimSpace(string(data)) != "set_mode:accept_edits" {
		t.Fatalf("session-mode = %q/%v, want set_mode:accept_edits", data, err)
	}

	if err := reg.RespondPermission(runID, req.PermissionRequestID, "allow-1"); err != nil {
		t.Fatalf("RespondPermission() error = %v", err)
	}
	waitForStatus(t, reg, runID, StatusDone, 5*time.Second)
	if err := reg.SetPermissionMode(context.Background(), runID, "default"); err == nil {
		t.Fatal("SetPermissionMode() on a finished run = nil, want error")
	}
	if err := reg.SetPermissionMode(context.Background(), "no-such-run", "default"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("SetPermissionMode(unknown run) error = %v, want ErrNotFound", err)
	}
}

// TestRegistry_SetPermissionMode_PersistedToStore is the persistence half
// of S11 (ADR-0019 review #6): a successful live switch must update the
// run's store row too, so after a daemon restart the rehydrated registry
// reports the mode the run ended in, not the one it started in. Covers
// SetPermissionMode and SetAutoAccept.
func TestRegistry_SetPermissionMode_PersistedToStore(t *testing.T) {
	t.Parallel()
	wm, st := newTestWorkspaceManager(t)
	task := newTestTask(t, wm, "permission")
	reg := newTestRegistry(t, st)
	runner := taskrunner.New(wm, taskrunner.WithACPCommand(taskrunner.ProviderGLM, []string{fakeACPAgentPath, "modes:session"}))

	runID, err := reg.Start(context.Background(), wm, runner, task.ID, 0, taskrunner.ProviderGLM, "hi", taskrunner.PermissionSettings{}, "")
	if err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	req := waitForPermissionRequest(t, reg, runID, 5*time.Second)

	if err := reg.SetPermissionMode(context.Background(), runID, "accept_edits"); err != nil {
		t.Fatalf("SetPermissionMode() error = %v", err)
	}
	if err := reg.SetAutoAccept(runID, true); err != nil {
		t.Fatalf("SetAutoAccept() error = %v", err)
	}
	row, err := st.GetRun(runID)
	if err != nil {
		t.Fatalf("GetRun() error = %v", err)
	}
	if row.PermissionMode != "accept_edits" || !row.AutoAccept {
		t.Fatalf("stored = %q/%v, want accept_edits/true after live switches", row.PermissionMode, row.AutoAccept)
	}

	if err := reg.RespondPermission(runID, req.PermissionRequestID, "allow-1"); err != nil {
		t.Fatalf("RespondPermission() error = %v", err)
	}
	waitForStatus(t, reg, runID, StatusDone, 5*time.Second)

	reg2 := newTestRegistry(t, st)
	_, status, err := reg2.History(runID)
	if err != nil {
		t.Fatalf("rehydrated History(%q) error = %v", runID, err)
	}
	if status.PermissionMode != "accept_edits" || !status.AutoAccept {
		t.Fatalf("rehydrated = %q/%v, want accept_edits/true", status.PermissionMode, status.AutoAccept)
	}
}

// TestRegistry_SetPermissionMode_CodexUnsupported proves Codex, whose mode
// rides on thread/start, rejects a mid-run switch with
// taskrunner.ErrModeSwitchNotSupported.
func TestRegistry_SetPermissionMode_CodexUnsupported(t *testing.T) {
	t.Parallel()
	wm, st := newTestWorkspaceManager(t)
	task := newTestTask(t, wm, "permission")
	reg := newTestRegistry(t, st)
	runner := taskrunner.New(wm, taskrunner.WithCodexCommand([]string{fakeCodexAgentPath}))

	runID, err := reg.Start(context.Background(), wm, runner, task.ID, 0, taskrunner.ProviderCodexNative, "hi", taskrunner.PermissionSettings{}, "")
	if err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	req := waitForPermissionRequest(t, reg, runID, 5*time.Second)
	if err := reg.SetPermissionMode(context.Background(), runID, taskrunner.CodexModeFullAccess); !errors.Is(err, taskrunner.ErrModeSwitchNotSupported) {
		t.Fatalf("SetPermissionMode() error = %v, want ErrModeSwitchNotSupported", err)
	}
	if err := reg.RespondPermission(runID, req.PermissionRequestID, "decline"); err != nil {
		t.Fatalf("RespondPermission() error = %v", err)
	}
	waitForStatus(t, reg, runID, StatusDone, 5*time.Second)
}

// TestRegistry_PermissionRequest_TimesOutAutoResolvesToDenyDistinguishableFromHuman
// proves task-permission-ux.md Item 2 end to end: a pending permission
// request nobody answers auto-resolves to deny once
// Registry.SetPermissionTimeout's window elapses (shrunk here to something
// a test can actually wait out), the run reaches a terminal state well
// within a couple of seconds rather than hanging until the real 5-minute
// default, a late RespondPermission on the now-abandoned request is a clear
// error (same as a request abandoned by Stop), and the recorded
// EventTypePermissionResolved is tagged PermissionResolvedByTimeout -- not
// PermissionResolvedByHuman -- so the timeline can tell the two apart.
func TestRegistry_PermissionRequest_TimesOutAutoResolvesToDenyDistinguishableFromHuman(t *testing.T) {
	t.Parallel()
	wm, st := newTestWorkspaceManager(t)
	task := newTestTask(t, wm, "permission")
	runner := newTestRunner(wm)
	reg := newTestRegistry(t, st)
	reg.SetPermissionTimeout(50 * time.Millisecond)
	reg.SetHoldOnAskTimeout(false)

	runID, err := reg.Start(context.Background(), wm, runner, task.ID, 0, taskrunner.ProviderGLM, "hi", taskrunner.PermissionSettings{}, "")
	if err != nil {
		t.Fatalf("Start() error = %v", err)
	}

	req := waitForPermissionRequest(t, reg, runID, 5*time.Second)

	// Never call RespondPermission. The run must still reach StatusDone
	// well within 2s -- proving it didn't hang waiting for a human, even
	// though nothing ever answered it.
	status := waitForStatus(t, reg, runID, StatusDone, 2*time.Second)
	if status.StopReason != "end_turn" {
		t.Fatalf("StopReason = %q, want %q", status.StopReason, "end_turn")
	}

	if err := reg.RespondPermission(runID, req.PermissionRequestID, "allow-1"); err == nil {
		t.Fatal("RespondPermission() on a request already auto-resolved by timeout: error = nil, want a clear error")
	}

	hist, _, err := reg.History(runID)
	if err != nil {
		t.Fatalf("History() error = %v", err)
	}
	var resolved *taskrunner.Event
	for i := range hist {
		if hist[i].Type == taskrunner.EventTypePermissionResolved {
			resolved = &hist[i]
		}
	}
	if resolved == nil {
		t.Fatal("no EventTypePermissionResolved recorded")
	}
	if resolved.PermissionOptionID != "deny-1" {
		t.Fatalf("timed-out resolution optionId = %q, want %q -- a timeout must never auto-allow", resolved.PermissionOptionID, "deny-1")
	}
	if resolved.PermissionResolution != taskrunner.PermissionResolvedByTimeout {
		t.Fatalf("PermissionResolution = %q, want %q -- must be distinguishable from a human answering", resolved.PermissionResolution, taskrunner.PermissionResolvedByTimeout)
	}
}

// TestRegistry_PermissionRequest_ProviderCtxCancelledRecordsDistinguishableEvent
// models claude-native's real failure mode (see
// (removed 2026-12-09, see git history)): the
// provider's own per-request ctx -- not d.r.ctx (a run-level Stop) and not
// the timeout timer -- gets cancelled out from under runPermissionDecider
// .Decide while it's still blocked waiting, exactly as happens when the
// real `claude` CLI subprocess's own internal auto-deny fallback fires and
// sends a control_cancel_request for the still-pending request. This is a
// direct unit test against the decider itself: it builds and registers a
// *run by hand and calls Decide with a context it controls, rather than
// driving a whole run end to end, since nothing about this race depends on
// a real provider actually being connected.
func TestRegistry_PermissionRequest_ProviderCtxCancelledRecordsDistinguishableEvent(t *testing.T) {
	t.Parallel()
	wm, st := newTestWorkspaceManager(t)
	task := newTestTask(t, wm, "")
	reg := newTestRegistry(t, st)

	runID, err := newRunID()
	if err != nil {
		t.Fatalf("newRunID() error = %v", err)
	}
	runCtx, runCancel := context.WithCancel(context.Background())
	defer runCancel()
	r := &run{
		id:                 runID,
		taskID:             task.ID,
		provider:           taskrunner.ProviderClaudeNative,
		prompt:             "hi",
		startedAt:          time.Now(),
		ctx:                runCtx,
		cancel:             runCancel,
		closedCh:           make(chan struct{}),
		status:             StatusRunning,
		subscribers:        make(map[int]*subQueue),
		pendingPermissions: make(map[string]*pendingPermission),
	}
	reg.mu.Lock()
	reg.runs[runID] = r
	reg.mu.Unlock()
	// A hand-built run has no driving goroutine to finish it, so the
	// registry's drain (newTestRegistry's cleanup) would wait on its closedCh
	// forever; retire it by hand first.
	t.Cleanup(func() {
		r.mu.Lock()
		r.status = StatusDone
		r.mu.Unlock()
		close(r.closedCh)
	})

	decider := runPermissionDecider{reg: reg, r: r}
	providerCtx, providerCancel := context.WithCancel(context.Background())

	done := make(chan error, 1)
	go func() {
		_, err := decider.Decide(providerCtx, "Run a risky command", []taskrunner.PermissionOption{
			{ID: "allow-1", Label: "Allow", Kind: "allow_once"},
			{ID: "deny-1", Label: "Deny", Kind: "reject_once"},
		})
		done <- err
	}()

	// Wait until the request is genuinely pending (recorded, blocked in
	// Decide's select) before cancelling, so this actually exercises the
	// race rather than a ctx cancelled before Decide ever got there.
	req := waitForPermissionRequest(t, reg, runID, 5*time.Second)
	providerCancel()

	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("Decide() error = %v, want context.Canceled", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Decide() did not return after its own ctx was cancelled")
	}

	hist, _, err := reg.History(runID)
	if err != nil {
		t.Fatalf("History() error = %v", err)
	}
	var resolved *taskrunner.Event
	for i := range hist {
		if hist[i].Type == taskrunner.EventTypePermissionResolved {
			resolved = &hist[i]
		}
	}
	if resolved == nil {
		t.Fatal("no EventTypePermissionResolved recorded after the provider's own ctx was cancelled")
	}
	if resolved.PermissionRequestID != req.PermissionRequestID {
		t.Fatalf("resolved event's PermissionRequestID = %q, want %q", resolved.PermissionRequestID, req.PermissionRequestID)
	}
	if resolved.PermissionResolution != taskrunner.PermissionResolvedByProviderCancellation {
		t.Fatalf("PermissionResolution = %q, want %q -- must be distinguishable from human/auto_safe/timeout", resolved.PermissionResolution, taskrunner.PermissionResolvedByProviderCancellation)
	}
	if resolved.PermissionOptionID != "" {
		t.Fatalf("PermissionOptionID = %q, want empty -- no option was actually chosen, the request was just cancelled out from under the decider", resolved.PermissionOptionID)
	}

	// Answering the now-abandoned request must be a clear error, not a
	// silent success into a channel nobody will ever read again -- same
	// abandon() contract the timeout and Stop branches already have.
	if err := reg.RespondPermission(runID, req.PermissionRequestID, "allow-1"); err == nil {
		t.Fatal("RespondPermission() on a request abandoned by provider ctx cancellation: error = nil, want a clear error")
	}
}

// TestRegistry_RespondPermission_DoubleAnswer_SecondCallIsAClearError proves
// answering the same request id twice is a clear, distinct error on the
// second call -- not a panic, not a silent no-op, and not delivered to a
// decider that already moved on.
func TestRegistry_RespondPermission_DoubleAnswer_SecondCallIsAClearError(t *testing.T) {
	t.Parallel()
	wm, st := newTestWorkspaceManager(t)
	task := newTestTask(t, wm, "permission")
	runner := newTestRunner(wm)
	reg := newTestRegistry(t, st)

	runID, err := reg.Start(context.Background(), wm, runner, task.ID, 0, taskrunner.ProviderGLM, "hi", taskrunner.PermissionSettings{}, "")
	if err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	req := waitForPermissionRequest(t, reg, runID, 5*time.Second)

	if err := reg.RespondPermission(runID, req.PermissionRequestID, "allow-1"); err != nil {
		t.Fatalf("first RespondPermission() error = %v, want nil", err)
	}
	if err := reg.RespondPermission(runID, req.PermissionRequestID, "deny-1"); err == nil {
		t.Fatal("second RespondPermission() for the same request id: error = nil, want a clear error")
	}

	// The run must still have honored only the first answer.
	waitForStatus(t, reg, runID, StatusDone, 5*time.Second)
	hist, _, err := reg.History(runID)
	if err != nil {
		t.Fatalf("History() error = %v", err)
	}
	for _, e := range hist {
		if e.Type == taskrunner.EventTypeText && e.Text == "chose:deny-1" {
			t.Fatalf("run reflects the second (rejected) answer, want only the first: %+v", hist)
		}
	}
}

// TestRegistry_RespondPermission_UnknownRequestID_IsAClearError proves
// answering a request id the Registry never issued (for this run, or at
// all) is a clear error, not a panic or silent no-op.
func TestRegistry_RespondPermission_UnknownRequestID_IsAClearError(t *testing.T) {
	t.Parallel()
	wm, st := newTestWorkspaceManager(t)
	task := newTestTask(t, wm, "permission")
	runner := newTestRunner(wm)
	reg := newTestRegistry(t, st)

	runID, err := reg.Start(context.Background(), wm, runner, task.ID, 0, taskrunner.ProviderGLM, "hi", taskrunner.PermissionSettings{}, "")
	if err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	waitForPermissionRequest(t, reg, runID, 5*time.Second)

	if err := reg.RespondPermission(runID, "no-such-request", "allow-1"); err == nil {
		t.Fatal("RespondPermission() with an unknown request id: error = nil, want a clear error")
	}

	// Clean up: the run is still blocked on the real pending request.
	if err := reg.Stop(runID); err != nil {
		t.Fatalf("Stop() error = %v", err)
	}
}

// TestRegistry_RespondPermission_UnknownRun_ReturnsErrNotFound proves
// RespondPermission on a run ID the Registry has never heard of behaves
// like Stop/History/Subscribe on an unknown ID: ErrNotFound, not a panic.
func TestRegistry_RespondPermission_UnknownRun_ReturnsErrNotFound(t *testing.T) {
	t.Parallel()
	reg := newTestRegistry(t, newTestStore(t))
	if err := reg.RespondPermission("no-such-run", "req-1", "allow-1"); err != ErrNotFound {
		t.Fatalf("RespondPermission() error = %v, want ErrNotFound", err)
	}
}

// TestRegistry_Stop_WhilePermissionPending_Unblocks proves stopping a run
// while a permission request is still pending actually unblocks the
// provider's blocked Decide call (rather than hanging forever) and leaves
// no goroutine behind -- ACP's own session/request_permission dispatch
// runs with context.Background(), not anything derived from the run's own
// ctx, so this only passes if runPermissionDecider's extra select on the
// run's own ctx (see registry.go) is actually wired up.
func TestRegistry_Stop_WhilePermissionPending_Unblocks(t *testing.T) {
	t.Parallel()
	wm, st := newTestWorkspaceManager(t)
	task := newTestTask(t, wm, "permission")
	runner := newTestRunner(wm)
	reg := newTestRegistry(t, st)

	// Let the runtime settle from whatever earlier parallel subtests /
	// prior GC activity are still winding down, then take a goroutine-count
	// baseline immediately before starting the run under test.
	runtime.GC()
	time.Sleep(20 * time.Millisecond)
	baseline := runtime.NumGoroutine()

	runID, err := reg.Start(context.Background(), wm, runner, task.ID, 0, taskrunner.ProviderGLM, "hi", taskrunner.PermissionSettings{}, "")
	if err != nil {
		t.Fatalf("Start() error = %v", err)
	}

	req := waitForPermissionRequest(t, reg, runID, 5*time.Second)
	if req.PermissionRequestID == "" {
		t.Fatal("PermissionRequestID is empty")
	}

	start := time.Now()
	if err := reg.Stop(runID); err != nil {
		t.Fatalf("Stop() error = %v", err)
	}
	status := waitForStatus(t, reg, runID, StatusStopped, 5*time.Second)
	if elapsed := time.Since(start); elapsed > 5*time.Second {
		t.Fatalf("Stop() took %s to unblock the pending permission request, want promptly", elapsed)
	}
	if status.FinishedAt == nil {
		t.Fatal("FinishedAt is nil, want set once stopped")
	}

	// Answering the now-abandoned request must be a clear error, not a
	// silent success into a channel nobody will ever read again.
	if err := reg.RespondPermission(runID, req.PermissionRequestID, "allow-1"); err == nil {
		t.Fatal("RespondPermission() on a request abandoned by Stop: error = nil, want a clear error")
	}

	// Goroutine-leak check: poll for the count to settle back down near
	// baseline instead of asserting immediately, since the decider
	// goroutine (and the subprocess's own Close/Wait) unblock asynchronously
	// relative to Stop() returning.
	deadline := time.Now().Add(5 * time.Second)
	for {
		runtime.GC()
		time.Sleep(20 * time.Millisecond)
		current := runtime.NumGoroutine()
		if current <= baseline+2 { // small slack for unrelated background goroutines
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("goroutine count did not settle back to baseline after Stop(): baseline=%d current=%d", baseline, current)
		}
	}
}

// TestRegistry_CloseAll_StopsEveryRunningRunAndWaitsForThem proves CloseAll
// (used at daemon shutdown -- see internal/server.Server.Close) actually
// terminates every still-running run.start-originated Run, not just asks
// them to stop: it must return only once each one's subprocess has really
// exited (StatusStopped, not still StatusRunning) -- the same "gone, not
// just asked to go" guarantee internal/terminal.Registry.CloseAll already
// gives its own callers, proven here for internal/runs the same way.
func TestRegistry_CloseAll_StopsEveryRunningRunAndWaitsForThem(t *testing.T) {
	t.Parallel()
	wm, st := newTestWorkspaceManager(t)
	runner := newTestRunner(wm)
	reg := newTestRegistry(t, st)

	const n = 3
	runIDs := make([]string, n)
	for i := 0; i < n; i++ {
		task := newTestTask(t, wm, "hang")
		runID, err := reg.Start(context.Background(), wm, runner, task.ID, 0, taskrunner.ProviderGLM, "hi", taskrunner.PermissionSettings{}, "")
		if err != nil {
			t.Fatalf("Start() error = %v", err)
		}
		runIDs[i] = runID
	}

	for _, id := range runIDs {
		waitForHistoryLen(t, reg, id, 1, 5*time.Second) // confirm each turn is genuinely under way, not just registered
	}

	start := time.Now()
	reg.CloseAll()
	elapsed := time.Since(start)
	if elapsed > 5*time.Second {
		t.Fatalf("CloseAll() took %s to stop %d runs, want promptly", elapsed, n)
	}

	for _, id := range runIDs {
		_, status, err := reg.History(id)
		if err != nil {
			t.Fatalf("History(%q) error = %v", id, err)
		}
		if status.Status != StatusStopped {
			t.Fatalf("run %q status after CloseAll() = %q, want %q (CloseAll must wait for the subprocess to actually exit, not just signal it)", id, status.Status, StatusStopped)
		}
		if status.FinishedAt == nil {
			t.Fatalf("run %q FinishedAt is nil after CloseAll(), want set", id)
		}
	}
}

// TestRegistry_CloseAll_NoRunningRuns_ReturnsImmediately proves CloseAll is
// a cheap no-op when there's nothing to stop -- it must not block on
// already-finished or never-started runs.
func TestRegistry_CloseAll_NoRunningRuns_ReturnsImmediately(t *testing.T) {
	t.Parallel()
	wm, st := newTestWorkspaceManager(t)
	runner := newTestRunner(wm)
	reg := newTestRegistry(t, st)

	task := newTestTask(t, wm, "")
	runID, err := reg.Start(context.Background(), wm, runner, task.ID, 0, taskrunner.ProviderGLM, "hi", taskrunner.PermissionSettings{}, "")
	if err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	waitForStatus(t, reg, runID, StatusDone, 5*time.Second)

	start := time.Now()
	reg.CloseAll()
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Fatalf("CloseAll() with no running runs took %s, want near-instant", elapsed)
	}

	_, status, err := reg.History(runID)
	if err != nil {
		t.Fatalf("History() error = %v", err)
	}
	if status.Status != StatusDone {
		t.Fatalf("already-finished run's status changed by CloseAll(): %q, want still %q", status.Status, StatusDone)
	}
}

// TestRegistry_Start_PersistsRunRowImmediately proves a run's row is
// queryable directly via the store as soon as Start returns -- before the
// turn does anything -- so a run recorded as started is durable even if the
// daemon dies immediately after.
func TestRegistry_Start_PersistsRunRowImmediately(t *testing.T) {
	t.Parallel()
	wm, st := newTestWorkspaceManager(t)
	task := newTestTask(t, wm, "hang")
	runner := newTestRunner(wm)
	reg := newTestRegistry(t, st)

	runID, err := reg.Start(context.Background(), wm, runner, task.ID, 0, taskrunner.ProviderGLM, "hi", taskrunner.PermissionSettings{}, "")
	if err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	t.Cleanup(func() { _ = reg.Stop(runID) })

	row, err := st.GetRun(runID)
	if err != nil {
		t.Fatalf("store.GetRun(%q) error = %v", runID, err)
	}
	if row.TaskID != task.ID || row.Provider != string(taskrunner.ProviderGLM) || row.Prompt != "hi" {
		t.Fatalf("persisted run row = %+v", row)
	}
	if row.Status != string(StatusRunning) {
		t.Fatalf("persisted run row Status = %q, want %q", row.Status, StatusRunning)
	}
}

// TestRegistry_Record_PersistsEventsInOrder proves every event a run emits
// is persisted, in the same order Registry.History reports them, readable
// directly via the store (not just through the Registry's in-memory view).
func TestRegistry_Record_PersistsEventsInOrder(t *testing.T) {
	t.Parallel()
	wm, st := newTestWorkspaceManager(t)
	task := newTestTask(t, wm, "")
	runner := newTestRunner(wm)
	reg := newTestRegistry(t, st)

	runID, err := reg.Start(context.Background(), wm, runner, task.ID, 0, taskrunner.ProviderGLM, "hi", taskrunner.PermissionSettings{}, "")
	if err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	waitForStatus(t, reg, runID, StatusDone, 5*time.Second)

	memHist, _, err := reg.History(runID)
	if err != nil {
		t.Fatalf("History() error = %v", err)
	}
	if len(memHist) == 0 {
		t.Fatal("History() returned no events, nothing to compare persistence against")
	}

	persisted, err := st.ListRunEvents(runID)
	if err != nil {
		t.Fatalf("store.ListRunEvents() error = %v", err)
	}
	// Consecutive text/thinking chunks are persisted as one row (persistbuf.go):
	// compare the content, in order, not the row count; seq only has to increase.
	var decodedRows []Event
	last := int64(-1)
	for i, pe := range persisted {
		if pe.Seq <= last {
			t.Fatalf("persisted event %d Seq = %d, not after %d", i, pe.Seq, last)
		}
		last = pe.Seq
		decoded, err := decodeEvent(pe.EventData)
		if err != nil {
			t.Fatalf("decodeEvent(%d) error = %v", i, err)
		}
		decodedRows = append(decodedRows, decoded)
	}
	if got, want := canon(t, decodedRows), canon(t, memHist); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("persisted events = %v, want content matching in-memory History %v", got, want)
	}
}

// TestRegistry_ToolCallEvents_RoundTripAcrossStoreReopen proves the new
// structured event types ((removed 2026-12-09, see git history)) --
// EventTypeThinking, EventTypeUserMessage, and EventTypeToolCall with its
// tool-identity/input/status/result fields -- survive exactly like the
// pre-existing event types already did: a rehydrated Registry built
// against the same store (simulating a daemon restart, same pattern as
// TestRegistry_RestartSimulation_HistorySurvivesAcrossRegistries) sees the
// identical history a fresh run produced. Also covers EventTypeRaw
// ((removed 2026-12-09, see git history)), produced by
// the fakeagent's "structured" scenario sending a "plan" update.
func TestRegistry_ToolCallEvents_RoundTripAcrossStoreReopen(t *testing.T) {
	t.Parallel()
	wm, st := newTestWorkspaceManager(t)
	task := newTestTask(t, wm, "structured")
	runner := newTestRunner(wm)
	reg1 := newTestRegistry(t, st)

	runID, err := reg1.Start(context.Background(), wm, runner, task.ID, 0, taskrunner.ProviderGLM, "hi", taskrunner.PermissionSettings{}, "")
	if err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	waitForStatus(t, reg1, runID, StatusDone, 5*time.Second)

	wantHist, _, err := reg1.History(runID)
	if err != nil {
		t.Fatalf("History() on reg1 error = %v", err)
	}

	var wantToolCalls, wantRaw int
	for _, e := range wantHist {
		if e.Type == taskrunner.EventTypeToolCall {
			wantToolCalls++
		}
		if e.Type == taskrunner.EventTypeRaw {
			wantRaw++
		}
	}
	if wantToolCalls == 0 {
		t.Fatal("in-memory history has no tool-call events, nothing to prove round-trips")
	}
	if wantRaw == 0 {
		t.Fatal("in-memory history has no raw events, nothing to prove round-trips")
	}

	reg2 := newTestRegistry(t, st)
	gotHist, _, err := reg2.History(runID)
	if err != nil {
		t.Fatalf("History() on reg2 (rehydrated) error = %v", err)
	}
	// The finished run is stored coalesced and in skeleton form (persistbuf.go,
	// skeleton.go): same content and tool events, thinking text not kept.
	if got, want := canonSkel(t, gotHist), canonSkel(t, wantHist); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("rehydrated History = %v, want %v", got, want)
	}
	for _, g := range gotHist {
		if g.Type == taskrunner.EventTypeToolCall && g.ToolName == "" && g.ToolCallID == "" {
			t.Fatalf("a rehydrated tool call lost its identity: %+v", g)
		}
	}
}

// TestRegistry_Finish_PersistsTerminalStatus proves both a normal
// completion and a deliberate Stop persist their terminal status/
// finished_at/stop_reason, not just the in-memory RunStatus.
func TestRegistry_Finish_PersistsTerminalStatus(t *testing.T) {
	t.Parallel()

	t.Run("done", func(t *testing.T) {
		t.Parallel()
		wm, st := newTestWorkspaceManager(t)
		task := newTestTask(t, wm, "")
		runner := newTestRunner(wm)
		reg := newTestRegistry(t, st)

		runID, err := reg.Start(context.Background(), wm, runner, task.ID, 0, taskrunner.ProviderGLM, "hi", taskrunner.PermissionSettings{}, "")
		if err != nil {
			t.Fatalf("Start() error = %v", err)
		}
		waitForStatus(t, reg, runID, StatusDone, 5*time.Second)

		row, err := st.GetRun(runID)
		if err != nil {
			t.Fatalf("store.GetRun() error = %v", err)
		}
		if row.Status != string(StatusDone) {
			t.Fatalf("persisted Status = %q, want %q", row.Status, StatusDone)
		}
		if row.FinishedAt == nil {
			t.Fatal("persisted FinishedAt is nil, want set")
		}
		if row.StopReason == "" {
			t.Fatal("persisted StopReason is empty, want set")
		}
	})

	t.Run("stopped", func(t *testing.T) {
		t.Parallel()
		wm, st := newTestWorkspaceManager(t)
		task := newTestTask(t, wm, "hang")
		runner := newTestRunner(wm)
		reg := newTestRegistry(t, st)

		runID, err := reg.Start(context.Background(), wm, runner, task.ID, 0, taskrunner.ProviderGLM, "hi", taskrunner.PermissionSettings{}, "")
		if err != nil {
			t.Fatalf("Start() error = %v", err)
		}
		waitForHistoryLen(t, reg, runID, 1, 5*time.Second)
		if err := reg.Stop(runID); err != nil {
			t.Fatalf("Stop() error = %v", err)
		}
		waitForStatus(t, reg, runID, StatusStopped, 5*time.Second)

		row, err := st.GetRun(runID)
		if err != nil {
			t.Fatalf("store.GetRun() error = %v", err)
		}
		if row.Status != string(StatusStopped) {
			t.Fatalf("persisted Status = %q, want %q", row.Status, StatusStopped)
		}
		if row.FinishedAt == nil {
			t.Fatal("persisted FinishedAt is nil, want set")
		}
	})
}

// TestRegistry_RestartSimulation_HistorySurvivesAcrossRegistries proves the
// whole point of this persistence layer: a run driven to completion by one
// Registry is fully visible (List + History, identical content) from a
// brand-new Registry built later against the same store -- simulating a
// daemon restart, since a fresh process only ever constructs a fresh
// Registry.
func TestRegistry_RestartSimulation_HistorySurvivesAcrossRegistries(t *testing.T) {
	t.Parallel()
	wm, st := newTestWorkspaceManager(t)
	task := newTestTask(t, wm, "")
	runner := newTestRunner(wm)
	reg1 := newTestRegistry(t, st)

	runID, err := reg1.Start(context.Background(), wm, runner, task.ID, 0, taskrunner.ProviderGLM, "hi", taskrunner.PermissionSettings{}, "")
	if err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	waitForStatus(t, reg1, runID, StatusDone, 5*time.Second)
	wantHist, wantStatus, err := reg1.History(runID)
	if err != nil {
		t.Fatalf("History() on reg1 error = %v", err)
	}

	// reg1 is simply discarded here (no Close/CloseAll) -- nothing about
	// Registry itself is persistent; only what went through st is.
	reg2 := newTestRegistry(t, st)

	gotHist, gotStatus, err := reg2.History(runID)
	if err != nil {
		t.Fatalf("History() on reg2 (rehydrated) error = %v", err)
	}
	if gotStatus.Status != wantStatus.Status || gotStatus.TaskID != wantStatus.TaskID || gotStatus.Provider != wantStatus.Provider {
		t.Fatalf("rehydrated RunStatus = %+v, want %+v", gotStatus, wantStatus)
	}
	// Persisted chunk rows are coalesced (persistbuf.go): same content, fewer events.
	if got, want := canon(t, gotHist), canon(t, wantHist); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("rehydrated History = %v, want content of %v", got, want)
	}

	summaries := reg2.List(0)
	found := false
	for _, s := range summaries {
		if s.ID == runID {
			found = true
		}
	}
	if !found {
		t.Fatalf("List() on rehydrated Registry = %+v, want it to include run %q", summaries, runID)
	}

	// A rehydrated run behaves like any other finished run: Subscribe
	// immediately backfills and closes.
	events, unsubscribe, err := reg2.Subscribe(runID)
	if err != nil {
		t.Fatalf("Subscribe() on rehydrated run error = %v", err)
	}
	defer unsubscribe()
	var delivered []Event
	for e := range events {
		delivered = append(delivered, e)
	}
	if len(delivered) != len(gotHist) {
		t.Fatalf("Subscribe() on rehydrated run delivered %d events, want %d (its History)", len(delivered), len(gotHist))
	}
}

// TestRegistry_InterruptedReconciliation_MarksStaleRunningRunsInterrupted
// proves a run left at status "running" in the store (simulating a daemon
// crash -- no CloseAll, no graceful Stop) comes back as StatusInterrupted,
// not StatusRunning, the next time a Registry is built against that store.
func TestRegistry_InterruptedReconciliation_MarksStaleRunningRunsInterrupted(t *testing.T) {
	t.Parallel()
	wm, st := newTestWorkspaceManager(t)
	task := newTestTask(t, wm, "hang")
	runner := newTestRunner(wm)
	reg1 := newTestRegistry(t, st)

	runID, err := reg1.Start(context.Background(), wm, runner, task.ID, 0, taskrunner.ProviderGLM, "hi", taskrunner.PermissionSettings{}, "")
	if err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	waitForHistoryLen(t, reg1, runID, 1, 5*time.Second)

	// Simulate a crash: reg1 (and its live subprocess) is abandoned without
	// Stop/CloseAll ever running, so the persisted row is left "running".
	// Kill the actual fakeagent subprocess directly so it doesn't linger
	// past the test.
	t.Cleanup(func() { _ = reg1.Stop(runID) })

	row, err := st.GetRun(runID)
	if err != nil {
		t.Fatalf("store.GetRun() before reconciliation error = %v", err)
	}
	if row.Status != string(StatusRunning) {
		t.Fatalf("precondition: persisted Status = %q, want %q", row.Status, StatusRunning)
	}

	reg2 := newTestRegistry(t, st)

	_, status, err := reg2.History(runID)
	if err != nil {
		t.Fatalf("History() on reg2 error = %v", err)
	}
	if status.Status != StatusInterrupted {
		t.Fatalf("rehydrated Status = %q, want %q", status.Status, StatusInterrupted)
	}

	reconciled, err := st.GetRun(runID)
	if err != nil {
		t.Fatalf("store.GetRun() after reconciliation error = %v", err)
	}
	if reconciled.Status != string(StatusInterrupted) {
		t.Fatalf("persisted Status after reconciliation = %q, want %q", reconciled.Status, StatusInterrupted)
	}
}

// TestRegistry_Start_UndiscoveredDefaultLeavesAgentMode is the regression
// test for the first ACP run after a daemon start: with the agent's modes
// not discovered yet, the fallback DefaultMode "default" must mean "leave
// the agent in its own start mode" -- not session/set_mode("default"),
// which an agent without such a mode (here ask/code) rejects, failing the
// run -- and the run must then report the agent's actual current mode.
func TestRegistry_Start_UndiscoveredDefaultLeavesAgentMode(t *testing.T) {
	t.Parallel()
	for _, perm := range []taskrunner.PermissionSettings{{}, {Mode: taskrunner.ACPModeDefault}} {
		wm, st := newTestWorkspaceManager(t)
		task := newTestTask(t, wm, "")
		reg := newTestRegistry(t, st)
		runner := taskrunner.New(wm, taskrunner.WithACPCommand(taskrunner.ProviderGLM, []string{fakeACPAgentPath, "modes:nodefault"}))

		runID, err := reg.Start(context.Background(), wm, runner, task.ID, 0, taskrunner.ProviderGLM, "hi", perm, "")
		if err != nil {
			t.Fatalf("Start(%+v) error = %v", perm, err)
		}
		status := waitForTerminal(t, reg, runID)
		if status.Status != StatusDone {
			t.Fatalf("Start(%+v) run = %s (%s), want done", perm, status.Status, status.Err)
		}
		if status.PermissionMode != "ask" {
			t.Fatalf("Start(%+v) PermissionMode = %q, want the agent's own current mode %q", perm, status.PermissionMode, "ask")
		}
		if _, err := os.Stat(filepath.Join(*task.WorktreePath, "session-mode")); err == nil {
			t.Fatalf("Start(%+v) sent a mode switch; want the agent left alone", perm)
		}
	}
}

func waitForTerminal(t *testing.T, reg *Registry, runID string) RunStatus {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		_, status, err := reg.History(runID)
		if err != nil {
			t.Fatalf("History(%q) error = %v", runID, err)
		}
		if status.Status != StatusRunning {
			return status
		}
		if time.Now().After(deadline) {
			t.Fatalf("run %q still running", runID)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// TestRegistry_SetPermissionMode_ConcurrentSwitchesStayConsistent proves
// SetPermissionMode is serialized per run: after concurrent switches,
// the mode RunStatus reports is the one the agent received last.
func TestRegistry_SetPermissionMode_ConcurrentSwitchesStayConsistent(t *testing.T) {
	t.Parallel()
	wm, st := newTestWorkspaceManager(t)
	task := newTestTask(t, wm, "permission")
	reg := newTestRegistry(t, st)
	runner := taskrunner.New(wm, taskrunner.WithACPCommand(taskrunner.ProviderGLM, []string{fakeACPAgentPath, "modes:session"}))

	runID, err := reg.Start(context.Background(), wm, runner, task.ID, 0, taskrunner.ProviderGLM, "hi", taskrunner.PermissionSettings{}, "")
	if err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	req := waitForPermissionRequest(t, reg, runID, 5*time.Second)

	modes := []string{"accept_edits", "bypass_permissions", "default", "accept_edits", "bypass_permissions", "default"}
	done := make(chan error, len(modes))
	for _, m := range modes {
		go func(m string) { done <- reg.SetPermissionMode(context.Background(), runID, m) }(m)
	}
	for range modes {
		if err := <-done; err != nil {
			t.Fatalf("SetPermissionMode() error = %v", err)
		}
	}
	_, status, _ := reg.History(runID)
	data, _ := os.ReadFile(filepath.Join(*task.WorktreePath, "session-mode"))
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	last := strings.TrimPrefix(lines[len(lines)-1], "set_mode:")
	if status.PermissionMode != last {
		t.Fatalf("RunStatus.PermissionMode = %q but the agent's last switch was %q (log %q)", status.PermissionMode, last, data)
	}
	if err := reg.RespondPermission(runID, req.PermissionRequestID, "allow-1"); err != nil {
		t.Fatalf("RespondPermission() error = %v", err)
	}
	waitForStatus(t, reg, runID, StatusDone, 5*time.Second)
}

// runUnderTest fetches a running run's *run for tests that drive
// applyReportedMode directly.
func runUnderTest(t *testing.T, reg *Registry, runID string) *run {
	t.Helper()
	reg.mu.Lock()
	r := reg.runs[runID]
	reg.mu.Unlock()
	if r == nil {
		t.Fatalf("run %q not found in registry", runID)
	}
	return r
}

// TestRegistry_ApplyReportedMode_InitialAfterLiveSwitchIsDropped is the
// stale-start-report race: once a live switch to B has begun, a start-mode
// report for A (Initial=true, still in flight from run startup) must be
// dropped rather than reverting both the run's recorded mode and its store
// row to A while the agent is in B.
func TestRegistry_ApplyReportedMode_InitialAfterLiveSwitchIsDropped(t *testing.T) {
	t.Parallel()
	wm, st := newTestWorkspaceManager(t)
	task := newTestTask(t, wm, "permission")
	reg := newTestRegistry(t, st)
	runner := taskrunner.New(wm, taskrunner.WithACPCommand(taskrunner.ProviderGLM, []string{fakeACPAgentPath, "modes:session"}))

	runID, err := reg.Start(context.Background(), wm, runner, task.ID, 0, taskrunner.ProviderGLM, "hi", taskrunner.PermissionSettings{}, "")
	if err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	req := waitForPermissionRequest(t, reg, runID, 5*time.Second)

	if err := reg.SetPermissionMode(context.Background(), runID, "accept_edits"); err != nil {
		t.Fatalf("SetPermissionMode() error = %v", err)
	}

	r := runUnderTest(t, reg, runID)
	reg.applyReportedMode(r, "default", true)

	_, status, err := reg.History(runID)
	if err != nil {
		t.Fatalf("History() error = %v", err)
	}
	if status.PermissionMode != "accept_edits" {
		t.Fatalf("PermissionMode = %q after a stale Initial report, want accept_edits", status.PermissionMode)
	}
	row, err := st.GetRun(runID)
	if err != nil {
		t.Fatalf("GetRun() error = %v", err)
	}
	if row.PermissionMode != "accept_edits" {
		t.Fatalf("stored PermissionMode = %q after a stale Initial report, want accept_edits", row.PermissionMode)
	}

	if err := reg.RespondPermission(runID, req.PermissionRequestID, "allow-1"); err != nil {
		t.Fatalf("RespondPermission() error = %v", err)
	}
	waitForStatus(t, reg, runID, StatusDone, 5*time.Second)
}

// TestRegistry_ApplyReportedMode_InitialWithoutSwitchIsApplied proves the
// guard only kicks in after a live switch: with no switch begun, a start
// mode report (Initial=true) is still applied, so a run that left the agent
// in its own start mode records which one that is.
func TestRegistry_ApplyReportedMode_InitialWithoutSwitchIsApplied(t *testing.T) {
	t.Parallel()
	wm, st := newTestWorkspaceManager(t)
	task := newTestTask(t, wm, "permission")
	reg := newTestRegistry(t, st)
	runner := taskrunner.New(wm, taskrunner.WithACPCommand(taskrunner.ProviderGLM, []string{fakeACPAgentPath, "modes:session"}))

	runID, err := reg.Start(context.Background(), wm, runner, task.ID, 0, taskrunner.ProviderGLM, "hi", taskrunner.PermissionSettings{}, "")
	if err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	req := waitForPermissionRequest(t, reg, runID, 5*time.Second)

	r := runUnderTest(t, reg, runID)
	reg.applyReportedMode(r, "accept_edits", true)

	_, status, err := reg.History(runID)
	if err != nil {
		t.Fatalf("History() error = %v", err)
	}
	if status.PermissionMode != "accept_edits" {
		t.Fatalf("PermissionMode = %q after an Initial report, want accept_edits", status.PermissionMode)
	}
	row, err := st.GetRun(runID)
	if err != nil {
		t.Fatalf("GetRun() error = %v", err)
	}
	if row.PermissionMode != "accept_edits" {
		t.Fatalf("stored PermissionMode = %q after an Initial report, want accept_edits", row.PermissionMode)
	}

	if err := reg.RespondPermission(runID, req.PermissionRequestID, "allow-1"); err != nil {
		t.Fatalf("RespondPermission() error = %v", err)
	}
	waitForStatus(t, reg, runID, StatusDone, 5*time.Second)
}

// TestRegistry_ApplyReportedMode_NonInitialAfterSwitchIsApplied proves the
// guard never eats agent-driven reports (current_mode_update,
// Initial=false): even after a live switch, the agent reporting its own
// later switch still wins.
func TestRegistry_ApplyReportedMode_NonInitialAfterSwitchIsApplied(t *testing.T) {
	t.Parallel()
	wm, st := newTestWorkspaceManager(t)
	task := newTestTask(t, wm, "permission")
	reg := newTestRegistry(t, st)
	runner := taskrunner.New(wm, taskrunner.WithACPCommand(taskrunner.ProviderGLM, []string{fakeACPAgentPath, "modes:session"}))

	runID, err := reg.Start(context.Background(), wm, runner, task.ID, 0, taskrunner.ProviderGLM, "hi", taskrunner.PermissionSettings{}, "")
	if err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	req := waitForPermissionRequest(t, reg, runID, 5*time.Second)

	if err := reg.SetPermissionMode(context.Background(), runID, "accept_edits"); err != nil {
		t.Fatalf("SetPermissionMode() error = %v", err)
	}

	r := runUnderTest(t, reg, runID)
	reg.applyReportedMode(r, "default", false)

	_, status, err := reg.History(runID)
	if err != nil {
		t.Fatalf("History() error = %v", err)
	}
	if status.PermissionMode != "default" {
		t.Fatalf("PermissionMode = %q after a non-initial report, want default", status.PermissionMode)
	}
	row, err := st.GetRun(runID)
	if err != nil {
		t.Fatalf("GetRun() error = %v", err)
	}
	if row.PermissionMode != "default" {
		t.Fatalf("stored PermissionMode = %q after a non-initial report, want default", row.PermissionMode)
	}

	if err := reg.RespondPermission(runID, req.PermissionRequestID, "allow-1"); err != nil {
		t.Fatalf("RespondPermission() error = %v", err)
	}
	waitForStatus(t, reg, runID, StatusDone, 5*time.Second)
}

// TestRegistry_McpServersEventSurvivesRehydrate proves an
// EventTypeMcpServers event (ADR-0018's per-run indicator, M4) survives a
// daemon-restart rehydrate: a Registry rebuilt from the same store sees
// the identical mcp_servers event the live run emitted. The runner is
// wired to a real MCP source with one stdio and one capability-dropped
// http server (the fakeagent advertises stdio only), so the ACP path
// emits the event naturally. Not parallel: it sets FAKEAGENT_MCP_CAPS.
func TestRegistry_McpServersEventSurvivesRehydrate(t *testing.T) {
	t.Setenv("FAKEAGENT_MCP_CAPS", "stdio")
	wm, st := newTestWorkspaceManager(t)
	task := newTestTask(t, wm, "")
	reg := mcpservers.New(st)
	if _, err := reg.Create(store.McpServer{Name: "pw", Transport: "stdio", Command: "go", Enabled: true}); err != nil {
		t.Fatalf("Create(pw): %v", err)
	}
	if _, err := reg.Create(store.McpServer{Name: "remote", Transport: "http", URL: "https://r/mcp", Enabled: true}); err != nil {
		t.Fatalf("Create(remote): %v", err)
	}
	runner := taskrunner.New(wm, taskrunner.WithACPCommand(taskrunner.ProviderGLM, []string{fakeACPAgentPath}), taskrunner.WithMcpServers(reg))
	reg1 := newTestRegistry(t, st)

	runID, err := reg1.Start(context.Background(), wm, runner, task.ID, 0, taskrunner.ProviderGLM, "hi", taskrunner.PermissionSettings{}, "")
	if err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	waitForStatus(t, reg1, runID, StatusDone, 5*time.Second)

	wantHist, _, err := reg1.History(runID)
	if err != nil {
		t.Fatalf("History() on reg1 error = %v", err)
	}
	var wantEvents []taskrunner.Event
	for _, e := range wantHist {
		if e.Type == taskrunner.EventTypeMcpServers {
			wantEvents = append(wantEvents, e)
		}
	}
	if len(wantEvents) != 1 {
		t.Fatalf("live history mcp_servers events = %d, want 1", len(wantEvents))
	}

	reg2 := newTestRegistry(t, st)
	gotHist, _, err := reg2.History(runID)
	if err != nil {
		t.Fatalf("History() on reg2 (rehydrated) error = %v", err)
	}
	var gotEvents []taskrunner.Event
	for _, e := range gotHist {
		if e.Type == taskrunner.EventTypeMcpServers {
			gotEvents = append(gotEvents, e)
		}
	}
	if len(gotEvents) != 1 {
		t.Fatalf("rehydrated history mcp_servers events = %d, want 1", len(gotEvents))
	}
	if !reflect.DeepEqual(gotEvents[0].McpServers, wantEvents[0].McpServers) {
		t.Fatalf("rehydrated McpServers = %+v, want %+v", gotEvents[0].McpServers, wantEvents[0].McpServers)
	}
}

func TestRunsPermissionRequestEventCarriesDetail(t *testing.T) {
	t.Parallel()
	reg, r, _ := startedRun(t, taskrunner.PermissionSettings{AutoAccept: true})
	decider := runPermissionDecider{reg: reg, r: r}
	detail := &taskrunner.PermissionDetail{Kind: "write", Path: "a.txt", NewLines: 7, ReplacesExisting: true, LargeShrink: true}

	if _, err := decider.DecideDetailed(context.Background(), "Write file: a.txt", detail, allowDenyOptions); err != nil {
		t.Fatalf("DecideDetailed() error = %v", err)
	}
	r.mu.Lock()
	hist := append([]taskrunner.Event(nil), r.history...)
	r.mu.Unlock()
	var req *taskrunner.Event
	for i := range hist {
		if hist[i].Type == taskrunner.EventTypePermissionRequest {
			req = &hist[i]
		}
	}
	if req == nil || req.PermissionDetail == nil || !req.PermissionDetail.ReplacesExisting {
		t.Fatalf("permission_request = %+v, want detail recorded", req)
	}

	data, err := encodeEvent(*req)
	if err != nil {
		t.Fatal(err)
	}
	back, err := decodeEvent(data)
	if err != nil {
		t.Fatal(err)
	}
	if back.PermissionDetail == nil || !reflect.DeepEqual(back.PermissionDetail, detail) {
		t.Fatalf("round trip detail = %+v, want %+v", back.PermissionDetail, detail)
	}
}

// TestRegistry_DispositionNeedsContinueSurvivesRehydrate (D13): a run that ends
// done at a turn cap reports the derived needs-continue disposition live and
// again after a daemon restart, from the persisted stop reason alone; a normal
// finish never does; the status stays done throughout.
func TestRegistry_DispositionNeedsContinueSurvivesRehydrate(t *testing.T) {
	wm, st := newTestWorkspaceManager(t)
	capped := newTestTask(t, wm, "stop max_turn_requests")
	normal := newTestTask(t, wm, "stop end_turn")
	runner := taskrunner.New(wm, taskrunner.WithACPCommand(taskrunner.ProviderGLM, []string{fakeACPAgentPath}))
	reg1 := newTestRegistry(t, st)

	start := func(taskID int64) string {
		t.Helper()
		id, err := reg1.Start(context.Background(), wm, runner, taskID, 0, taskrunner.ProviderGLM, "hi", taskrunner.PermissionSettings{}, "")
		if err != nil {
			t.Fatalf("Start() error = %v", err)
		}
		waitForStatus(t, reg1, id, StatusDone, 10*time.Second)
		return id
	}
	cappedID, normalID := start(capped.ID), start(normal.ID)

	check := func(label string, reg *Registry) {
		t.Helper()
		_, cs, err := reg.History(cappedID)
		if err != nil {
			t.Fatalf("%s: History(capped): %v", label, err)
		}
		if cs.Status != StatusDone || cs.StopReason != "max_turn_requests" || cs.Disposition != DispositionNeedsContinue {
			t.Errorf("%s: capped run = status %s stop %q disposition %q, want done / max_turn_requests / needs-continue", label, cs.Status, cs.StopReason, cs.Disposition)
		}
		_, ns, err := reg.History(normalID)
		if err != nil {
			t.Fatalf("%s: History(normal): %v", label, err)
		}
		if ns.Status != StatusDone || ns.Disposition != "" {
			t.Errorf("%s: normal run = status %s disposition %q, want done and none", label, ns.Status, ns.Disposition)
		}
		for _, s := range reg.List(0) {
			if want := DispositionFor(s.Status, s.StopReason); s.Disposition != want {
				t.Errorf("%s: List() run %s disposition %q, want %q", label, s.ID, s.Disposition, want)
			}
		}
	}
	check("live", reg1)
	check("rehydrated", newTestRegistry(t, st))
}

// bindResumableSession gives runID's chat a stored agent session, as a turn that
// got as far as the agent's init message would have.
func bindResumableSession(t *testing.T, st *store.Store, runID string, provider taskrunner.Provider) {
	t.Helper()
	row, err := st.GetRun(runID)
	if err != nil {
		t.Fatalf("GetRun(%q) error = %v", runID, err)
	}
	sessions := taskrunner.NewChatSessionStore(st)
	sessions.Set(row.ChatID, taskrunner.SessionHandle{Provider: provider, SessionID: "sess-1"})
}

// A run the daemon's shutdown stops says so: a stop reason of daemon_restart and
// "needs-continue" when its chat has a session to resume, and daemon_restart_fresh
// with no continue when it has none.
func TestRegistry_CloseAll_RecordsWhyTheRunEnded(t *testing.T) {
	t.Parallel()
	wm, st := newTestWorkspaceManager(t)
	runner := newTestRunner(wm)
	reg := newTestRegistry(t, st)

	resumableTask := newTestTask(t, wm, "hang")
	resumable, err := reg.Start(context.Background(), wm, runner, resumableTask.ID, 0, taskrunner.ProviderGLM, "hi", taskrunner.PermissionSettings{}, "")
	if err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	freshTask := newTestTask(t, wm, "hang")
	fresh, err := reg.Start(context.Background(), wm, runner, freshTask.ID, 0, taskrunner.ProviderGLM, "hi", taskrunner.PermissionSettings{}, "")
	if err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	waitForHistoryLen(t, reg, resumable, 1, 5*time.Second)
	waitForHistoryLen(t, reg, fresh, 1, 5*time.Second)
	bindResumableSession(t, st, resumable, taskrunner.ProviderGLM)

	reg.CloseAll()

	for id, want := range map[string]struct{ reason, disposition string }{
		resumable: {StopReasonDaemonRestart, DispositionNeedsContinue},
		fresh:     {StopReasonDaemonRestartFresh, ""},
	} {
		_, status, err := reg.History(id)
		if err != nil {
			t.Fatalf("History(%q) error = %v", id, err)
		}
		if status.Status != StatusStopped || status.StopReason != want.reason || status.Disposition != want.disposition {
			t.Fatalf("run %q after CloseAll = status %q reason %q disposition %q, want stopped %q %q", id, status.Status, status.StopReason, status.Disposition, want.reason, want.disposition)
		}
		row, err := st.GetRun(id)
		if err != nil {
			t.Fatalf("store.GetRun(%q) error = %v", id, err)
		}
		if row.StopReason != want.reason {
			t.Fatalf("persisted stop reason for %q = %q, want %q", id, row.StopReason, want.reason)
		}
	}
}

// After a crash (no CloseAll) the startup reconciliation records the same reason.
func TestRegistry_InterruptedReconciliation_RecordsWhyTheRunEnded(t *testing.T) {
	t.Parallel()
	wm, st := newTestWorkspaceManager(t)
	task := newTestTask(t, wm, "hang")
	runner := newTestRunner(wm)
	reg1 := newTestRegistry(t, st)

	runID, err := reg1.Start(context.Background(), wm, runner, task.ID, 0, taskrunner.ProviderGLM, "hi", taskrunner.PermissionSettings{}, "")
	if err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	waitForHistoryLen(t, reg1, runID, 1, 5*time.Second)
	t.Cleanup(func() { _ = reg1.Stop(runID) })
	bindResumableSession(t, st, runID, taskrunner.ProviderGLM)

	reg2 := newTestRegistry(t, st)
	_, status, err := reg2.History(runID)
	if err != nil {
		t.Fatalf("History() on reg2 error = %v", err)
	}
	if status.Status != StatusInterrupted || status.StopReason != StopReasonDaemonRestart || status.Disposition != DispositionNeedsContinue {
		t.Fatalf("rehydrated run = status %q reason %q disposition %q, want interrupted %q needs-continue", status.Status, status.StopReason, status.Disposition, StopReasonDaemonRestart)
	}
}

// TestACPGitRuleAutoAcceptExempt documents that AutoAccept is bypass-equivalent:
// a git rule on the request (options already stripped of standing choices)
// does not change the run decider -- it still auto-allows once.
func TestACPGitRuleAutoAcceptExempt(t *testing.T) {
	t.Parallel()
	reg, r, _ := startedRun(t, taskrunner.PermissionSettings{AutoAccept: true})
	decider := runPermissionDecider{reg: reg, r: r}
	detail := &taskrunner.PermissionDetail{
		Kind:    "execute",
		Command: "git push origin x",
		GitRule: &taskrunner.GitRuleInfo{ID: "git-push", Class: "always-ask", PerCall: true},
	}
	optionID, err := decider.DecideDetailed(context.Background(), "run git push", detail, allowDenyOptions)
	if err != nil {
		t.Fatal(err)
	}
	if optionID != "allow-1" {
		t.Fatalf("DecideDetailed() = %q, want allow-1 (auto-allow once)", optionID)
	}
	r.mu.Lock()
	pending := len(r.pendingPermissions)
	var resolved []taskrunner.Event
	for _, e := range r.history {
		if e.Type == taskrunner.EventTypePermissionResolved {
			resolved = append(resolved, e)
		}
	}
	r.mu.Unlock()
	if pending != 0 || len(resolved) != 1 || resolved[0].PermissionResolution != taskrunner.PermissionResolvedByAutoAccept {
		t.Fatalf("pending=%d resolved=%+v, want 0 pending and one auto_accept resolution", pending, resolved)
	}
}
