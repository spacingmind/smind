package workspace

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/spacingmind/smind/internal/config"
	"github.com/spacingmind/smind/internal/store"
)

func inPlaceWorkspace(t *testing.T) (*Manager, store.Workspace) {
	t.Helper()
	t.Setenv("SMIND_HOME", t.TempDir())
	m := newTestManager(t)
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "sub"), 0755); err != nil {
		t.Fatal(err)
	}
	for name, content := range map[string]string{"keep.txt": "keep", "sub/inner.txt": "inner", "untracked.txt": "untracked"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0644); err != nil {
			t.Fatal(err)
		}
	}
	ws, err := m.store.CreateWorkspaceWithVcs(dir, "folder", "", store.VcsNone)
	if err != nil {
		t.Fatal(err)
	}
	return m, ws
}

func forbidInPlaceGit(t *testing.T) {
	t.Helper()
	bin := t.TempDir()
	marker := filepath.Join(bin, "called")
	t.Setenv("IN_PLACE_GIT_MARKER", marker)
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte("#!/bin/sh\necho called >> \"$IN_PLACE_GIT_MARKER\"\nexit 1\n"), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Cleanup(func() {
		if _, err := os.Stat(marker); !os.IsNotExist(err) {
			t.Errorf("git ran: marker stat = %v", err)
		}
	})
}

func assertInPlaceFolder(t *testing.T, dir string) {
	t.Helper()
	if st, err := os.Stat(dir); err != nil || !st.IsDir() {
		t.Fatalf("folder missing: %v", err)
	}
	for name, content := range map[string]string{"keep.txt": "keep", "sub/inner.txt": "inner", "untracked.txt": "untracked"} {
		got, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil || string(got) != content {
			t.Errorf("%s = %q, %v", name, got, err)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, ".git")); !os.IsNotExist(err) {
		t.Errorf(".git stat = %v", err)
	}
	if entries, err := os.ReadDir(filepath.Join(config.Dir(), "worktrees")); !os.IsNotExist(err) && (err != nil || len(entries) != 0) {
		t.Errorf("worktrees = %v, %v", entries, err)
	}
}

func Test_create_task_in_place_runs_in_the_folder(t *testing.T) {
	m, ws := inPlaceWorkspace(t)
	forbidInPlaceGit(t)
	task, err := m.CreateTask(ws.ID, nil, "in place")
	if err != nil {
		t.Fatal(err)
	}
	if !task.InPlace || task.WorktreePath == nil || *task.WorktreePath != ws.Path || task.Branch != nil || task.BranchOwned || task.BaseRef != "" || task.BaseSha != "" {
		t.Fatalf("unexpected task: %+v", task)
	}
	if _, err := m.DefaultChat(task.ID); err != nil {
		t.Fatal(err)
	}
	assertInPlaceFolder(t, ws.Path)
}

func Test_create_task_in_place_refuses_refs(t *testing.T) {
	for name, opt := range map[string]CreateTaskOption{"baseRef": WithBaseRef("main"), "branch": WithExistingBranch("main"), "prNumber": WithPullRequest(1)} {
		t.Run(name, func(t *testing.T) {
			m, ws := inPlaceWorkspace(t)
			forbidInPlaceGit(t)
			if _, err := m.CreateTask(ws.ID, nil, "ref", opt); err == nil {
				t.Fatal("accepted ref")
			}
			tasks, err := m.store.ListTasksByWorkspace(ws.ID)
			if err != nil || len(tasks) != 0 {
				t.Fatalf("tasks = %v, %v", tasks, err)
			}
		})
	}
}

func exerciseInPlaceRemoval(t *testing.T, operation string) {
	t.Helper()
	m, ws := inPlaceWorkspace(t)
	forbidInPlaceGit(t)
	sp, err := m.CreateSpace(ws.ID, "space", "")
	if err != nil {
		t.Fatal(err)
	}
	task, err := m.CreateTask(ws.ID, &sp.ID, "in place")
	if err != nil {
		t.Fatal(err)
	}
	switch operation {
	case "archive":
		_, err = m.ArchiveTask(task.ID)
	case "options":
		_, err = m.ArchiveTaskWith(task.ID, ArchiveOptions{DeleteBranch: true, Force: true, LookupPR: true})
	case "task":
		_, err = m.DeleteTask(task.ID)
	case "space":
		_, err = m.DeleteSpace(sp.ID)
	case "workspace":
		_, err = m.DeleteWorkspace(ws.ID)
	case "restore":
		_, err = m.ArchiveTask(task.ID)
		if err == nil {
			var restored store.Task
			restored, err = m.RestoreTask(task.ID)
			if err == nil && (restored.ArchivedAt != nil || restored.Status != "created" || !restored.InPlace || restored.WorktreePath == nil || *restored.WorktreePath != ws.Path) {
				t.Errorf("restored = %+v", restored)
			}
		}
	case "discard":
		m.discardTask(ws, task, "")
	}
	if err != nil {
		t.Errorf("%s: %v", operation, err)
	}
	assertInPlaceFolder(t, ws.Path)
	if operation != "restore" && operation != "discard" && (operation == "archive" || operation == "options") {
		got, e := m.store.GetTask(task.ID)
		if e != nil || got.ArchivedAt == nil {
			t.Errorf("archive row = %+v, %v", got, e)
		}
	}
	if operation == "discard" {
		if _, e := m.store.GetTask(task.ID); e == nil {
			t.Error("discard kept row")
		}
	}
}
func Test_archive_task_in_place_never_removes_the_folder(t *testing.T) {
	exerciseInPlaceRemoval(t, "archive")
}
func Test_archive_with_options_in_place_never_removes_the_folder(t *testing.T) {
	exerciseInPlaceRemoval(t, "options")
}
func Test_delete_task_in_place_never_removes_the_folder(t *testing.T) {
	exerciseInPlaceRemoval(t, "task")
}
func Test_delete_space_in_place_never_removes_the_folder(t *testing.T) {
	exerciseInPlaceRemoval(t, "space")
}
func Test_delete_workspace_in_place_never_removes_the_folder(t *testing.T) {
	exerciseInPlaceRemoval(t, "workspace")
}
func Test_restore_task_in_place_touches_no_disk(t *testing.T) { exerciseInPlaceRemoval(t, "restore") }
func Test_discard_task_in_place_never_removes_the_folder(t *testing.T) {
	exerciseInPlaceRemoval(t, "discard")
}

