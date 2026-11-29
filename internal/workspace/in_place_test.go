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
