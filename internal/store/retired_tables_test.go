package store

import (
	"path/filepath"
	"testing"
	"time"
)

// An older database has tables this schema no longer creates, with rows that
// point at tasks and workspaces. It opens, and those parents can be deleted.
func TestOpen_DatabaseWithReviewAndWorkflowTables(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "smind.db")
	st, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	var n int
	if err := st.db.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE name LIKE 'steward%' OR name LIKE 'workflow%'`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("a new database has %d of the old tables (%v), want 0", n, err)
	}
	ws, err := st.CreateWorkspace(Workspace{Title: "old", Path: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	newTask := func(title, runID string) Task {
		t.Helper()
		task, err := st.CreateTask(Task{WorkspaceID: ws.ID, Title: title, Status: "created"})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := st.CreateRun(Run{ID: runID, TaskID: task.ID, Provider: "glm", Prompt: "p", Status: "done", StartedAt: time.Now().UTC()}); err != nil {
			t.Fatal(err)
		}
		return task
	}
	reviewed, other := newTask("reviewed", "run-1"), newTask("other", "run-2")
	for _, q := range []string{
		`CREATE TABLE steward_reviews (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			task_id INTEGER NOT NULL REFERENCES tasks(id),
			head_sha TEXT NOT NULL, run_id TEXT NOT NULL DEFAULT '', status TEXT NOT NULL)`,
		`CREATE TABLE steward_review_passes (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			review_id INTEGER NOT NULL REFERENCES steward_reviews(id),
			axis TEXT NOT NULL, status TEXT NOT NULL, UNIQUE (review_id, axis))`,
		`CREATE TABLE workflows (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			workspace_id INTEGER NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
			name TEXT NOT NULL)`,
		`CREATE TABLE workflow_runs (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			workflow_id INTEGER REFERENCES workflows(id) ON DELETE SET NULL,
			workspace_id INTEGER NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
			task_id INTEGER REFERENCES tasks(id) ON DELETE SET NULL)`,
		`CREATE TABLE workflow_steps (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			run_id INTEGER NOT NULL REFERENCES workflow_runs(id) ON DELETE CASCADE,
			agent_run_id TEXT NOT NULL DEFAULT '')`,
		`INSERT INTO workflows (workspace_id, name) SELECT id, 'triage' FROM workspaces`,
		`INSERT INTO workflow_runs (workflow_id, workspace_id, task_id) SELECT 1, workspace_id, id FROM tasks`,
		`INSERT INTO workflow_steps (run_id, agent_run_id) SELECT id, 'run-1' FROM workflow_runs`,
		`INSERT INTO steward_reviews (task_id, head_sha, run_id, status) SELECT id, 'abc', 'run-1', 'done' FROM tasks`,
		`INSERT INTO steward_review_passes (review_id, axis, status) SELECT id, 'spec', 'done' FROM steward_reviews`,
	} {
		if _, err := st.db.Exec(q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	st.Close()

	st, err = Open(path)
	if err != nil {
		t.Fatalf("open the older database: %v", err)
	}
	defer st.Close()
	if err := st.DeleteTask(reviewed.ID); err != nil {
		t.Fatalf("delete a reviewed task: %v", err)
	}
	if _, err := st.GetRun("run-1"); err == nil {
		t.Fatal("the deleted task's run is still there")
	}
	if err := st.db.QueryRow(`SELECT COUNT(*) FROM steward_reviews WHERE task_id = ?`, other.ID).Scan(&n); err != nil || n != 1 {
		t.Fatalf("the other task's reviews = %d (%v), want 1 left alone", n, err)
	}
	if err := st.DeleteWorkspace(ws.ID); err != nil {
		t.Fatalf("delete the workspace: %v", err)
	}
}
