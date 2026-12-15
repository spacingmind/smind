// Package sshtarget runs a task on a Linux machine reached over plain SSH, with
// no smind daemon there (Discussion #1139, issue #1297).
//
// The local daemon stays the single owner of tasks, approvals and history. The
// remote machine only executes: git worktree commands run through a Runner, and
// the agent CLI (claude) runs behind an ssh pipe whose stdio carries the same
// stream the daemon would read from a local CLI, so every permission request
// still arrives at the local daemon's decider.
//
// Credentials are never handled here. Every ssh invocation uses BatchMode, so
// the user's SSH agent and ~/.ssh/config are the only credential source; a
// target stores a host, a user, a port and paths, nothing else. Agent forwarding
// is switched off, so the remote machine cannot use the agent either.
package sshtarget

import (
	"context"
	"fmt"
	"net/url"
	"path"
	"regexp"
	"strconv"
	"strings"
)

// DefaultClaude is the remote agent executable when a target names none. It
// must resolve on the remote non-interactive PATH.
const DefaultClaude = "claude"

// Target names one remote repository reachable over SSH.
type Target struct {
	User string `json:"user,omitempty"`
	Host string `json:"host"`
	Port int    `json:"port,omitempty"`
	// RepoPath is the absolute path of the git repository on the remote host.
	RepoPath string `json:"repoPath"`
	// Claude is the remote Claude Code executable; empty means DefaultClaude.
	Claude string `json:"claude,omitempty"`
}

var (
	hostRe   = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)
	userRe   = regexp.MustCompile(`^[A-Za-z0-9._][A-Za-z0-9._-]*$`)
	claudeRe = regexp.MustCompile(`^[A-Za-z0-9._/+-]+$`)
	shaRe    = regexp.MustCompile(`^[0-9a-f]{7,64}$`)
)

// Validate rejects anything that could be read as an ssh option or reach the
// remote shell unquoted. It is the single gate for stored and parsed targets.
func (t Target) Validate() error {
	if !hostRe.MatchString(t.Host) {
		return fmt.Errorf("ssh target: invalid host %q", t.Host)
	}
	if t.User != "" && !userRe.MatchString(t.User) {
		return fmt.Errorf("ssh target: invalid user %q", t.User)
	}
	if t.Port < 0 || t.Port > 65535 {
		return fmt.Errorf("ssh target: invalid port %d", t.Port)
	}
	if err := checkAbs(t.RepoPath); err != nil {
		return fmt.Errorf("ssh target: repo path: %w", err)
	}
	if t.Claude != "" && !claudeRe.MatchString(t.Claude) {
		return fmt.Errorf("ssh target: invalid claude command %q", t.Claude)
	}
	return nil
}

func checkAbs(p string) error {
	switch {
	case !strings.HasPrefix(p, "/"):
		return fmt.Errorf("%q is not an absolute path", p)
	case strings.ContainsAny(p, "\x00\n\r"):
		return fmt.Errorf("%q has a control character", p)
	}
	return nil
}

// ClaudeCommand is the remote agent executable.
func (t Target) ClaudeCommand() string {
	if t.Claude == "" {
		return DefaultClaude
	}
	return t.Claude
}

// String renders the scp-style form Parse accepts (a non-default port or the
// claude command are not part of it).
func (t Target) String() string {
	dest := t.Host
	if t.User != "" {
		dest = t.User + "@" + dest
	}
	return dest + ":" + t.RepoPath
}

// Parse reads "[user@]host:/abs/path" or "ssh://[user@]host[:port]/abs/path".
func Parse(s string) (Target, error) {
	s = strings.TrimSpace(s)
	var t Target
	if strings.HasPrefix(s, "ssh://") {
		u, err := url.Parse(s)
		if err != nil {
			return Target{}, fmt.Errorf("ssh target: %w", err)
		}
		t.Host, t.RepoPath = u.Hostname(), path.Clean(u.Path)
		if u.User != nil {
			if _, hasPw := u.User.Password(); hasPw {
				return Target{}, fmt.Errorf("ssh target: passwords do not belong in a target; use an SSH agent")
			}
			t.User = u.User.Username()
		}
		if p := u.Port(); p != "" {
			n, err := strconv.Atoi(p)
			if err != nil {
				return Target{}, fmt.Errorf("ssh target: invalid port %q", p)
			}
			t.Port = n
		}
	} else {
		dest, repo, ok := strings.Cut(s, ":")
		if !ok {
			return Target{}, fmt.Errorf("ssh target: want [user@]host:/path or ssh://[user@]host[:port]/path, got %q", s)
		}
		if user, host, ok := strings.Cut(dest, "@"); ok {
			t.User, t.Host = user, host
		} else {
			t.Host = dest
		}
		t.RepoPath = repo
	}
	if err := t.Validate(); err != nil {
		return Target{}, err
	}
	return t, nil
}

// Runner runs one command on a target and returns its stdout. The daemon uses
// ExecRunner; tests inject a fake so no SSH server is ever needed.
type Runner interface {
	Output(ctx context.Context, t Target, remoteCmd string) ([]byte, error)
}

type ctxKey struct{}

// WithTarget marks ctx as a run whose agent executes on t.
func WithTarget(ctx context.Context, t Target) context.Context {
	return context.WithValue(ctx, ctxKey{}, t)
}

// FromContext returns the target a run was marked with.
func FromContext(ctx context.Context) (Target, bool) {
	t, ok := ctx.Value(ctxKey{}).(Target)
	return t, ok
}
