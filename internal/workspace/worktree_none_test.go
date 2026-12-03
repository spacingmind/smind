package workspace

import (
	"context"
	"errors"
	"os"
	"strings"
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
	if task.BaseRef != "" || task.BaseSha != "" || task.BranchOwned || task.PRURL != "" {
		t.Fatalf("unexpected git metadata: %+v", task)
	}
	branches, err := runGitOutput(repo, "for-each-ref", "--format=%(refname)", "refs/heads/smind/")
	if err != nil || strings.TrimSpace(branches) != "" {
		t.Fatalf("task branch created: %q %v", branches, err)
	}
	worktrees, err := runGitOutput(repo, "worktree", "list", "--porcelain")
	if err != nil || strings.Count(worktrees, "worktree ") != 1 {
		t.Fatalf("unexpected worktrees: %q %v", worktrees, err)
	}
	entries, err := os.ReadDir(wantDir)
	if err != nil || len(entries) != 0 {
		t.Fatalf("scratch not empty: %v %v", entries, err)
	}
	saved, err := m.GetTask(task.ID)
	if err != nil || !saved.IsWorktreeNone() || saved.WorktreePath == nil || *saved.WorktreePath != wantDir {
		t.Fatalf("persisted task: %+v %v", saved, err)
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

func TestGitActions_WorktreeNone_PushPRRefusedTyped(t *testing.T) {
	m, _ := newScratchTestManager(t)
	ws, err := m.CreateWorkspace(newTestRepo(t), "W", "hard", nil)
	if err != nil {
		t.Fatal(err)
	}
	task, err := m.CreateTask(ws.ID, nil, "review", WithWorktreeMode("none"))
	if err != nil {
		t.Fatal(err)
	}
	forbidInPlaceGit(t)
	for name, f := range map[string]func() error{
		"push":       func() error { _, err := m.Push(context.Background(), task.ID); return err },
		"pr":         func() error { _, err := m.PRPreview(context.Background(), task.ID, "main"); return err },
		"pushForPR":  func() error { _, err := m.PushForPR(context.Background(), task.ID, "main"); return err },
		"pushUpdate": func() error { return m.PushUpdate(context.Background(), task.ID, "main") },
		"update":     func() error { _, err := m.UpdateFromBase(context.Background(), task.ID, "merge"); return err },
	} {
		if err := f(); !errors.Is(err, ErrNoVCS) {
			t.Errorf("%s = %v, want ErrNoVCS", name, err)
		}
	}
}

func TestCreateTask_WorktreeNone_RejectsRefsAndInvalidMode(t *testing.T) {
	m, _ := newScratchTestManager(t)
	ws, err := m.CreateWorkspace(newTestRepo(t), "W", "hard", nil)
	if err != nil {
		t.Fatal(err)
	}
	forbidInPlaceGit(t)
	for _, opt := range []CreateTaskOption{WithBaseRef("main"), WithExistingBranch("main"), WithPullRequest(1), WithWorktreeMode("invalid")} {
		if _, err := m.CreateTask(ws.ID, nil, "bad", WithWorktreeMode("none"), opt); err == nil {
			t.Error("accepted incompatible mode/ref")
		}
	}
	tasks, err := m.ListTasks(ws.ID)
	if err != nil || len(tasks) != 0 {
		t.Fatalf("failed creation left tasks: %v %v", tasks, err)
	}
}

func TestArchiveTask_WorktreeNone_CleanupPathsAndRestore(t *testing.T) {
	for _, operation := range []string{"archive", "options", "task", "space", "workspace", "restore"} {
		t.Run(operation, func(t *testing.T) {
			m, sm := newScratchTestManager(t)
			repo := newTestRepo(t)
			ws, err := m.CreateWorkspace(repo, "W", "hard", nil)
			if err != nil {
				t.Fatal(err)
			}
			sp, err := m.CreateSpace(ws.ID, "S", "")
			if err != nil {
				t.Fatal(err)
			}
			task, err := m.CreateTask(ws.ID, &sp.ID, "scratch", WithWorktreeMode("none"))
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(sm.Dir(task.ID)+"/discard", []byte("ephemeral"), 0600); err != nil {
				t.Fatal(err)
			}
			// Scratch symlinks must never remove their target.
			if err := os.Symlink(repo, sm.Dir(task.ID)+"/repo-link"); err != nil {
				t.Fatal(err)
			}
			forbidInPlaceGit(t)
			switch operation {
			case "archive", "restore":
				_, err = m.ArchiveTask(task.ID)
			case "options":
				_, err = m.ArchiveTaskWith(task.ID, ArchiveOptions{DeleteBranch: true, Force: true, LookupPR: true})
			case "task":
				_, err = m.DeleteTask(task.ID)
			case "space":
				_, err = m.DeleteSpace(sp.ID)
			case "workspace":
				_, err = m.DeleteWorkspace(ws.ID)
			}
			if err != nil {
				t.Fatal(err)
			}
			if _, err := os.Stat(sm.Dir(task.ID)); !os.IsNotExist(err) {
				t.Fatalf("scratch remains: %v", err)
			}
			if _, err := os.Stat(repo + "/.git"); err != nil {
				t.Fatalf("repo damaged: %v", err)
			}
			if operation == "restore" {
				got, err := m.RestoreTask(task.ID)
				if err != nil || !got.IsWorktreeNone() || got.Branch != nil {
					t.Fatalf("restore: %+v %v", got, err)
				}
				entries, err := os.ReadDir(sm.Dir(task.ID))
				if err != nil || len(entries) != 0 {
					t.Fatalf("restore not empty: %v %v", entries, err)
				}
			}
		})
	}
}
