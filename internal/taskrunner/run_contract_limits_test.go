package taskrunner

import (
	"context"
	"sync"
	"testing"

	"github.com/spacingmind/smind/internal/acp"
)

// TestRun_MaxTurnsPassedToClaudeAndGLM pins ADR-0027 R5 (#1068): a profile
// turn cap rides the run's contract to both providers that can enforce
// one -- claude-native as the SDK's WithMaxTurns (visible in the CLI's
// argv), glm as the per-run --max-turns command flag on the spawned agent
// (replacing a daemon-wide flag in place, never duplicating it). A run
// without a cap passes no flag at all, so an unmanaged run's argv is
// unchanged.
func TestRun_MaxTurnsPassedToClaudeAndGLM(t *testing.T) {
	t.Run("claude", func(t *testing.T) {
		t.Parallel()
		wm, task := newTestTask(t, "echo-args")
		r := claudeNativeRunner(t, wm)

		// No cap: no --max-turns flag at all (today's argv, unchanged).
		events := make(chan Event)
		errCh := make(chan error, 1)
		go func() {
			errCh <- r.RunPrompt(context.Background(), task.ID, task.ID, ProviderClaudeNative, "hi", nil, PermissionSettings{}, "", testClaudeModel, events)
		}()
		drainEvents(events)
		if err := <-errCh; err != nil {
			t.Fatalf("RunPrompt() without a cap: %v", err)
		}
		if _, ok := flagValue(readArgs(t, task), "--max-turns"); ok {
			t.Fatal("an uncapped run passed --max-turns; want no flag")
		}

		// A cap: the CLI argv carries it.
		events = make(chan Event)
		errCh = make(chan error, 1)
		ctx := WithRunContract(context.Background(), RunContract{MaxTurns: 3})
		go func() {
			errCh <- r.RunPrompt(ctx, task.ID, task.ID, ProviderClaudeNative, "hi", nil, PermissionSettings{}, "", testClaudeModel, events)
		}()
		drainEvents(events)
		if err := <-errCh; err != nil {
			t.Fatalf("RunPrompt() with a cap: %v", err)
		}
		if v, ok := flagValue(readArgs(t, task), "--max-turns"); !ok || v != "3" {
			t.Fatalf("--max-turns = %q (present %v), want 3", v, ok)
		}
	})

	t.Run("glm", func(t *testing.T) {
		t.Parallel()
		wm, task := newTestTask(t, "")
		var (
			mu   sync.Mutex
			cmds [][]string
		)
		r := New(wm, WithACPCommand(ProviderGLM, []string{fakeACPAgentPath}))
		r.newACPClient = func(command []string, opts ...acp.Option) (acpBackend, error) {
			mu.Lock()
			cmds = append(cmds, append([]string(nil), command...))
			mu.Unlock()
			return acp.New(command, opts...)
		}

		run := func(ctx context.Context) {
			t.Helper()
			events := make(chan Event)
			errCh := make(chan error, 1)
			go func() {
				errCh <- r.RunPrompt(ctx, task.ID, task.ID, ProviderGLM, "hi", nil, PermissionSettings{}, "", "", events)
			}()
			drainEvents(events)
			if err := <-errCh; err != nil {
				t.Fatalf("RunPrompt(): %v", err)
			}
		}

		// No cap: the configured command is spawned untouched.
		run(context.Background())
		mu.Lock()
		got := append([]string(nil), cmds[0]...)
		mu.Unlock()
		if _, ok := flagValue(got, "--max-turns"); ok {
			t.Fatalf("an uncapped run spawned %v; want no --max-turns", got)
		}

		// A cap: the per-run flag is appended to the configured command.
		cmds = nil
		run(WithRunContract(context.Background(), RunContract{MaxTurns: 7}))
		mu.Lock()
		got = append([]string(nil), cmds[0]...)
		mu.Unlock()
		if v, ok := flagValue(got, "--max-turns"); !ok || v != "7" {
			t.Fatalf("capped run spawned %v; want --max-turns 7", got)
		}
	})

	t.Run("glm replaces the daemon-wide flag in place", func(t *testing.T) {
		t.Parallel()
		wm, task := newTestTask(t, "")
		r := New(wm, WithACPCommand(ProviderGLM, []string{fakeACPAgentPath, "--max-turns", "40"}))
		var (
			mu  sync.Mutex
			cmd []string
		)
		r.newACPClient = func(command []string, opts ...acp.Option) (acpBackend, error) {
			mu.Lock()
			cmd = append([]string(nil), command...)
			mu.Unlock()
			return acp.New(command, opts...)
		}
		events := make(chan Event)
		errCh := make(chan error, 1)
		ctx := WithRunContract(context.Background(), RunContract{MaxTurns: 5})
		go func() {
			errCh <- r.RunPrompt(ctx, task.ID, task.ID, ProviderGLM, "hi", nil, PermissionSettings{}, "", "", events)
		}()
		drainEvents(events)
		if err := <-errCh; err != nil {
			t.Fatalf("RunPrompt(): %v", err)
		}
		mu.Lock()
		defer mu.Unlock()
		count := 0
		for i, a := range cmd {
			if a == "--max-turns" {
				count++
				if cmd[i+1] != "5" {
					t.Fatalf("--max-turns value = %q, want the per-run 5 (cmd %v)", cmd[i+1], cmd)
				}
			}
		}
		if count != 1 {
			t.Fatalf("command carries %d --max-turns flags, want exactly the per-run one: %v", count, cmd)
		}
	})
}
