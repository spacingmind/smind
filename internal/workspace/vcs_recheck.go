package workspace

import (
	"bufio"
	"io"
	"os"
	"path/filepath"
	"strings"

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
	if !looksLikeGitEntry(filepath.Join(ws.Path, ".git")) {
		return nil
	}
	return m.store.SetWorkspaceVcs(workspaceID, store.VcsGit)
}

// looksLikeGitEntry accepts a `.git` directory holding a HEAD file, or a
// regular file whose first line starts with "gitdir:". Anything else (an
// empty entry, a directory with no HEAD) is not a repository. It never runs git.
func looksLikeGitEntry(path string) bool {
	info, err := os.Lstat(path)
	if err != nil {
		return false
	}
	switch {
	case info.IsDir():
		head, err := os.Lstat(filepath.Join(path, "HEAD"))
		return err == nil && head.Mode().IsRegular()
	case info.Mode().IsRegular():
		f, err := os.Open(path)
		if err != nil {
			return false
		}
		defer f.Close()
		line, _ := bufio.NewReader(io.LimitReader(f, 4096)).ReadString('\n')
		return strings.HasPrefix(line, "gitdir:")
	}
	return false
}
