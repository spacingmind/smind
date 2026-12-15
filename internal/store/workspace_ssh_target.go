package store

import (
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// WorkspaceSSHTarget is a workspace's SSH target row (#1297). It holds no
// credential of any kind.
type WorkspaceSSHTarget struct {
	WorkspaceID int64     `json:"workspaceId"`
	Host        string    `json:"host"`
	User        string    `json:"user,omitempty"`
	Port        int       `json:"port,omitempty"`
	RepoPath    string    `json:"repoPath"`
	Claude      string    `json:"claude,omitempty"`
	UpdatedAt   time.Time `json:"updatedAt"`
}

// GetWorkspaceSSHTarget returns the workspace's SSH target; ok is false for a
// local workspace.
func (s *Store) GetWorkspaceSSHTarget(workspaceID int64) (t WorkspaceSSHTarget, ok bool, err error) {
	err = s.db.QueryRow(`SELECT workspace_id, host, user, port, repo_path, claude, updated_at
		FROM workspace_ssh_targets WHERE workspace_id = ?`, workspaceID).
		Scan(&t.WorkspaceID, &t.Host, &t.User, &t.Port, &t.RepoPath, &t.Claude, &t.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return WorkspaceSSHTarget{}, false, nil
	}
	if err != nil {
		return WorkspaceSSHTarget{}, false, fmt.Errorf("get workspace ssh target %d: %w", workspaceID, err)
	}
	return t, true, nil
}

// SetWorkspaceSSHTarget upserts the workspace's SSH target. Callers validate it
// (internal/sshtarget) first.
func (s *Store) SetWorkspaceSSHTarget(t WorkspaceSSHTarget) error {
	if t.UpdatedAt.IsZero() {
		t.UpdatedAt = time.Now().UTC()
	}
	if _, err := s.db.Exec(`INSERT INTO workspace_ssh_targets (workspace_id, host, user, port, repo_path, claude, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(workspace_id) DO UPDATE SET host = excluded.host, user = excluded.user, port = excluded.port,
			repo_path = excluded.repo_path, claude = excluded.claude, updated_at = excluded.updated_at`,
		t.WorkspaceID, t.Host, t.User, t.Port, t.RepoPath, t.Claude, t.UpdatedAt.UTC()); err != nil {
		return fmt.Errorf("set workspace ssh target %d: %w", t.WorkspaceID, err)
	}
	return nil
}

// ClearWorkspaceSSHTarget makes the workspace local again.
func (s *Store) ClearWorkspaceSSHTarget(workspaceID int64) error {
	if _, err := s.db.Exec(`DELETE FROM workspace_ssh_targets WHERE workspace_id = ?`, workspaceID); err != nil {
		return fmt.Errorf("clear workspace ssh target %d: %w", workspaceID, err)
	}
	return nil
}

// TaskSSHTarget is the SSH target bound to one task (#1297). It holds no
// credential of any kind.
type TaskSSHTarget struct {
	TaskID    int64     `json:"taskId"`
	Host      string    `json:"host"`
	User      string    `json:"user,omitempty"`
	Port      int       `json:"port,omitempty"`
	RepoPath  string    `json:"repoPath"`
	Claude    string    `json:"claude,omitempty"`
	CreatedAt time.Time `json:"createdAt"`
}

// GetTaskSSHTarget returns the task's SSH target; ok is false for a local task.
func (s *Store) GetTaskSSHTarget(taskID int64) (t TaskSSHTarget, ok bool, err error) {
	err = s.db.QueryRow(`SELECT task_id, host, user, port, repo_path, claude, created_at
		FROM task_ssh_targets WHERE task_id = ?`, taskID).
		Scan(&t.TaskID, &t.Host, &t.User, &t.Port, &t.RepoPath, &t.Claude, &t.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return TaskSSHTarget{}, false, nil
	}
	if err != nil {
		return TaskSSHTarget{}, false, fmt.Errorf("get task ssh target %d: %w", taskID, err)
	}
	return t, true, nil
}

// SetTaskSSHTarget records the SSH target bound to a task. Callers validate it
// (internal/sshtarget) first.
func (s *Store) SetTaskSSHTarget(t TaskSSHTarget) error {
	if t.CreatedAt.IsZero() {
		t.CreatedAt = time.Now().UTC()
	}
	if _, err := s.db.Exec(`INSERT INTO task_ssh_targets (task_id, host, user, port, repo_path, claude, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(task_id) DO UPDATE SET host = excluded.host, user = excluded.user, port = excluded.port,
			repo_path = excluded.repo_path, claude = excluded.claude`,
		t.TaskID, t.Host, t.User, t.Port, t.RepoPath, t.Claude, t.CreatedAt.UTC()); err != nil {
		return fmt.Errorf("set task ssh target %d: %w", t.TaskID, err)
	}
	return nil
}
