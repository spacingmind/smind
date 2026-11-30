package taskrunner

import (
	"context"
	"strings"
	"testing"

	claudecode "github.com/spacingmind/claude-agent-sdk-go"
)

func TestRunClaude_SandboxSettingsFailClosedNote(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name     string
		settings string
		resume   bool
	}{
		{name: "null_json", settings: "null"},
		{name: "array_json", settings: `[1,2]`},
		{name: "file_path", settings: "/tmp/settings.json"},
		{name: "with_existing_resume_session", settings: "null", resume: true},
	} {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, wm, _ := newTestStoreAndManager(t)
			task := newTestTaskUnder(t, wm)
			r := New(wm)
			r.claudeLaunch = nil
			if tc.resume {
				r.sessionStore.Set(task.ID, SessionHandle{
					Provider:  ProviderClaudeNative,
					SessionID: "sess-prior",
				})
			}
			var spawnCalls int
			r.newClaudeClient = func(worktreePath string, opts ...claudecode.Option) (claudeBackend, error) {
				spawnCalls++
				// Override WithSettings with a non-object value and enable WithSandbox;
				// SDK v0.4.4's resolveSettings fails closed before spawning any CLI.
				opts = append(opts,
					claudecode.WithSettings(tc.settings),
					claudecode.WithSandbox(claudecode.SandboxSettings{Enabled: new(true)}),
				)
				return claudecode.New(worktreePath, opts...)
			}

			events := make(chan Event)
			errCh := make(chan error, 1)
			go func() {
				errCh <- r.RunPrompt(context.Background(), task.ID, task.ID, ProviderClaudeNative, "hi", nil, PermissionSettings{Mode: ClaudeModeAcceptEdits}, "", testClaudeModel, events)
			}()
			got := drainEvents(events)
			err := <-errCh
			if err == nil {
				t.Fatal("RunPrompt() error = nil, want fail-closed sandbox settings error")
			}
			if !strings.Contains(err.Error(), "cannot be merged with WithSandbox") {
				t.Fatalf("RunPrompt() error = %v, want sandbox merge error", err)
			}
			if spawnCalls != 1 {
				t.Fatalf("newClaudeClient calls = %d, want 1 (must not retry without resume)", spawnCalls)
			}

			var notes []string
			for _, e := range got {
				if e.Type == EventTypeSessionNote {
					notes = append(notes, e.Text)
				}
			}
			if len(notes) != 1 {
				t.Fatalf("session notes = %v, want exactly 1 failure note", notes)
			}
			if !strings.Contains(notes[0], "sandbox settings failed closed") || !strings.Contains(notes[0], "JSON object") {
				t.Fatalf("session note = %q, want clear sandbox fail-closed message", notes[0])
			}
		})
	}
}
