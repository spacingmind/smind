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
type NewFolder struct {
	Parent string `json:"parent"`
	Name   string `json:"name"`
	Git    bool   `json:"git"`
}

func validateNewFolderName(name string) error {
	if name == "" || name == "." || name == ".." || strings.ContainsAny(name, "/\\\x00") || strings.TrimSpace(name) != name {
		return fmt.Errorf("folder name %q must be a single path segment without surrounding whitespace", name)
	}
	return nil
}

var initNewFolderGit = defaultInitNewFolderGit

func defaultInitNewFolderGit(target string) error {
	ctx := context.Background() // Daemon initiated: never inherit a human git context.
	if err := runGitCtx(ctx, target, "init"); err != nil {
		return err
	}
	args := []string{}
	for _, field := range []struct{ key, fallback string }{{"user.name", "sMind"}, {"user.email", "smind@local"}} {
		out, err := runGitOutputEnvCtx(ctx, target, nil, "config", "--get", field.key)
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
	return runGitCtx(ctx, target, append(args, "commit", "--allow-empty", "-m", "Initial commit")...)
}

// CreateWorkspaceWithNewFolder owns only the newly made directory and its git
// metadata. Rollback leaves unexpected files intact and removes any partial row.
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
	target := filepath.Join(parent, nf.Name)
	vcs := store.VcsNone
	if nf.Git {
		vcs = store.VcsGit
	}
	if err = m.checkNewFolderOverlap(target, vcs); err != nil {
		return w, err
	}
	if _, statErr := os.Lstat(target); statErr == nil || errors.Is(statErr, os.ErrExist) {
		return w, fmt.Errorf("folder %q already exists", target)
	} else if !errors.Is(statErr, os.ErrNotExist) {
		return w, statErr
	}
	if err = os.Mkdir(target, 0o755); err != nil {
		if errors.Is(err, os.ErrExist) {
			return w, fmt.Errorf("folder %q already exists", target)
		}
		return w, fmt.Errorf("create folder: %w", err)
	}
	gitStarted := false
	var createdID int64
	defer func() {
		if err == nil {
			return
		}
		if createdID != 0 {
			if deleteErr := m.store.DeleteWorkspace(createdID); deleteErr != nil {
				err = errors.Join(err, fmt.Errorf("rollback workspace: %w", deleteErr))
			}
		}
		if cleanupErr := cleanupNewFolder(target, gitStarted); cleanupErr != nil {
			err = errors.Join(err, fmt.Errorf("rollback folder: %w", cleanupErr))
		}
	}()
	if nf.Git {
		gitStarted = true
		if err = initNewFolderGit(target); err != nil {
			return store.Workspace{}, fmt.Errorf("initialize git: %w", err)
		}
	}
	// Recheck forbidden folders and overlaps after creation, including symlink identity.
	real, vcs, err := resolveWorkspaceFolder(target)
	if err != nil {
		return w, err
	}
	if err = m.checkNewFolderOverlap(real, vcs); err != nil {
		return w, err
	}
	if strings.TrimSpace(title) == "" {
		title = nf.Name
	}
	w, err = m.store.CreateWorkspaceWithVcs(real, title, routingPolicy, vcs)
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

func cleanupNewFolder(target string, gitStarted bool) error {
	if gitStarted {
		gitDir := filepath.Join(target, ".git")
		info, err := os.Lstat(gitDir)
		switch {
		case errors.Is(err, os.ErrNotExist):
		case err != nil:
			return err
		case fsutil.IsLink(info.Mode()):
			return fmt.Errorf("refusing to remove link %q", gitDir)
		case !info.IsDir():
			return fmt.Errorf("refusing to remove non-directory %q", gitDir)
		default:
			if err := os.RemoveAll(gitDir); err != nil {
				return err
			}
		}
	}
	return os.Remove(target)
}
