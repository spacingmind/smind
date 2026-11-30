package workspace

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/spacingmind/smind/internal/config"
)

// worktreesRoot is THE place the task worktree root is decided: every code
// path that builds a worktree path or guards its removal uses it (never a
// raw filepath.Join(config.Dir(), "worktrees")). It reads config.yaml each
// call, so `smind config set worktrees.root` affects new tasks at once. An
// unreadable or invalid config is an error, never a silent default.
func worktreesRoot() (string, error) {
	cfg, err := config.Load()
	if err != nil {
		return "", fmt.Errorf("worktree root: %w", err)
	}
	return cfg.Worktrees.ResolveRoot()
}

// worktreePathFor returns <root>/<workspace-id>/<name>, after ensuring the
// root exists (0700), is writable and is not inside a registered workspace.
// It fails with a clear message and never falls back to another folder.
func (m *Manager) worktreePathFor(workspaceID int64, name string) (string, error) {
	root, err := worktreesRoot()
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(root, 0o700); err != nil {
		return "", fmt.Errorf("worktrees.root %q is not usable: %w", root, err)
	}
	probe, err := os.CreateTemp(root, ".smind-write-check-*")
	if err != nil {
		return "", fmt.Errorf("worktrees.root %q is not writable: %w", root, err)
	}
	probe.Close()
	_ = os.Remove(probe.Name())
	resolved, err := resolveRemovalPath(root)
	if err != nil {
		return "", fmt.Errorf("worktrees.root %q: %w", root, err)
	}
	workspaces, err := m.store.ListWorkspaces()
	if err != nil {
		return "", fmt.Errorf("worktrees.root %q: list workspaces: %w", root, err)
	}
	for _, ws := range workspaces {
		wp, err := resolveRemovalPath(ws.Path)
		if err != nil {
			continue
		}
		if sameFolderOrWithin(wp, resolved) {
			return "", fmt.Errorf("worktrees.root %q is inside workspace %q; pick a folder outside every project", root, ws.Path)
		}
	}
	return filepath.Join(root, fmt.Sprint(workspaceID), name), nil
}
