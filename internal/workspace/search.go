package workspace

import (
	"context"
	"fmt"
	"io/fs"
	"path/filepath"
	"strings"

	"github.com/spacingmind/smind/internal/fsutil"
)

var searchIndexFileLimit = 50_000

// In-place tasks use a bounded directory walk, skipping .git and symlinks.
// TaskSearchIndex returns every worktree-relative path eligible for the
// web UI's quick-open (ui-redesign-parity plan, Item 18): everything git
// considers part of this worktree -- tracked files plus anything
// untracked but not gitignored -- via one `git ls-files` invocation.
//
// A client-side walk (repeatedly calling file.list, one directory at a
// time) was the plan's default and was measured against this repo's own
// worktree before reaching for an RPC, per the plan's own rule: ~150
// directories excluding node_modules, ~3,900 including it (this project
// doesn't gitignore it inside web/, since bun vendors there) -- each of
// which would be its own round trip under a client-side walk. One git
// invocation returns the whole list in a single RPC, and `-co
// --exclude-standard` gets gitignore correctness for free (smind doesn't
// parse .gitignore itself; git already does).
func (m *Manager) TaskSearchIndex(id int64) ([]string, error) {
	return m.TaskSearchIndexCtx(context.Background(), id)
}

// TaskSearchIndexCtx is TaskSearchIndex bounded by ctx: a cancelled request
// kills the running git. Git results are cached for searchIndexTTL.
func (m *Manager) TaskSearchIndexCtx(ctx context.Context, id int64) ([]string, error) {
	if m.taskGitless(id) {
		t, err := m.store.GetTask(id)
		if err != nil {
			return nil, err
		}
		if t.WorktreePath == nil {
			return nil, fmt.Errorf("task %d: task has no folder", id)
		}
		return folderSearchIndex(*t.WorktreePath)
	}
	wt, _, err := m.taskWorktree(id)
	if err != nil {
		return nil, err
	}
	ctx, cancel := withGitTimeout(ctx)
	defer cancel()
	paths, err := taskSearchIndexCtx(ctx, wt)
	if err != nil {
		return nil, fmt.Errorf("task search index %d: %w", id, err)
	}
	return paths, nil
}

// taskSearchIndex is TaskSearchIndex's git invocation, factored out so it
// can be tested directly against a bare worktree path the same way
// taskChangedFiles/taskFileDiff are (see git.go).
func taskSearchIndex(worktreePath string) ([]string, error) {
	return taskSearchIndexRun(context.Background(), worktreePath)
}

func taskSearchIndexRun(ctx context.Context, worktreePath string) ([]string, error) {
	out, err := runGitOutputEnvCtx(ctx, worktreePath, nil, "ls-files", "-co", "--exclude-standard", "-z")
	if err != nil {
		return nil, fmt.Errorf("list files: %w", err)
	}
	trimmed := strings.TrimSuffix(out, "\x00")
	if trimmed == "" {
		return []string{}, nil
	}
	return strings.Split(trimmed, "\x00"), nil
}

// folderSearchIndex walks in lexical order without following symlinks.
func folderSearchIndex(dir string) ([]string, error) {
	paths := []string{}
	err := filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if len(paths) >= searchIndexFileLimit {
			return fs.SkipAll
		}
		rel, err := filepath.Rel(dir, path)
		if err != nil {
			return err
		}
		if rel == "." {
			return nil
		}
		if fsutil.IsLink(entry.Type()) {
			return nil
		}
		if entry.IsDir() {
			if entry.Name() == ".git" || strings.Count(filepath.ToSlash(rel), "/")+1 >= 32 {
				return fs.SkipDir
			}
			return nil
		}
		if entry.Type().IsRegular() {
			paths = append(paths, filepath.ToSlash(rel))
		}
		return nil
	})
	return paths, err
}
