package workspace

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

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
	// Use the resolved root: a symlinked root retargeted later must not
	// redirect a stored path.
	if err := recordRoot(resolved); err != nil {
		return "", err
	}
	return filepath.Join(resolved, fmt.Sprint(workspaceID), name), nil
}

// rootsFile lists every worktree root this install has created a task under,
// one resolved absolute path per line (append-only). It keeps worktrees of an
// earlier custom root removable after `worktrees.root` changes, without the
// guard accepting arbitrary paths.
func rootsFile() string { return filepath.Join(config.Dir(), "worktree-roots") }

func recordRoot(resolved string) error {
	known := readRecordedRoots()
	for _, k := range known {
		if k == resolved {
			return nil
		}
	}
	f, err := os.OpenFile(rootsFile(), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return fmt.Errorf("record worktree root: %w", err)
	}
	defer f.Close()
	_, err = fmt.Fprintln(f, resolved)
	return err
}

func readRecordedRoots() []string {
	data, err := os.ReadFile(rootsFile())
	if err != nil {
		return nil
	}
	var out []string
	for _, line := range strings.Split(string(data), "\n") {
		if line = strings.TrimSpace(line); filepath.IsAbs(line) {
			out = append(out, line)
		}
	}
	return out
}

// removalRoots is the allow list of the removal guard: a path may be deleted
// only strictly below (at least <root>/<id>/<name>) one of these, or strictly
// below the OS temp dir (throwaway dirs smind makes itself). The default root
// and the recorded roots always count; the current configured root counts when
// the config loads (a broken config does not block the others).
func removalRoots() []string {
	roots := []string{filepath.Join(config.Dir(), "worktrees")}
	if r, err := worktreesRoot(); err == nil {
		roots = append(roots, r)
	}
	return append(roots, readRecordedRoots()...)
}
