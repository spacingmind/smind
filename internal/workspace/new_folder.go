package workspace

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/spacingmind/smind/internal/fsutil"
	"github.com/spacingmind/smind/internal/realpath"
	"github.com/spacingmind/smind/internal/store"
)

// NewFolder describes a new directory to create and register as a workspace.
// Omitting Git defaults to false (a plain folder without git); the UI checkbox
// defaults to true (ADR-0063 choice 7).
type NewFolder struct {
	Parent string `json:"parent"`
	Name   string `json:"name"`
	Git    bool   `json:"git"`
}

func validateNewFolderName(name string) error {
	if name == "" {
		return fmt.Errorf("folder name is required")
	}
	if name == "." || name == ".." || strings.ContainsAny(name, "/\\\x00") || strings.TrimSpace(name) != name {
		return fmt.Errorf("folder name %q must be a single path segment without surrounding whitespace", name)
	}
	return nil
}

// newFolderGitEnv returns a copy of the process environment stripped of
// repository/index/object/template selectors so `git init` and the initial
// empty commit cannot be redirected into another repository or a hostile
// template, and sets GIT_CEILING_DIRECTORIES to the parent of target.
func newFolderGitEnv(target string) []string {
	stripped := map[string]bool{
		"GIT_DIR":                          true,
		"GIT_WORK_TREE":                    true,
		"GIT_COMMON_DIR":                   true,
		"GIT_INDEX_FILE":                   true,
		"GIT_OBJECT_DIRECTORY":             true,
		"GIT_ALTERNATE_OBJECT_DIRECTORIES": true,
		"GIT_TEMPLATE_DIR":                 true,
		"GIT_CEILING_DIRECTORIES":          true,
		"GIT_DISCOVERY_ACROSS_FILESYSTEM":  true,
	}
	base := os.Environ()
	out := make([]string, 0, len(base)+1)
	for _, entry := range base {
		key, _, _ := strings.Cut(entry, "=")
		if stripped[key] {
			continue
		}
		out = append(out, entry)
	}
	return append(out, "GIT_CEILING_DIRECTORIES="+filepath.Dir(target))
}

var initNewFolderGit = defaultInitNewFolderGit

func defaultInitNewFolderGit(target string) error {
	ctx := context.Background() // Daemon initiated: never inherit a human git context.
	env := newFolderGitEnv(target)
	if _, err := runGitOutputEnvCtx(ctx, target, env, "init", "--template="); err != nil {
		return err
	}
	args := []string{}
	for _, field := range []struct{ key, fallback string }{{"user.name", "sMind"}, {"user.email", "smind@local"}} {
		out, err := runGitOutputEnvCtx(ctx, target, env, "config", "--get", field.key)
		if err != nil {
			var exit *exec.ExitError
			if !errors.As(err, &exit) || exit.ExitCode() != 1 {
				return err
			}
		}
		if strings.TrimSpace(out) == "" {
			args = append(args, "-c", field.key+"="+field.fallback)
		}
	}
	_, err := runGitOutputEnvCtx(ctx, target, env, append(args, "commit", "--allow-empty", "-m", "Initial commit")...)
	return err
}

