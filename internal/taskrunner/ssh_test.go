package taskrunner

import (
	"context"
	"errors"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/spacingmind/smind/internal/permpolicy"
	"github.com/spacingmind/smind/internal/sshtarget"
	"github.com/spacingmind/smind/internal/sshtarget/sshfake"
	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/testutil"
	"github.com/spacingmind/smind/internal/workspace"
)

// sshLaunchSpy stands in for sshtarget.Launcher: it records what the daemon
// asked to run remotely and starts the fake Claude CLI locally instead of ssh.
type sshLaunchSpy struct {
	mu       sync.Mutex
	target   sshtarget.Target
	dir      string
	env      []string
	scenario string
	calls    int
}

func (s *sshLaunchSpy) launch(t sshtarget.Target, dir string, env []string) (string, []string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls++
	s.target, s.dir, s.env = t, dir, env
	self, err := os.Executable()
	if err != nil {
		return "", nil, err
	}
	return self, []string{"FAKE_CLAUDE_SCENARIO=" + s.scenario}, nil
}

func newSSHRunner(t *testing.T, scenario string) (*Runner, *sshLaunchSpy, store.Task, *sshfake.Runner) {
	t.Helper()
	wm := newTestWorkspaceManager(t)
	fake := &sshfake.Runner{}
	wm.SetSSHRunner(fake)
	ws, err := wm.CreateWorkspace(newTestRepo(t), "W", "hard", nil)
	if err != nil {
		t.Fatalf("CreateWorkspace() error = %v", err)
	}
	if err := wm.SetSSHTarget(ws.ID, sshtarget.Target{User: "alice", Host: "gpu.example.com", RepoPath: "/srv/repo"}); err != nil {
		t.Fatal(err)
	}
	task, err := wm.CreateTask(ws.ID, nil, "Remote task")
	if err != nil {
		t.Fatalf("CreateTask() error = %v", err)
	}
	// Use New directly without claudeNativeRunner so runClaudeNative must use
	// the sshLaunch path and stub local directory, and prove that missing local
	// claudeLaunch does not block an SSH run.
	r := New(wm)
	r.claudeLaunch = func() (string, []string, error) {
		return "", nil, errors.New("local claude CLI must not be required for SSH targets")
	}
	spy := &sshLaunchSpy{scenario: scenario}
	r.sshLaunch = spy.launch
	return r, spy, task, fake
}

func runSSHTurn(t *testing.T, r *Runner, task store.Task, decider PermissionDecider) []Event {
	t.Helper()
	events := make(chan Event)
	errCh := make(chan error, 1)
	go func() {
		errCh <- r.RunPrompt(context.Background(), task.ID, task.ID, ProviderClaudeNative, "hi", decider, PermissionSettings{}, "", testClaudeModel, events)
	}()
	got := drainEvents(events)
	if err := <-errCh; err != nil {
		t.Fatalf("RunPrompt() error = %v", err)
	}
	return got
}

// SSHTarget_RunStreamsEventsBack: the agent runs behind the ssh launcher, in the
// remote worktree, and its stream arrives as ordinary events.
func TestSSHTarget_RunStreamsEventsBack(t *testing.T) {
	testutil.Integration(t)
	t.Parallel()
	r, spy, task, _ := newSSHRunner(t, "")

	got := runSSHTurn(t, r, task, nil)

	if spy.calls != 1 {
		t.Fatalf("ssh launcher calls = %d, want 1", spy.calls)
	}
	if spy.target.Host != "gpu.example.com" || spy.target.User != "alice" {
		t.Fatalf("launched on %+v", spy.target)
	}
	if spy.dir != *task.WorktreePath || !strings.HasPrefix(spy.dir, "/srv/.smind-worktrees/repo/") {
		t.Fatalf("remote dir = %q, want the remote worktree %q", spy.dir, *task.WorktreePath)
	}
	var sawText, sawDone bool
	for _, e := range got {
		switch e.Type {
		case EventTypeText:
			sawText = sawText || e.Text != ""
		case EventTypeDone:
			sawDone = true
		}
	}
	if !sawText || !sawDone {
		t.Fatalf("events did not stream back (text=%v done=%v): %+v", sawText, sawDone, got)
	}
}

