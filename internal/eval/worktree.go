package eval

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/spacingmind/smind/internal/gitsafe"
)

// GitWorktrees gives each case a detached `git worktree` of Base under Root,
// a directory the eval owns. Root must be outside every workspace; it is
// never a path of the repository itself, so eval runs cannot touch the normal
// checkout. Close removes the worktree.
type GitWorktrees struct {
	Repo string // a git repository to branch the worktrees from
	Root string // eval-owned directory that holds the worktrees
}

// Open creates <Root>/<unique>-<name> from base (HEAD when empty).
func (g GitWorktrees) Open(ctx context.Context, name, base string) (Sandbox, error) {
	if !idRe.MatchString(name) {
		return Sandbox{}, fmt.Errorf("unsafe worktree name %q", name)
	}
	if base == "" {
		base = "HEAD"
	}
	if err := os.MkdirAll(g.Root, 0o700); err != nil {
		return Sandbox{}, err
	}
	dir, err := os.MkdirTemp(g.Root, name+"-")
	if err != nil {
		return Sandbox{}, err
	}
	// MkdirTemp made the directory; git wants to create it.
	if err := os.Remove(dir); err != nil {
		return Sandbox{}, err
	}
	if out, err := g.git(ctx, "worktree", "add", "--detach", dir, base); err != nil {
		return Sandbox{}, fmt.Errorf("git worktree add: %w: %s", err, strings.TrimSpace(out))
	}
	abs, aerr := filepath.EvalSymlinks(dir)
	if aerr != nil {
		abs = dir
	}
	return Sandbox{Dir: abs, Close: func() {
		_, _ = g.git(context.Background(), "worktree", "remove", "--force", abs)
	}}, nil
}

func (g GitWorktrees) git(ctx context.Context, args ...string) (string, error) {
	// Daemon-started git: stripped-mode overrides, scrubbed environment.
	argv, err := gitsafe.StrippedArgs(ctx, g.Repo, append([]string{"-C", g.Repo}, args...)...)
	if err != nil {
		return "", err
	}
	cmd := exec.CommandContext(ctx, "git", argv...)
	cmd.Env = gitsafe.StrippedEnv(nil)
	out, err := cmd.CombinedOutput()
	return string(out), err
}