// CreateWorkspaceWithNewFolder owns only the newly made directory and its git
// metadata, anchored to open directory handles so rollback cannot follow a
// replaced target or ancestor. Rollback leaves unexpected files intact and
// removes any partial workspace row.
func (m *Manager) CreateWorkspaceWithNewFolder(nf NewFolder, title, routingPolicy string, accountIDs []int64) (w store.Workspace, err error) {
	if err = validateNewFolderName(nf.Name); err != nil {
		return w, err
	}
	if nf.Parent == "" || strings.ContainsRune(nf.Parent, '\x00') || !filepath.IsAbs(nf.Parent) {
		return w, fmt.Errorf("parent folder %q must be an absolute directory path without NUL", nf.Parent)
	}
	parent, err := realpath.Resolve(nf.Parent)
	if err != nil {
		return w, fmt.Errorf("parent folder: %w", err)
	}
	info, err := os.Stat(parent)
	if err != nil {
		return w, fmt.Errorf("parent folder: %w", err)
	}
	if !info.IsDir() {
		return w, fmt.Errorf("parent folder %q is not a directory", nf.Parent)
	}
	parentRoot, err := os.OpenRoot(parent)
	if err != nil {
		return w, fmt.Errorf("parent folder: %w", err)
	}
	defer func() { _ = parentRoot.Close() }()

	target := filepath.Join(parent, nf.Name)
	vcs := store.VcsNone
	if nf.Git {
		vcs = store.VcsGit
	}
	if err = m.checkNewFolderOverlap(target, vcs); err != nil {
		return w, err
	}
	if _, statErr := parentRoot.Lstat(nf.Name); statErr == nil || errors.Is(statErr, os.ErrExist) {
		return w, fmt.Errorf("folder %q already exists", target)
	} else if !errors.Is(statErr, os.ErrNotExist) {
		return w, statErr
	}
	if err = parentRoot.Mkdir(nf.Name, 0o755); err != nil {
		if errors.Is(err, os.ErrExist) {
			return w, fmt.Errorf("folder %q already exists", target)
		}
		return w, fmt.Errorf("create folder: %w", err)
	}
	createdInfo, statErr := parentRoot.Lstat(nf.Name)
	if statErr != nil {
		return w, fmt.Errorf("stat created folder: %w", statErr)
	}
	targetRoot, openErr := parentRoot.OpenRoot(nf.Name)
	if openErr != nil {
		_ = parentRoot.Remove(nf.Name)
		return w, fmt.Errorf("open created folder: %w", openErr)
	}
	rootInfo, rootStatErr := targetRoot.Stat(".")
	if rootStatErr != nil || !os.SameFile(createdInfo, rootInfo) {
		_ = targetRoot.Close()
		return w, fmt.Errorf("created folder %q changed unexpectedly", target)
	}

	gitStarted := false
	var createdID int64
	defer func() {
		if err == nil {
			_ = targetRoot.Close()
			return
		}
		if createdID != 0 {
			if deleteErr := m.store.DeleteWorkspace(createdID); deleteErr != nil {
				err = errors.Join(err, fmt.Errorf("rollback workspace: %w", deleteErr))
			}
		}
		if cleanupErr := cleanupNewFolder(parentRoot, targetRoot, nf.Name, createdInfo, gitStarted); cleanupErr != nil {
			err = errors.Join(err, fmt.Errorf("rollback folder: %w", cleanupErr))
		}
	}()
	if nf.Git {
		gitStarted = true
		if err = initNewFolderGit(target); err != nil {
			return store.Workspace{}, fmt.Errorf("initialize git: %w", err)
		}
		gitInfo, gitErr := targetRoot.Lstat(".git")
		if gitErr != nil || fsutil.IsLink(gitInfo.Mode()) || !gitInfo.IsDir() {
			return store.Workspace{}, fmt.Errorf("initialize git: expected local .git directory in %q", target)
		}
	}
	// Verify the created directory was not substituted before registration.
	curInfo, curErr := parentRoot.Lstat(nf.Name)
	if curErr != nil || fsutil.IsLink(curInfo.Mode()) || !curInfo.IsDir() || !os.SameFile(createdInfo, curInfo) {
		return store.Workspace{}, fmt.Errorf("created folder %q changed unexpectedly", target)
	}
	// Recheck forbidden folders and overlaps after creation, including symlink identity.
	real, resolvedVcs, err := resolveWorkspaceFolder(target)
	if err != nil {
		return w, err
	}
	if realInfo, realStatErr := os.Lstat(real); realStatErr != nil || !os.SameFile(createdInfo, realInfo) {
		return store.Workspace{}, fmt.Errorf("created folder %q changed unexpectedly", target)
	}
	if nf.Git && resolvedVcs != store.VcsGit {
		return store.Workspace{}, fmt.Errorf("initialize git: %q is not a git repository", real)
	}
	if err = m.checkNewFolderOverlap(real, resolvedVcs); err != nil {
		return w, err
	}
	if strings.TrimSpace(title) == "" {
		title = nf.Name
	}
	w, err = m.store.CreateWorkspaceWithVcs(real, title, routingPolicy, resolvedVcs)
	if err != nil {
		return store.Workspace{}, fmt.Errorf("create workspace: %w", err)
	}
	createdID = w.ID
	for _, id := range accountIDs {
		if err = m.store.AddWorkspaceAccount(w.ID, id); err != nil {
			return store.Workspace{}, fmt.Errorf("add workspace account %d: %w", id, err)
		}
	}
	if n := m.getNotifier(); n != nil {
		n.NotifyWorkspaceCreated(w)
	}
	return w, nil
}

func (m *Manager) checkNewFolderOverlap(path, vcs string) error {
	existing, err := m.store.ListWorkspaces()
	if err != nil {
		return fmt.Errorf("create workspace: list workspaces: %w", err)
	}
	for _, ws := range existing {
		if vcs == store.VcsGit && ws.Vcs != store.VcsNone {
			continue
		}
		if sameFolderOrWithin(ws.Path, path) || sameFolderOrWithin(path, ws.Path) {
			return &FolderRefusedError{Path: path, Reason: "this folder is already a project, or is inside or contains another project"}
		}
	}
	return nil
}

func cleanupNewFolder(parentRoot, targetRoot *os.Root, name string, createdInfo os.FileInfo, gitStarted bool) error {
	defer func() {
		if targetRoot != nil {
			_ = targetRoot.Close()
		}
	}()
	curInfo, err := parentRoot.Lstat(name)
	if err != nil {
		return err
	}
	if fsutil.IsLink(curInfo.Mode()) || !curInfo.IsDir() || !os.SameFile(createdInfo, curInfo) {
		return fmt.Errorf("refusing rollback: folder %q was replaced", name)
	}
	if gitStarted && targetRoot != nil {
		gitInfo, statErr := targetRoot.Lstat(".git")
		switch {
		case errors.Is(statErr, os.ErrNotExist):
		case statErr != nil:
			return statErr
		case fsutil.IsLink(gitInfo.Mode()):
			return fmt.Errorf("refusing to remove link %q", ".git")
		case !gitInfo.IsDir():
			return fmt.Errorf("refusing to remove non-directory %q", ".git")
		default:
			if err := targetRoot.RemoveAll(".git"); err != nil {
				return err
			}
		}
	}
	if targetRoot != nil {
		_ = targetRoot.Close()
		targetRoot = nil
	}
	curInfo, err = parentRoot.Lstat(name)
	if err != nil {
		return err
	}
	if fsutil.IsLink(curInfo.Mode()) || !curInfo.IsDir() || !os.SameFile(createdInfo, curInfo) {
		return fmt.Errorf("refusing rollback: folder %q was replaced", name)
	}
	return parentRoot.Remove(name)
}
