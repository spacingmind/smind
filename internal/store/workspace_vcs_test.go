package store

import (
	"database/sql"
	"errors"
	"path/filepath"
	"testing"
	"time"
)

func Test_migration_adds_workspace_vcs_and_task_in_place_with_safe_defaults(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "old.db")
	db, err := sql.Open("sqlite", sqliteDSN(path))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	// The pre-feature tables have neither vcs nor in_place.
	for _, q := range []string{
		`CREATE TABLE workspaces (id INTEGER PRIMARY KEY AUTOINCREMENT, path TEXT NOT NULL, title TEXT NOT NULL, routing_policy TEXT NOT NULL, created_at TIMESTAMP NOT NULL, updated_at TIMESTAMP NOT NULL)`,
		`CREATE TABLE tasks (id INTEGER PRIMARY KEY AUTOINCREMENT, workspace_id INTEGER NOT NULL, space_id INTEGER, title TEXT NOT NULL, status TEXT NOT NULL, worktree_path TEXT, branch TEXT, created_at TIMESTAMP NOT NULL, updated_at TIMESTAMP NOT NULL, archived_at TIMESTAMP)`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Now().UTC().Truncate(time.Second)
	if _, err := db.Exec(`INSERT INTO workspaces VALUES (1, '/old', 'old workspace', 'hard', ?, ?)`, now, now); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO tasks (id, workspace_id, title, status, created_at, updated_at) VALUES (1, 1, 'old task', 'created', ?, ?)`, now, now); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		s, err := Open(path)
		if err != nil {
			t.Fatal(err)
		}
		func() {
			defer s.Close()
			w, err := s.GetWorkspace(1)
			if err != nil {
				t.Fatal(err)
			}
			if w.Vcs != "git" || w.Title != "old workspace" {
				t.Fatalf("Open #%d workspace = %+v, want preserved git workspace", i, w)
			}
			task, err := s.GetTask(1)
			if err != nil {
				t.Fatal(err)
			}
			if task.InPlace || task.Title != "old task" {
				t.Fatalf("Open #%d task = %+v, want preserved non-in-place task", i, task)
			}
		}()
	}
	// Repeated migrations must also preserve explicitly changed values.
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.SetWorkspaceVcs(1, VcsNone); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(`UPDATE tasks SET in_place = 1 WHERE id = 1`); err != nil {
		t.Fatal(err)
	}
	if err := migrate(s.db); err != nil {
		t.Fatal(err)
	}
	w, err := s.GetWorkspace(1)
	if err != nil || w.Vcs != VcsNone {
		t.Fatalf("re-migrated workspace = %+v, %v", w, err)
	}
	task, err := s.GetTask(1)
	if err != nil || !task.InPlace {
		t.Fatalf("re-migrated task = %+v, %v", task, err)
	}
}

func Test_existing_rows_are_git_and_not_in_place(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	w, err := s.CreateWorkspace(Workspace{Path: "/git", Title: "git", RoutingPolicy: "hard"})
	if err != nil || w.Vcs != VcsGit {
		t.Fatalf("CreateWorkspace = %+v, %v; want git", w, err)
	}
	got, err := s.GetWorkspace(w.ID)
	if err != nil || got.Vcs != VcsGit {
		t.Fatalf("GetWorkspace = %+v, %v; want git", got, err)
	}
	task, err := s.CreateTask(Task{WorkspaceID: w.ID, Title: "old caller", Status: "created"})
	if err != nil || task.InPlace {
		t.Fatalf("CreateTask = %+v, %v; want non-in-place", task, err)
	}
	task, err = s.GetTask(task.ID)
	if err != nil || task.InPlace {
		t.Fatalf("GetTask = %+v, %v; want non-in-place", task, err)
	}
	none, err := s.CreateWorkspaceWithVcs("/none", "none", "hard", VcsNone)
	if err != nil || none.Vcs != VcsNone {
		t.Fatalf("CreateWorkspaceWithVcs = %+v, %v", none, err)
	}
	got, err = s.GetWorkspace(none.ID)
	if err != nil || got.Vcs != VcsNone {
		t.Fatalf("GetWorkspace = %+v, %v; want none", got, err)
	}
	// Use a fixed past timestamp rather than relying on stopwatch precision.
	past := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
	if _, err := s.db.Exec(`UPDATE workspaces SET updated_at = ? WHERE id = ?`, past, none.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.SetWorkspaceVcs(none.ID, VcsGit); err != nil {
		t.Fatal(err)
	}
	got, err = s.GetWorkspace(none.ID)
	if err != nil || got.Vcs != VcsGit || !got.UpdatedAt.After(past) {
		t.Fatalf("updated workspace = %+v, %v", got, err)
	}
	if err := s.SetWorkspaceVcs(none.ID, VcsNone); err != nil {
		t.Fatal(err)
	}
	all, err := s.ListWorkspaces()
	if err != nil || len(all) != 2 || all[0].Vcs != VcsGit || all[1].Vcs != VcsNone {
		t.Fatalf("ListWorkspaces = %+v, %v", all, err)
	}
	task, err = s.CreateTask(Task{WorkspaceID: none.ID, Title: "in place", Status: "created", InPlace: true})
	if err != nil || !task.InPlace {
		t.Fatalf("CreateTask in-place = %+v, %v", task, err)
	}
	task, err = s.GetTask(task.ID)
	if err != nil || !task.InPlace {
		t.Fatalf("GetTask in-place = %+v, %v", task, err)
	}
	for _, invalid := range []string{"", "Git", "NONE", " git", "none ", "svn"} {
		if _, err := s.CreateWorkspaceWithVcs("/invalid", "invalid", "hard", invalid); err == nil {
			t.Errorf("CreateWorkspaceWithVcs accepted %q", invalid)
		}
		if err := s.SetWorkspaceVcs(none.ID, invalid); err == nil {
			t.Errorf("SetWorkspaceVcs accepted %q", invalid)
		}
	}
	all, err = s.ListWorkspaces()
	if err != nil || len(all) != 2 || all[1].Vcs != VcsNone {
		t.Fatalf("invalid writes changed workspaces: %+v, %v", all, err)
	}
	if err := s.SetWorkspaceVcs(99999, VcsGit); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("SetWorkspaceVcs missing row = %v, want sql.ErrNoRows", err)
	}
}
