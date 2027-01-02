package workspace

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/store"
)

func setupWorkspace(t *testing.T, m *Manager, script string) store.Workspace {
	t.Helper()
	repo := newTestRepo(t)
	w, err := m.CreateWorkspace(repo, "W", "hard", nil)
	if err != nil {
		t.Fatal(err)
	}
	if script != "" {
		if w, err = m.store.SetWorkspaceScripts(w.ID, &script, nil); err != nil {
			t.Fatal(err)
		}
	}
	return w
}

func waitSetup(t *testing.T, m *Manager, id int64, want string) store.Task {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for {
		task, err := m.GetTask(id)
		if err != nil {
			t.Fatal(err)
		}
		if task.SetupStatus == want {
			return task
		}
		if time.Now().After(deadline) {
			t.Fatalf("task %d setup_status = %q, want %q (err=%q log=%q)", id, task.SetupStatus, want, task.SetupError, task.SetupLog)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestSetup_CreateTaskFailureKeepsWorktree(t *testing.T) {
	t.Parallel()
	m := newTestManager(t)
	w := setupWorkspace(t, m, `echo boom; exit 4`)
	task, err := m.CreateTask(w.ID, nil, "fails")
	if err != nil {
		t.Fatal(err)
	}
	failed := waitSetup(t, m, task.ID, SetupFailed)
	if failed.SetupError == "" || failed.SetupLog == "" {
		t.Fatalf("task = %+v", failed)
	}
	if !dirExists(*task.WorktreePath) {
		t.Fatal("worktree removed after failed setup")
	}
}

func TestSetup_DaemonRestartMarksFailed(t *testing.T) {
	t.Parallel()
	m := newTestManager(t)
	w := setupWorkspace(t, m, "")
	task, err := m.CreateTask(w.ID, nil, "restart")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.store.UpdateTaskSetup(task.ID, SetupRunning, "", "partial"); err != nil {
		t.Fatal(err)
	}
	m2 := New(m.store) // simulated daemon start
	got, err := m2.GetTask(task.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.SetupStatus != SetupFailed || got.SetupError != "interrupted by daemon restart" {
		t.Fatalf("task = %+v", got)
	}
}

// TestSetupScript_NoSh_FailsFast covers ADR-0029 D1's no-shell case on
// every OS via the injected lookup: a workspace with a script configured
// must fail task creation fast (before any worktree exists) with an error
// naming Git for Windows, while workspaces without scripts are unaffected.
func TestSetupScript_NoSh_FailsFast(t *testing.T) {
	t.Parallel()
	m := newTestManager(t)
	m.shLookup = func() (string, error) { return "", ErrSetupUnsupported }
	w := setupWorkspace(t, m, "echo hi")
	_, err := m.CreateTask(w.ID, nil, "nosh")
	if err == nil {
		t.Fatal("expected error")
	} else if !errors.Is(err, ErrSetupUnsupported) {
		t.Fatalf("err = %v", err)
	}
	if !strings.Contains(err.Error(), "Git for Windows") {
		t.Fatalf("err = %v, want it to name Git for Windows", err)
	}
	tasks, _ := m.store.ListTasksByWorkspace(w.ID)
	if len(tasks) != 0 {
		t.Fatalf("task row created: %v", tasks)
	}
	// No script: unaffected.
	w2 := setupWorkspace(t, m, "")
	if _, err := m.CreateTask(w2.ID, nil, "ok"); err != nil {
		t.Fatal(err)
	}
}

func Test_setup_scripts_do_not_run_for_an_in_place_task(t *testing.T) {
	m, ws := inPlaceWorkspace(t)
	marker := filepath.Join(t.TempDir(), "ran")
	script := "echo ran >> '" + marker + "'"
	if _, err := m.store.SetWorkspaceScripts(ws.ID, &script, nil); err != nil {
		t.Fatal(err)
	}
	ws, _ = m.store.GetWorkspace(ws.ID)
	task, err := m.CreateTask(ws.ID, nil, "folder")
	if err != nil {
		t.Fatal(err)
	}
	before, _ := m.GetTask(task.ID)
	_, err = m.RetrySetup(task.ID)
	if !errors.Is(err, ErrSetupInPlace) {
		t.Fatalf("RetrySetup err = %v, want ErrSetupInPlace", err)
	}
	m.startSetup(task, ws) // any other entry must be a no-op too
	time.Sleep(200 * time.Millisecond)
	after, _ := m.GetTask(task.ID)
	if after.SetupStatus != before.SetupStatus || after.SetupLog != before.SetupLog {
		t.Fatalf("setup state changed: %+v -> %+v", before, after)
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatalf("setup script ran: %v", err)
	}
}
