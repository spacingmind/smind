// Package sshfake is an in-memory sshtarget.Runner for tests: no SSH server,
// no network, no process.
package sshfake

import (
	"context"
	"strings"
	"sync"

	"github.com/spacingmind/smind/internal/sshtarget"
)

// BaseSha is the commit the fake reports for a freshly provisioned worktree.
const BaseSha = "0123456789abcdef0123456789abcdef01234567"

// Call is one command the code under test sent to the "remote" host.
type Call struct {
	Target sshtarget.Target
	Cmd    string
}

// Runner answers worktree creation with BaseSha and a diff command with Diff;
// Err, when set, fails every call.
type Runner struct {
	Diff string
	Err  error

	mu    sync.Mutex
	calls []Call
}

// Output implements sshtarget.Runner.
func (r *Runner) Output(_ context.Context, t sshtarget.Target, cmd string) ([]byte, error) {
	r.mu.Lock()
	r.calls = append(r.calls, Call{Target: t, Cmd: cmd})
	r.mu.Unlock()
	if r.Err != nil {
		return nil, r.Err
	}
	switch {
	case strings.Contains(cmd, "diff --no-ext-diff"):
		return []byte(r.Diff), nil
	case strings.Contains(cmd, "rev-parse HEAD"):
		return []byte(BaseSha + "\n"), nil
	}
	return nil, nil
}

// Calls returns the commands received so far.
func (r *Runner) Calls() []Call {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]Call(nil), r.calls...)
}
