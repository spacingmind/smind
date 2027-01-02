package runs

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/taskrunner"
	"github.com/spacingmind/smind/internal/workspace"
)

// O1 provenance-capture tests. Each drives the real fake ACP agent against
// a real git worktree (newTestTask) and asserts on both the in-memory
// RunStatus and the persisted store row.

// newProvEnv builds the standard test env for provenance tests: a task
// with a real git worktree, a runner on the fake ACP agent, and a
// registry. scenario lands as the fake agent's "scenario" file (see
// newTestTask); note that any non-empty scenario leaves an untracked file
// in the worktree, i.e. a dirty start.
func newProvEnv(t *testing.T, scenario string) (*workspace.Manager, *store.Store, store.Task, *Registry, *taskrunner.Runner) {
	t.Helper()
	wm, st := newTestWorkspaceManager(t)
	task := newTestTask(t, wm, scenario)
	reg := newTestRegistry(t, st)
	runner := newTestRunner(wm)
	return wm, st, task, reg, runner
}

// snapshotOff switches the workspace snapshot (#1170, on by default) off for a
// test that pins the first prompt or the git calls a run makes.
func snapshotOff(t *testing.T, st *store.Store, workspaceID int64) {
	t.Helper()
	c, err := st.GetWorkspaceAgentContext(workspaceID)
	if err != nil {
		t.Fatal(err)
	}
	c.Snapshot = false
	if _, err := st.SetWorkspaceAgentContext(workspaceID, c); err != nil {
		t.Fatal(err)
	}
}

func provStart(t *testing.T, reg *Registry, wm *workspace.Manager, runner *taskrunner.Runner, task store.Task) string {
	t.Helper()
	runID, err := reg.Start(context.Background(), wm, runner, task.ID, 0, taskrunner.ProviderGLM, "hi", taskrunner.PermissionSettings{}, "")
	if err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	return runID
}

// ignoreAgentMarkers commits a .gitignore for the fake agent's own
// bookkeeping files, so a worktree driven by the fake agent can actually
// end clean (the agent writes an untracked "session-init-method" marker in
// its cwd on every run).
func ignoreAgentMarkers(t *testing.T, dir string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, ".gitignore"), []byte("session-init-method\n"), 0o644); err != nil {
		t.Fatalf("write .gitignore: %v", err)
	}
	gitCommitAll(t, dir, "ignore fake-agent markers")
}

// gitCommitAll commits everything in dir (tracked, staged and untracked).
func gitCommitAll(t *testing.T, dir, msg string) {
	t.Helper()
	runGitT(t, dir, "add", "-A")
	runGitT(t, dir, "commit", "-m", msg)
}

// gitHeadOf returns dir's HEAD sha.
func gitHeadOf(t *testing.T, dir string) string {
	t.Helper()
	cmd := exec.Command("git", "rev-parse", "HEAD")
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("git rev-parse HEAD: %v", err)
	}
	return strings.TrimSpace(string(out))
}

// TestRun_ProvenanceCapture_DirtyEdit: a clean run reports dirty=false; a
// run that leaves an uncommitted edit reports dirty=true at the terminal
// state.
func TestRun_ProvenanceCapture_DirtyEdit(t *testing.T) {
	t.Run("clean run is not dirty", func(t *testing.T) {
		t.Parallel()
		wm, _, task, reg, runner := newProvEnv(t, "")
		ignoreAgentMarkers(t, *task.WorktreePath)
		runID := provStart(t, reg, wm, runner, task)
		status := waitForStatus(t, reg, runID, StatusDone, 5*time.Second)
		if status.Dirty == nil || *status.Dirty {
			t.Fatalf("Dirty = %v, want false (clean worktree)", status.Dirty)
		}
		if status.BaseSHA == nil || status.HeadSHA == nil || *status.BaseSHA != *status.HeadSHA {
			t.Fatalf("shas = %v/%v, want equal and set", status.BaseSHA, status.HeadSHA)
		}
	})

	t.Run("uncommitted edit is dirty", func(t *testing.T) {
		t.Parallel()
		wm, st, task, reg, runner := newProvEnv(t, "")
		if err := os.WriteFile(filepath.Join(*task.WorktreePath, "README.md"), []byte("edited\n"), 0o644); err != nil {
			t.Fatalf("edit README: %v", err)
		}
		runID := provStart(t, reg, wm, runner, task)
		status := waitForStatus(t, reg, runID, StatusDone, 5*time.Second)
		if status.Dirty == nil || !*status.Dirty {
			t.Fatalf("Dirty = %v, want true (uncommitted edit)", status.Dirty)
		}
		row, err := st.GetRun(runID)
		if err != nil {
			t.Fatalf("GetRun() error = %v", err)
		}
		if row.Dirty == nil || !*row.Dirty {
			t.Fatalf("persisted Dirty = %v, want true", row.Dirty)
		}
	})
}

