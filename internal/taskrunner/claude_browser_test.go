package taskrunner

import (
	"context"
	"errors"
	"sync"
	"testing"

	claudecode "github.com/spacingmind/claude-agent-sdk-go"
	"github.com/spacingmind/smind/internal/providers"
)

// pidClaude wraps a real (fake-CLI) client and reports a pid, like the SDK's
// Client.PID does from v0.4.3.
type pidClaude struct {
	claudeBackend
	pid int
}

func (p pidClaude) PID() int { return p.pid }

type pendingSpy struct {
	mu                     sync.Mutex
	opened, bound, revoked int
	boundPID               int
	bindErr                error
	openErr                error
	order                  []string
}

func (s *pendingSpy) policy() *McpPolicy {
	return &McpPolicy{Additive: true, Browser: &BrowserPolicy{
		Env: browserEnv(),
		OpenPending: func() (string, func(int) error, error) {
			s.mu.Lock()
			defer s.mu.Unlock()
			s.opened++
			s.order = append(s.order, "open")
			if s.openErr != nil {
				return "", nil, s.openErr
			}
			return "/run/sock/pending.sock", func(pid int) error {
				s.mu.Lock()
				defer s.mu.Unlock()
				s.bound++
				s.boundPID = pid
				s.order = append(s.order, "bind")
				return s.bindErr
			}, nil
		},
		Revoke: func() { s.mu.Lock(); s.revoked++; s.mu.Unlock() },
	}}
}

// A client that reports no pid (pid 0), or a bind the hub refuses, closes the
// socket: the row must not stay reachable by anyone.
func TestClaudePath_NoPIDOrARefusedBindClosesTheSocket(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		pid     int
		bindErr error
	}{
		"pid zero":     {0, errors.New("the agent's process id is unknown")},
		"bind refused": {4242, errors.New("cannot read the process")},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			wm, task := newTestTask(t, "")
			r := claudeNativeRunner(t, wm)
			r.claudeReportsPID = true
			inner := r.newClaudeClient
			r.newClaudeClient = func(wt string, opts ...claudecode.Option) (claudeBackend, error) {
				c, err := inner(wt, opts...)
				if err != nil {
					return nil, err
				}
				return pidClaude{claudeBackend: c, pid: tc.pid}, nil
			}
			spy := &pendingSpy{bindErr: tc.bindErr}
			ctx := WithRunContract(context.Background(), RunContract{Mcp: spy.policy()})
			events := make(chan Event)
			errCh := make(chan error, 1)
			go func() {
				errCh <- r.RunPrompt(ctx, task.ID, task.ID, ProviderClaudeNative, "hi", nil, PermissionSettings{}, "", testClaudeModel, events)
			}()
			got := drainEvents(events)
			if err := <-errCh; err != nil {
				t.Fatalf("the run itself goes on: %v", err)
			}
			spy.mu.Lock()
			defer spy.mu.Unlock()
			if spy.revoked != 1 {
				t.Fatalf("the socket is closed when it cannot be bound: revoked=%d", spy.revoked)
			}
			noted := false
			for _, e := range got {
				if e.Type == EventTypeSessionNote && e.Text == "the browser could not be bound to this agent, so its browser tools will not work in this run" {
					noted = true
				}
			}
			if !noted {
				t.Fatal("the person is told on the timeline")
			}
		})
	}
}

// A CLI that never started revokes the socket opened for its row.
func TestClaudePath_ASpawnFailureClosesThePendingSocket(t *testing.T) {
	t.Parallel()
	wm, task := newTestTask(t, "")
	r := claudeNativeRunner(t, wm)
	r.claudeReportsPID = true
	r.newClaudeClient = func(string, ...claudecode.Option) (claudeBackend, error) { return nil, errors.New("no cli") }
	spy := &pendingSpy{}
	ctx := WithRunContract(context.Background(), RunContract{Mcp: spy.policy()})
	events := make(chan Event)
	errCh := make(chan error, 1)
	go func() {
		errCh <- r.RunPrompt(ctx, task.ID, task.ID, ProviderClaudeNative, "hi", nil, PermissionSettings{}, "", testClaudeModel, events)
	}()
	_ = drainEvents(events)
	if err := <-errCh; err == nil {
		t.Fatal("a failed spawn is an error")
	}
	spy.mu.Lock()
	defer spy.mu.Unlock()
	if spy.revoked != 1 {
		t.Fatalf("the unbound socket must be closed: %d", spy.revoked)
	}
}

