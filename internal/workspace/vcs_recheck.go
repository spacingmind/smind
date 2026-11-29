package workspace

import (
	"os"
	"path/filepath"

	"github.com/spacingmind/smind/internal/store"
)

// RecheckVcs notices a .git entry created since a folder was opened. Existing
// in-place tasks keep their identity and path; only future task creation uses
// the workspace's new VCS mode. This check never runs git.
func (m *Manager) RecheckVcs(workspaceID int64) error {
	ws, err := m.store.GetWorkspace(workspaceID)
	if err != nil {
		return err
	}
	if ws.Vcs != store.VcsNone {
		return nil
	}
	if _, err := os.Lstat(filepath.Join(ws.Path, ".git")); err != nil {
		return nil
	}
	return m.store.SetWorkspaceVcs(workspaceID, store.VcsGit)
}
