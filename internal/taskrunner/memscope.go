package taskrunner

import (
	"context"
	"os"
	"path/filepath"

	"github.com/spacingmind/smind/internal/crash"
	"github.com/spacingmind/smind/internal/memscope"
)

// WithMemoryScopes makes every agent run's process tree start in its own
// systemd user scope with the manager's memory caps (runs.memoryMax and
// runs.swapMax, #1141). Nil, or a host that cannot enforce the caps, starts
// runs exactly as before.
func WithMemoryScopes(m *memscope.Manager) Option {
	return func(r *Runner) { r.memScopes = m }
}

// MemoryScopes is the manager set by WithMemoryScopes (nil when none), so
// terminals share the same caps and the same one-time host check.
func (r *Runner) MemoryScopes() *memscope.Manager { return r.memScopes }

type memScopeKey struct{}

// withMemScope carries a turn's scope to the provider launch below RunPrompt.
func withMemScope(ctx context.Context, s *memscope.Scope) context.Context {
	if s == nil {
		return ctx
	}
	return context.WithValue(ctx, memScopeKey{}, s)
}

// memScopeFrom is the turn's scope; nil (every Scope method a no-op) when
// the run has no cap.
func memScopeFrom(ctx context.Context) *memscope.Scope {
	s, _ := ctx.Value(memScopeKey{}).(*memscope.Scope)
	return s
}

// endMemScope settles a turn's scope: a failed turn whose scope the kernel
// killed at its cap becomes a *memscope.LimitError (failure class
// memory_limit); a clean turn's scope is cleared in the background.
func endMemScope(s *memscope.Scope, err error) error {
	if s == nil {
		return err
	}
	if err != nil {
		return s.Finish(err)
	}
	crash.Go("taskrunner.memscope.cleanup", s.Cleanup)
	return nil
}

// claudeScopedLaunch is the CLI path and env that start the Claude CLI at
// target inside the turn's scope: the SDK takes only a program path, so the
// path is smind itself as a launcher (memscope.MaybeExec). An empty target
// is found the way the SDK finds it. ("", nil, nil) means start the CLI as
// before: no scope, or no CLI to find (the SDK then reports that itself).
func claudeScopedLaunch(scope *memscope.Scope, target string, lookPath func(string) (string, error)) (cliPath string, env []string, err error) {
	if scope == nil {
		return "", nil, nil
	}
	if target == "" {
		target = discoverClaudeCLI(lookPath)
	}
	if target == "" {
		return "", nil, nil
	}
	return scope.Launcher(target)
}

// discoverClaudeCLI mirrors the SDK's own discovery: PATH first, then the
// well-known install locations. "" when none has it.
func discoverClaudeCLI(lookPath func(string) (string, error)) string {
	if p, err := lookPath("claude"); err == nil {
		if abs, err := filepath.Abs(p); err == nil {
			return abs
		}
		return p
	}
	home, _ := os.UserHomeDir()
	candidates := []string{"/usr/local/bin/claude"}
	if home != "" {
		for _, rel := range []string{".npm-global/bin/claude", ".local/bin/claude", "node_modules/.bin/claude", ".yarn/bin/claude", ".claude/local/claude"} {
			candidates = append(candidates, filepath.Join(home, rel))
		}
	}
	for _, p := range candidates {
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p
		}
	}
	return ""
}
