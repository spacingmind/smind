package store

import (
	"fmt"
	"strings"
	"time"
)

func (s *Store) CreateAgentWorkspace(path, title, runID string) (Workspace, error) {
	return s.createWorkspace(path, title, "hard", VcsGit, "run:"+runID)
}

func (w Workspace) AgentCreated() bool {
	return strings.HasPrefix(w.CreatedByClient, "run:") && w.CreatedByClient != "run:"
}

func (s *Store) RenameWorkspace(id int64, title string) (Workspace, error) {
	title = strings.TrimSpace(title)
	if title == "" {
		return Workspace{}, fmt.Errorf("workspace title is required")
	}
	if _, err := s.db.Exec(`UPDATE workspaces SET title = ?, updated_at = ? WHERE id = ?`, title, time.Now().UTC(), id); err != nil {
		return Workspace{}, fmt.Errorf("rename workspace: %w", err)
	}
	return s.GetWorkspace(id)
}
