package workspace

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/spacingmind/smind/internal/scratch"
)

func newScratchTestManager(t *testing.T) (*Manager, *scratch.Manager) {
	t.Helper()
	m := newTestManager(t)
	sm := scratch.New(t.TempDir())
	m.SetScratchManager(sm)
	m.SetScratchCleaner(func(id int64) { _, _ = sm.Remove(id) })
	return m, sm
}

func TestCreateTask_WorktreeNone_NoBranchNoWorktree_ScratchCwd(t *testing.T) {
	t.Parallel()
	m, sm := newScratchTestManager(t)
	repo := newTestRepo(t)

	ws, err := m.CreateWorkspace(repo, "W", "hard", nil)
	if err != nil {
		t.Fatalf("CreateWorkspace() error = %v", err)
	}

	task, err := m.CreateTask(ws.ID, nil, "Coordination", WithWorktreeMode("none"))
	if err != nil {
		t.Fatalf("CreateTask(worktree none) error = %v", err)
	}
	if task.WorktreeMode != "none" {
		t.Fatalf("WorktreeMode = %q, want none", task.WorktreeMode)
	}
	if task.Branch != nil {
		t.Fatalf("Branch = %v, want nil", *task.Branch)
	}
	if task.InPlace {
		t.Fatalf("InPlace = true, want false")
	}
	if task.WorktreePath == nil {
		t.Fatalf("WorktreePath = nil, want scratch dir")
	}
	wantDir := sm.Dir(task.ID)
	if *task.WorktreePath != wantDir {
		t.Fatalf("WorktreePath = %q, want %q", *task.WorktreePath, wantDir)
	}
	info, err := os.Stat(*task.WorktreePath)
	if err != nil || !info.IsDir() {
		t.Fatalf("scratch dir %q missing: %v", *task.WorktreePath, err)
	}
	// No git worktree created under worktrees/.
	p, _ := m.worktreePathFor(ws.ID, "probe")
	worktreesRoot := filepath.Dir(p)
	if _, err := os.Stat(worktreesRoot); err == nil {
		entries, _ := os.ReadDir(worktreesRoot)
		if len(entries) != 0 {
			t.Fatalf("expected no git worktrees, got %v", entries)
		}
	}
}

func TestArchiveTask_WorktreeNone_RemovesScratch(t *testing.T) {
	t.Parallel()
	m, sm := newScratchTestManager(t)
	repo := newTestRepo(t)

	ws, err := m.CreateWorkspace(repo, "W", "hard", nil)
	if err != nil {
		t.Fatalf("CreateWorkspace() error = %v", err)
	}
	task, err := m.CreateTask(ws.ID, nil, "Coordination", WithWorktreeMode("none"))
	if err != nil {
		t.Fatalf("CreateTask() error = %v", err)
	}
	dir := sm.Dir(task.ID)
	if _, err := os.Stat(dir); err != nil {
		t.Fatalf("scratch dir missing before archive: %v", err)
	}

	if _, err := m.ArchiveTask(task.ID); err != nil {
		t.Fatalf("ArchiveTask() error = %v", err)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("scratch dir still exists after archive, stat err=%v", err)
	}
}

func TestGitActions_WorktreeNone_RefusedTyped(t *testing.T) {
	t.Parallel()
	m, _ := newScratchTestManager(t)
	repo := newTestRepo(t)

	ws, err := m.CreateWorkspace(repo, "W", "hard", nil)
	if err != nil {
		t.Fatalf("CreateWorkspace() error = %v", err)
	}
	task, err := m.CreateTask(ws.ID, nil, "Coordination", WithWorktreeMode("none"))
	if err != nil {
		t.Fatalf("CreateTask() error = %v", err)
	}

	if _, err := m.Diff(task.ID); !errors.Is(err, ErrNoVCS) {
		t.Fatalf("Diff() err = %v, want ErrNoVCS", err)
	}
	if _, err := m.CommitTask(task.ID, "msg", "a", "agent"); !errors.Is(err, ErrNoVCS) {
		t.Fatalf("CommitTask() err = %v, want ErrNoVCS", err)
	}
}
