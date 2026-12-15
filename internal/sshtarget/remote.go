package sshtarget

import (
	"context"
	"fmt"
	"path"
	"strings"
)

// linuxOnly makes a non-Linux target fail with a clear message: the first scope
// is Linux targets.
const linuxOnly = `[ "$(uname -s)" = Linux ] || { echo "smind: SSH targets support Linux hosts only" >&2; exit 3; }`

// Worktree is a task worktree created on the remote machine.
type Worktree struct {
	Path    string
	Branch  string
	BaseSha string
}

// WorktreePath is where a task's worktree lives on the remote host: next to the
// repository's parent, never inside the repository.
func WorktreePath(t Target, name string) string {
	return path.Join(path.Dir(t.RepoPath), ".smind-worktrees", path.Base(t.RepoPath), name)
}

// Provision creates branch as a new worktree of the remote repository.
func Provision(ctx context.Context, r Runner, t Target, name, branch string) (Worktree, error) {
	if err := t.Validate(); err != nil {
		return Worktree{}, err
	}
	if name == "" || strings.ContainsAny(name, "/\x00\n") || name == "." || name == ".." {
		return Worktree{}, fmt.Errorf("ssh worktree: invalid name %q", name)
	}
	wt := WorktreePath(t, name)
	cmd := linuxOnly + " && mkdir -p " + Quote(path.Dir(wt)) +
		" && git -C " + Quote(t.RepoPath) + " worktree add -q -b " + Quote(branch) + " " + Quote(wt) + " HEAD" +
		" && git -C " + Quote(wt) + " rev-parse HEAD"
	out, err := r.Output(ctx, t, cmd)
	if err != nil {
		return Worktree{}, fmt.Errorf("ssh worktree: %w", err)
	}
	sha := strings.TrimSpace(string(out))
	if !shaRe.MatchString(sha) {
		return Worktree{}, fmt.Errorf("ssh worktree: unexpected rev-parse output %q", sha)
	}
	return Worktree{Path: wt, Branch: branch, BaseSha: sha}, nil
}

// Diff reads the worktree's changes since baseSha back over SSH, including
// files the agent created (marked intent-to-add so git diff lists them).
func Diff(ctx context.Context, r Runner, t Target, worktree, baseSha string) (string, error) {
	if err := t.Validate(); err != nil {
		return "", err
	}
	if err := checkAbs(worktree); err != nil {
		return "", fmt.Errorf("ssh diff: %w", err)
	}
	if !shaRe.MatchString(baseSha) {
		return "", fmt.Errorf("ssh diff: invalid base %q", baseSha)
	}
	cmd := "cd " + Quote(worktree) + " && git add -N . >/dev/null" +
		" && git -c core.fsmonitor=false -c diff.external= diff --no-ext-diff --no-textconv --no-color " + baseSha
	out, err := r.Output(ctx, t, cmd)
	if err != nil {
		return "", fmt.Errorf("ssh diff: %w", err)
	}
	return string(out), nil
}

// Remove checkpoints a task's remote worktree onto its branch (everything the
// agent left, committed) and then removes the worktree. The branch stays, so no
// work is lost; only the directory goes.
func Remove(ctx context.Context, r Runner, t Target, worktree string) error {
	if err := t.Validate(); err != nil {
		return err
	}
	if err := checkAbs(worktree); err != nil {
		return fmt.Errorf("ssh remove: %w", err)
	}
	cmd := "if [ -d " + Quote(worktree) + " ]; then cd " + Quote(worktree) + " && git add -A >/dev/null" +
		" && git -c user.name=smind -c user.email=smind@localhost commit -q --no-verify --allow-empty -m 'smind checkpoint'" +
		" && git -C " + Quote(t.RepoPath) + " worktree remove --force " + Quote(worktree) + "; fi"
	if _, err := r.Output(ctx, t, cmd); err != nil {
		return fmt.Errorf("ssh remove: %w", err)
	}
	return nil
}
