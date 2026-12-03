package wsapi

import "github.com/spacingmind/smind/internal/store"

type workspaceVCSReader interface {
	GetWorkspace(int64) (store.Workspace, error)
}

// taskHasNoVCS keeps task callers from invoking directory-only git helpers.
func taskHasNoVCS(src workspaceVCSReader, t store.Task) bool {
	if t.IsGitless() {
		return true
	}
	ws, err := src.GetWorkspace(t.WorkspaceID)
	return err == nil && ws.Vcs == store.VcsNone
}