// TestRun_ProvenanceCapture_StartedDirty_EndsClean: start dirty, the
// mid-run commit cleans everything up, and the terminal capture
// overwrites dirty to false (latest successful capture wins).
func TestRun_ProvenanceCapture_StartedDirty_EndsClean(t *testing.T) {
	t.Parallel()
	wm, st, task, reg, runner := newProvEnv(t, "hang")
	if err := os.WriteFile(filepath.Join(*task.WorktreePath, "edit.txt"), []byte("dirty\n"), 0o644); err != nil {
		t.Fatalf("write edit.txt: %v", err)
	}
	runID := provStart(t, reg, wm, runner, task)
	waitForHistoryLen(t, reg, runID, 1, 5*time.Second)
	t.Cleanup(func() { _ = reg.Stop(runID) })

	// The run started dirty (the untracked edit); commit everything while
	// the agent blocks.
	gitCommitAll(t, *task.WorktreePath, "clean it up")

	_ = reg.Stop(runID)
	status := waitForStatus(t, reg, runID, StatusStopped, 5*time.Second)
	if status.Dirty == nil || *status.Dirty {
		t.Fatalf("Dirty = %v, want false (terminal capture overwrites the dirty start)", status.Dirty)
	}
	if status.BaseSHA == nil || status.HeadSHA == nil || *status.BaseSHA == *status.HeadSHA {
		t.Fatalf("shas = %v/%v, want both set and different", status.BaseSHA, status.HeadSHA)
	}
	row, err := st.GetRun(runID)
	if err != nil {
		t.Fatalf("GetRun() error = %v", err)
	}
	if row.Dirty == nil || *row.Dirty {
		t.Fatalf("persisted Dirty = %v, want false", row.Dirty)
	}
}

// A git that hangs (a slow fsmonitor hook, a stuck filesystem) must cost
// the run at most the capture timeout at each end: the run still finishes
// "done", with NULL provenance and no stuck "running" state.
func TestRun_ProvenanceCapture_HungGit(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell shim")
	}
	// Not parallel: PATH and the package-level timeout.
	wm, st, task, reg, runner := newProvEnv(t, "")
	snapshotOff(t, st, task.WorkspaceID) // its git calls are the snapshot's own budget, not the capture's
	old := provenanceTimeout
	provenanceTimeout = 300 * time.Millisecond
	reg.turnCaptureTimeout = 300 * time.Millisecond // the #1053 turn-tree capture also calls the hung git
	t.Cleanup(func() { provenanceTimeout = old })
	shim := t.TempDir()
	// `sleep` is a child that outlives the killed shell and ends by itself.
	if err := os.WriteFile(filepath.Join(shim, "git"), []byte("#!/bin/sh\nsleep 3\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", shim+string(os.PathListSeparator)+os.Getenv("PATH"))

	started := time.Now()
	runID := provStart(t, reg, wm, runner, task)
	status := waitForStatus(t, reg, runID, StatusDone, 10*time.Second)
	if took := time.Since(started); took > 8*time.Second {
		t.Fatalf("run took %v with a hung git, want it bounded by the capture timeouts", took)
	}
	if status.BaseSHA != nil || status.HeadSHA != nil || status.Dirty != nil {
		t.Fatalf("provenance = %v/%v/%v, want all nil when git hangs", status.BaseSHA, status.HeadSHA, status.Dirty)
	}
	row, err := st.GetRun(runID)
	if err != nil {
		t.Fatalf("GetRun() error = %v", err)
	}
	if row.BaseSHA != nil || row.HeadSHA != nil || row.Dirty != nil {
		t.Fatalf("persisted provenance = %v/%v/%v, want NULLs", row.BaseSHA, row.HeadSHA, row.Dirty)
	}
}

// Start returns without waiting on git: the base capture runs in the drive
// goroutine. With a 2 s capture timeout and a git that hangs for 4 s, a
// Start that blocked on the capture would take at least 2 s.
func TestRun_ProvenanceCapture_HungGitDoesNotBlockStart(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell shim")
	}
	// Not parallel: PATH and the package-level timeout.
	wm, st, task, reg, runner := newProvEnv(t, "")
	snapshotOff(t, st, task.WorkspaceID) // its git calls are the snapshot's own budget, not the capture's
	old := provenanceTimeout
	provenanceTimeout = 2 * time.Second
	reg.turnCaptureTimeout = 2 * time.Second // the #1053 turn-tree capture also calls the hung git
	t.Cleanup(func() { provenanceTimeout = old })
	shim := t.TempDir()
	if err := os.WriteFile(filepath.Join(shim, "git"), []byte("#!/bin/sh\nsleep 4\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", shim+string(os.PathListSeparator)+os.Getenv("PATH"))

	started := time.Now()
	runID := provStart(t, reg, wm, runner, task)
	if took := time.Since(started); took > time.Second {
		t.Fatalf("Start took %v with a hung git, want it to return without waiting for the capture", took)
	}
	// Drain: the run still ends, bounded by the two capture timeouts.
	waitForStatus(t, reg, runID, StatusDone, 15*time.Second)
}