// SSHTarget_ApprovalsStayLocal: a permission request raised by the remote CLI
// is decided by the daemon's own decider and local permission policy, relative
// to the remote worktree, and its answer returns over the same pipe.
func TestSSHTarget_ApprovalsStayLocal(t *testing.T) {
	testutil.Integration(t)
	t.Parallel()
	r, spy, task, _ := newSSHRunner(t, "permission")
	decider := &stubDecider{optionID: claudeOptionDeny}

	got := runSSHTurn(t, r, task, decider)

	if decider.callCount() != 1 {
		t.Fatalf("local decider calls = %d, want 1", decider.callCount())
	}
	if decider.summary != "run Bash" {
		t.Fatalf("local decider summary = %q, want %q", decider.summary, "run Bash")
	}
	// Verify local dialog-timeout env was handed to the ssh launcher.
	var sawDialogTimeout bool
	for _, e := range spy.env {
		if strings.HasPrefix(e, claudeDialogTimeoutEnv+"=") {
			sawDialogTimeout = true
		}
	}
	if !sawDialogTimeout {
		t.Fatalf("ssh launcher env %v missing %s", spy.env, claudeDialogTimeoutEnv)
	}
	// Verify local permpolicy evaluates paths against the remote worktree locally.
	res := permpolicy.Decide(permpolicy.Request{
		Tool:     "Write",
		Paths:    []string{"/etc/passwd"},
		Worktree: *task.WorktreePath,
		Cwd:      *task.WorktreePath,
	}, nil)
	if res.Action != permpolicy.ActionAsk && res.Action != permpolicy.ActionDeny {
		t.Fatalf("local permpolicy unexpectedly allowed write outside remote worktree: %+v", res)
	}
	var texts []string
	for _, e := range got {
		if e.Type == EventTypeText {
			texts = append(texts, e.Text)
		}
	}
	if len(texts) != 1 || texts[0] != "chose:deny" {
		t.Fatalf("texts = %v, want the local decision to reach the CLI", texts)
	}
}

func TestSSHTarget_TaskLevelTargetRunsOnLocalWorkspace(t *testing.T) {
	testutil.Integration(t)
	t.Parallel()
	wm := newTestWorkspaceManager(t)
	fake := &sshfake.Runner{}
	wm.SetSSHRunner(fake)
	ws, err := wm.CreateWorkspace(newTestRepo(t), "LocalWS", "hard", nil)
	if err != nil {
		t.Fatalf("CreateWorkspace() error = %v", err)
	}
	tgt := sshtarget.Target{User: "bob", Host: "worker.example.com", Port: 2222, RepoPath: "/opt/app"}
	task, err := wm.CreateTask(ws.ID, nil, "One-off remote", workspace.WithSSHTarget(tgt))
	if err != nil {
		t.Fatalf("CreateTask() error = %v", err)
	}
	r := New(wm)
	r.claudeLaunch = nil
	spy := &sshLaunchSpy{}
	r.sshLaunch = spy.launch

	got := runSSHTurn(t, r, task, nil)
	if spy.calls != 1 || spy.target != tgt {
		t.Fatalf("spy = calls:%d target:%+v, want %+v", spy.calls, spy.target, tgt)
	}
	var sawDone bool
	for _, e := range got {
		if e.Type == EventTypeDone {
			sawDone = true
		}
	}
	if !sawDone {
		t.Fatalf("expected EventTypeDone in %+v", got)
	}
}

func TestSSHTarget_OnlyClaudeProvider(t *testing.T) {
	testutil.Integration(t)
	t.Parallel()
	r, _, task, _ := newSSHRunner(t, "")
	events := make(chan Event)
	errCh := make(chan error, 1)
	go func() {
		errCh <- r.RunPrompt(context.Background(), task.ID, task.ID, ProviderGLM, "hi", nil, PermissionSettings{}, "", "", events)
	}()
	drainEvents(events)
	if err := <-errCh; err == nil || !strings.Contains(err.Error(), "SSH targets support only") {
		t.Fatalf("RunPrompt() error = %v", err)
	}
}
