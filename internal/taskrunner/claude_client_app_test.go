package taskrunner

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spacingmind/smind/internal/version"
)

func parseEnvAll(t *testing.T, worktreePath string) map[string]string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(worktreePath, "env-all"))
	if err != nil {
		t.Fatalf("read env-all: %v", err)
	}
	env := map[string]string{}
	for _, line := range strings.Split(string(data), "\n") {
		if k, v, ok := strings.Cut(line, "="); ok {
			env[k] = v
		}
	}
	return env
}

func TestRunClaude_ClientAppEnv(t *testing.T) {
	t.Setenv("CLAUDE_AGENT_SDK_CLIENT_APP", "inherited-other-app")
	wantApp := "smind/" + version.Version

	for _, tc := range []struct {
		name    string
		decider PermissionDecider
	}{
		{name: "without_extra_env", decider: nil},
		{name: "with_decider_env", decider: denyAllDecider{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, wm, _ := newTestStoreAndManager(t)
			task := newTestTaskUnder(t, wm)
			if err := os.WriteFile(filepath.Join(*task.WorktreePath, "scenario"), []byte("echo-args"), 0o644); err != nil {
				t.Fatalf("write scenario: %v", err)
			}
			r := claudeNativeRunner(t, wm)
			events := make(chan Event)
			errCh := make(chan error, 1)
			go func() {
				errCh <- r.RunPrompt(context.Background(), task.ID, task.ID, ProviderClaudeNative, "hi", tc.decider, PermissionSettings{Mode: ClaudeModeAcceptEdits}, "", testClaudeModel, events)
			}()
			drainEvents(events)
			if err := <-errCh; err != nil {
				t.Fatalf("RunPrompt() error = %v", err)
			}

			env := parseEnvAll(t, *task.WorktreePath)
			if got := env["CLAUDE_AGENT_SDK_CLIENT_APP"]; got != wantApp {
				t.Fatalf("CLAUDE_AGENT_SDK_CLIENT_APP = %q, want %q", got, wantApp)
			}
			if got := env["CLAUDE_CODE_ENTRYPOINT"]; got != "sdk-go" {
				t.Fatalf("CLAUDE_CODE_ENTRYPOINT = %q, want %q", got, "sdk-go")
			}
		})
	}
}

func TestRunPromptIsolated_ClientAppEnv(t *testing.T) {
	t.Setenv("CLAUDE_AGENT_SDK_CLIENT_APP", "inherited-other-app")
	wantApp := "smind/" + version.Version

	wm, task := newIsolatedTask(t, "echo-args")
	r := claudeNativeRunner(t, wm)
	_, err := runIsolated(t, r, task, ProviderClaudeNative, IsolationOptions{
		SystemPrompt: "test system prompt",
		MaxTurns:     1,
	})
	if err != nil {
		t.Fatalf("RunPromptIsolated() error = %v", err)
	}

	env := parseEnvAll(t, *task.WorktreePath)
	if got := env["CLAUDE_AGENT_SDK_CLIENT_APP"]; got != wantApp {
		t.Fatalf("CLAUDE_AGENT_SDK_CLIENT_APP = %q, want %q", got, wantApp)
	}
	if got := env["CLAUDE_CODE_ENTRYPOINT"]; got != "sdk-go" {
		t.Fatalf("CLAUDE_CODE_ENTRYPOINT = %q, want %q", got, "sdk-go")
	}
}
