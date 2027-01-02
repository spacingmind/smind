package taskrunner

import (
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
