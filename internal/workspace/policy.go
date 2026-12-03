package workspace

import "github.com/spacingmind/smind/internal/store"

// GetWorkspacePolicy returns the workspace's run-start policy (issue #1137).
func (m *Manager) GetWorkspacePolicy(workspaceID int64) (store.WorkspacePolicy, error) {
	return m.store.GetWorkspacePolicy(workspaceID)
}

// SetWorkspacePolicy replaces the workspace's run-start policy (issue #1137).
func (m *Manager) SetWorkspacePolicy(workspaceID int64, p store.WorkspacePolicy) (store.WorkspacePolicy, error) {
	return m.store.SetWorkspacePolicy(workspaceID, p)
}