// The pinned SDK reports the CLI's pid, so a runner built with New turns the
// claude path's browser on (the compile-time assertion in claude_pid.go guards the
// method; this guards the default).
func TestClaudeRunnerReportsPIDWithThePinnedSDK(t *testing.T) {
	t.Parallel()
	if !New(nil).claudeReportsPID {
		t.Fatal("with the SDK pinned at v0.4.3 or later the claude path binds the browser socket to the CLI's pid")
	}
}

// The REAL client (the SDK's own, started against the fake CLI) reports a pid that
// is the CLI process, through the same type assertion the runner uses.
func TestClaudePath_TheRealClientReportsItsCLIsPID(t *testing.T) {
	t.Parallel()
	wm, task := newTestTask(t, "")
	r := claudeNativeRunner(t, wm)
	inner := r.newClaudeClient
	got := make(chan int, 1)
	r.newClaudeClient = func(wt string, opts ...claudecode.Option) (claudeBackend, error) {
		c, err := inner(wt, opts...)
		if err != nil {
			return nil, err
		}
		if p, ok := c.(interface{ PID() int }); ok {
			got <- p.PID()
		} else {
			got <- -1
		}
		return c, nil
	}
	events := make(chan Event)
	errCh := make(chan error, 1)
	go func() {
		errCh <- r.RunPrompt(context.Background(), task.ID, task.ID, ProviderClaudeNative, "hi", nil, PermissionSettings{}, "", testClaudeModel, events)
	}()
	_ = drainEvents(events)
	if err := <-errCh; err != nil {
		t.Fatal(err)
	}
	if pid := <-got; pid <= 1 {
		t.Fatalf("the real client's PID() = %d, want the CLI's process id", pid)
	}
}

// The reach table decides the claude path too: a claude-harness provider the table
// says no to (an instance that takes no MCP servers) opens no socket and builds no
// row; an instance the table offers does.
func TestClaudePath_ReachTableDecidesTheSocket(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		spec       providers.Spec
		wantOpened int
	}{
		"no MCP servers: no socket": {providers.Spec{ID: "cc-nomcp", Extends: providers.IDClaudeNative, NoMCPServers: true}, 0},
		"offered instance: socket":  {providers.Spec{ID: "cc-inst", Extends: providers.IDClaudeNative}, 1},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			wm, task := newTestTask(t, "")
			reg := providers.New()
			if err := reg.Register(tc.spec); err != nil {
				t.Fatal(err)
			}
			r := claudeNativeRunner(t, wm)
			r.registry = reg
			r.claudeReportsPID = true
			inner := r.newClaudeClient
			r.newClaudeClient = func(wt string, opts ...claudecode.Option) (claudeBackend, error) {
				c, err := inner(wt, opts...)
				if err != nil {
					return nil, err
				}
				return pidClaude{claudeBackend: c, pid: 4242}, nil
			}
			spy := &pendingSpy{}
			ctx := WithRunContract(context.Background(), RunContract{Mcp: spy.policy()})
			events := make(chan Event)
			errCh := make(chan error, 1)
			go func() {
				errCh <- r.RunPrompt(ctx, task.ID, task.ID, Provider(tc.spec.ID), "hi", nil, PermissionSettings{}, "", testClaudeModel, events)
			}()
			_ = drainEvents(events)
			if err := <-errCh; err != nil {
				t.Fatalf("RunPrompt() error = %v", err)
			}
			spy.mu.Lock()
			defer spy.mu.Unlock()
			if spy.opened != tc.wantOpened {
				t.Fatalf("socket opened %d times, want %d", spy.opened, tc.wantOpened)
			}
		})
	}
}
