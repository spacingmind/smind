package workspace

import (
	"errors"

	"github.com/spacingmind/smind/internal/store"
)

// ErrNoVCS identifies operations that require a git repository.
var ErrNoVCS = errors.New("This folder is not tracked with git.")

func taskIsGitless(t store.Task) bool { return t.IsGitless() }

func (m *Manager) workspaceIsGitless(id int64) bool {
	ws, err := m.store.GetWorkspace(id)
	return err == nil && ws.Vcs == store.VcsNone
}

// taskGitless checks persisted task metadata before resolving git-only fields.
func (m *Manager) taskGitless(id int64) bool {
	t, err := m.store.GetTask(id)
	return err == nil && taskIsGitless(t)
}
