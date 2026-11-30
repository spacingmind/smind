package workspace

import (
	"fmt"
	"github.com/spacingmind/smind/internal/realpath"
	"os"
	"path/filepath"
	"strings"

	"github.com/spacingmind/smind/internal/config"
	"github.com/spacingmind/smind/internal/fsutil"
)

// resolveRemovalPath follows symlinks even when cleanup targets a missing
// directory. Resolve the nearest existing ancestor, never ignore other errors.
func resolveRemovalPath(path string) (string, error) {
	if !filepath.IsAbs(path) {
		return "", fmt.Errorf("refuse removal of non-absolute path %q", path)
	}
	resolved, err := realpath.Resolve(path)
	if err == nil {
		return resolved, nil
	}
	if !os.IsNotExist(err) {
		return "", err
	}
	if info, statErr := os.Lstat(path); statErr == nil && fsutil.IsLink(info.Mode()) {
		return "", err
	}
	// Trim one raw component without cleaning away symlink/.. traversal.
	// EvalSymlinks must see the parent as written before we rejoin the leaf.
	trimmed := strings.TrimRight(path, string(filepath.Separator))
	split := strings.LastIndex(trimmed, string(filepath.Separator))
	if split < 0 || trimmed == "" {
		return "", err
	}
	parent := trimmed[:split]
	if parent == "" {
		parent = string(filepath.Separator)
	}
	resolved, err = resolveRemovalPath(parent)
	if err != nil {
		return "", err
	}
	return filepath.Join(resolved, trimmed[split+1:]), nil
}

// assertRemovablePath protects workspace folders and system/data directories.
// It does not depend on task flags or the store; protectedPaths are workspace
// paths. Resolving both sides also protects folders reached through symlinks.
func assertRemovablePath(path string, protectedPaths []string) error {
	resolved, err := resolveRemovalPath(path)
	if err != nil {
		return fmt.Errorf("refuse removal of %q: %w", path, err)
	}
	for _, protected := range protectedPaths {
		workspacePath, err := resolveRemovalPath(protected)
		if err != nil {
			return fmt.Errorf("refuse removal of %q: resolve workspace %q: %w", path, protected, err)
		}
		if sameFolderOrWithin(resolved, workspacePath) || sameFolderOrWithin(workspacePath, resolved) {
			return fmt.Errorf("refuse removal of %q: overlaps workspace %q", path, protected)
		}
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return fmt.Errorf("refuse removal of %q: resolve home: %w", path, err)
	}
	home, err = resolveRemovalPath(home)
	if err != nil {
		return fmt.Errorf("refuse removal of %q: resolve home: %w", path, err)
	}
	if sameFolderOrWithin(resolved, home) || filepath.Dir(resolved) == resolved {
		return fmt.Errorf("refuse removal of %q: root, home, or ancestor", path)
	}
	data, err := resolveRemovalPath(config.Dir())
	if err != nil {
		return fmt.Errorf("refuse removal of %q: resolve data directory: %w", path, err)
	}
	// The worktree exception can never exempt the data folder itself or
	// its ancestors, even if worktrees is a symlink pointing above data.
	if sameFolderOrWithin(resolved, data) {
		return fmt.Errorf("refuse removal of %q: protected data directory", path)
	}
	if sameFolderOrWithin(data, resolved) {
		// Inside the data folder only a worktree under the default root
		// (stored paths survive a root change) may go, never the root itself.
		worktrees, err := resolveRemovalPath(filepath.Join(config.Dir(), "worktrees"))
		if err != nil {
			return fmt.Errorf("refuse removal of %q: resolve worktree root: %w", path, err)
		}
		if sameFolderOrWithin(resolved, worktrees) && sameFolderOrWithin(worktrees, resolved) || !sameFolderOrWithin(worktrees, resolved) {
			return fmt.Errorf("refuse removal of %q: protected data directory", path)
		}
	}
	// Allow list: only a worktree below a known root (default, current,
	// recorded earlier) or a smind throwaway dir under the OS temp dir.
	// Anything else, e.g. an arbitrary path stored in a task row, is refused.
	// The root itself and its ancestors are never below themselves.
	for _, root := range removalRoots() {
		if below(resolved, root, 2) {
			return nil
		}
	}
	if below(resolved, os.TempDir(), 1) {
		return nil
	}
	return fmt.Errorf("refuse removal of %q: not inside a worktree root", path)
}

// below reports whether resolved is at least depth path components under
// root (root resolved first; a root that cannot resolve never matches).
func below(resolved, root string, depth int) bool {
	r, err := resolveRemovalPath(root)
	if err != nil || r == resolved || !sameFolderOrWithin(r, resolved) {
		return false
	}
	rel, err := filepath.Rel(r, resolved)
	if err != nil || strings.HasPrefix(rel, "..") {
		return false
	}
	return len(strings.Split(rel, string(filepath.Separator))) >= depth
}

// assertRemovable does not trust Task.InPlace: every workspace folder and
// its contents remain protected, including workspaces under the worktree root.
func (m *Manager) assertRemovable(path string) error {
	workspaces, err := m.store.ListWorkspaces()
	if err != nil {
		return fmt.Errorf("refuse removal of %q: list workspaces: %w", path, err)
	}
	protected := make([]string, 0, len(workspaces))
	for _, ws := range workspaces {
		protected = append(protected, ws.Path)
	}
	return assertRemovablePath(path, protected)
}
