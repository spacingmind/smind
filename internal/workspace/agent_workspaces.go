package workspace

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/spacingmind/smind/internal/store"
)

func isGitCheckout(path string) bool {
	if !looksLikeGitEntry(filepath.Join(path, ".git")) {
		return false
	}
	ctx, cancel := withGitTimeout(context.Background())
	defer cancel()
	root, err := runGitOutputEnvCtx(ctx, path, newFolderGitEnv(path), "rev-parse", "--show-toplevel")
	return err == nil && filepath.Clean(strings.TrimSuffix(root, "\n")) == path
}

func (m *Manager) CreateAgentWorkspace(path, title, runID string) (store.Workspace, error) {
	if runID == "" || strings.TrimSpace(title) == "" {
		return store.Workspace{}, fmt.Errorf("run and workspace title are required")
	}
	return m.createWorkspace(path, strings.TrimSpace(title), "hard", nil, runID)
}

// RemoveWorkspaceEntry leaves worktrees, scratch folders and attachments alone.
func (m *Manager) RemoveWorkspaceEntry(id int64, tasks []store.Task) (DeleteSummary, error) {
	spaces, err := m.store.ListSpacesByWorkspace(id)
	if err != nil {
		return DeleteSummary{}, err
	}
	return m.deleteWorkspaceEntries(id, tasks, len(spaces), false)
}