func Test_removal_refuses_a_workspace_folder_its_parents_and_system_folders(t *testing.T) {
	m, ws := inPlaceWorkspace(t)
	root := filepath.Join(config.Dir(), "worktrees")
	safe := filepath.Join(root, "safe")
	if err := os.MkdirAll(safe, 0755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, "link")
	if err := os.Symlink(ws.Path, link); err != nil {
		t.Fatal(err)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{ws.Path, filepath.Join(ws.Path, "keep.txt"), filepath.Dir(ws.Path), string(filepath.Separator), home, filepath.Dir(home), config.Dir(), filepath.Join(config.Dir(), "something-that-is-not-worktrees"), root, link, filepath.Join(link, "missing")} {
		if err := m.assertRemovable(path); err == nil {
			t.Errorf("accepted %s", path)
		}
	}
	unrelated := t.TempDir()
	for _, path := range []string{safe, filepath.Join(safe, "missing"), unrelated, filepath.Join(unrelated, "missing")} {
		if err := m.assertRemovable(path); err != nil {
			t.Errorf("refused %s: %v", path, err)
		}
	}
}

func Test_removal_refuses_a_path_that_contains_a_workspace(t *testing.T) {
	m, _ := inPlaceWorkspace(t)
	path := filepath.Join(config.Dir(), "worktrees", "x")
	if err := os.MkdirAll(filepath.Join(path, "folder"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := m.assertRemovable(path); err != nil {
		t.Fatal(err)
	}
	ws, err := m.store.CreateWorkspaceWithVcs(filepath.Join(path, "folder"), "nested", "", store.VcsNone)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{path, ws.Path} {
		if err := m.assertRemovable(p); err == nil {
			t.Errorf("accepted workspace-containing path %s", p)
		}
	}
}

// Corrupt/legacy task metadata must not bypass the independent path guard.
func Test_removal_wrappers_refuse_a_user_folder_without_the_in_place_flag(t *testing.T) {
	for _, operation := range []string{"checkpoint", "discard", "leftover", "git"} {
		t.Run(operation, func(t *testing.T) {
			m, ws := inPlaceWorkspace(t)
			forbidInPlaceGit(t)
			task, err := m.store.CreateTask(store.Task{WorkspaceID: ws.ID, Title: "legacy", Status: "created", WorktreePath: &ws.Path})
			if err != nil {
				t.Fatal(err)
			}
			switch operation {
			case "checkpoint":
				if err := m.checkpointAndRemoveWorktree(task); err == nil {
					t.Error("accepted user folder")
				}
			case "discard":
				m.discardTask(ws, task, "")
			case "leftover":
				m.removeLeftoverWorktree(ws.Path, ws.Path)
			case "git":
				if err := gitWorktreeRemove(ws.Path, ws.Path, m.assertRemovable); err == nil {
					t.Error("accepted user folder")
				}
			}
			assertInPlaceFolder(t, ws.Path)
		})
	}
}

func Test_removal_refuses_unresolvable_symlinks(t *testing.T) {
	m, ws := inPlaceWorkspace(t)
	root := filepath.Join(config.Dir(), "worktrees")
	if err := os.MkdirAll(root, 0755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, "dangling")
	if err := os.Symlink(filepath.Join(ws.Path, "missing"), link); err != nil {
		t.Fatal(err)
	}
	if err := m.assertRemovable(link); err == nil {
		t.Fatal("accepted unresolved symlink")
	}
}

func Test_removal_worktree_symlink_never_exempts_the_data_folder(t *testing.T) {
	m, _ := inPlaceWorkspace(t)
	root := filepath.Join(config.Dir(), "worktrees")
	if err := os.Symlink(filepath.Dir(config.Dir()), root); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{config.Dir(), filepath.Dir(config.Dir())} {
		if err := m.assertRemovable(path); err == nil {
			t.Errorf("worktree symlink exempted protected path %s", path)
		}
	}
	// Exercise the pure helper without workspace protections masking the error.
	if err := assertRemovablePath(config.Dir(), nil); err == nil {
		t.Error("pure guard exempted the data folder")
	}
}
