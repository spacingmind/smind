package taskrunner

import (
	"context"
	"strings"
	"testing"

	"github.com/spacingmind/smind/internal/providers"
)

const testRoleText = "You are the REVIEWER seat. Never merge."

func runContract(t *testing.T, r *Runner, taskID int64, p Provider, prompt, instructions string) []Event {
	t.Helper()
	ctx := context.Background()
	if instructions != "" {
		ctx = WithRunContract(ctx, RunContract{Instructions: instructions})
	}
	events := make(chan Event)
	errCh := make(chan error, 1)
	go func() {
		errCh <- r.RunPrompt(ctx, taskID, taskID, p, prompt, denyAllDecider{}, PermissionSettings{}, "", testModelFor(p), events)
	}()
	got := drainEvents(events)
	if err := <-errCh; err != nil {
		t.Fatalf("RunPrompt() error = %v", err)
	}
	return got
}

func TestRunContractFrom_RoundTrip(t *testing.T) {
	t.Parallel()
	if c := RunContractFrom(context.Background()); c.Instructions != "" {
		t.Fatalf("empty ctx has a contract: %+v", c)
	}
	if c := RunContractFrom(WithRunContract(context.Background(), RunContract{Instructions: "x"})); c.Instructions != "x" {
		t.Fatalf("got %+v", c)
	}
}

func TestRunContract_DisallowedToolsReachClaudeOptions(t *testing.T) {
	t.Parallel()
	wm, task := newTestTask(t, "echo-args")
	r := claudeNativeRunner(t, wm)
	ctx := WithRunContract(context.Background(), RunContract{DisallowedTools: []string{"Bash", "Edit"}})
	events := make(chan Event)
	errCh := make(chan error, 1)
	go func() {
		errCh <- r.RunPrompt(ctx, task.ID, task.ID, ProviderClaudeNative, "hi", denyAllDecider{}, PermissionSettings{}, "", testClaudeModel, events)
	}()
	drainEvents(events)
	if err := <-errCh; err != nil {
		t.Fatalf("RunPrompt() error = %v", err)
	}
	if v, ok := flagValue(readArgs(t, task), "--disallowedTools"); !ok || v != "Bash,Edit" {
		t.Fatalf("--disallowedTools = %q (present %v), want Bash,Edit", v, ok)
	}
}

func TestRunContract_DisallowedToolsMergedWithProviderSpec(t *testing.T) {
	t.Parallel()
	r, _, task := newClaudeMcpEnv(t)
	reg := providers.New()
	if err := reg.SetCustom([]providers.Spec{{ID: "zai", Extends: providers.IDClaudeNative, DisallowedTools: []string{"WebSearch"}}}); err != nil {
		t.Fatal(err)
	}
	WithProviderRegistry(reg)(r)
	ctx := WithRunContract(context.Background(), RunContract{DisallowedTools: []string{"Bash", "Edit"}})
	events := make(chan Event)
	errCh := make(chan error, 1)
	go func() {
		errCh <- r.RunPrompt(ctx, task.ID, task.ID, "zai", "hi", denyAllDecider{}, PermissionSettings{}, "", testClaudeModel, events)
	}()
	drainEvents(events)
	if err := <-errCh; err != nil {
		t.Fatalf("RunPrompt() error = %v", err)
	}
	if v, ok := flagValue(readArgs(t, task), "--disallowedTools"); !ok || v != "WebSearch,Bash,Edit" {
		t.Fatalf("--disallowedTools = %q (present %v), want the union WebSearch,Bash,Edit", v, ok)
	}
}

func TestRunACP_NoPrefaceOnResumedSession(t *testing.T) {
	t.Parallel()
	wm, task := newTestTask(t, "")
	recordPrompts(t, task)
	r := glmRunnerWithCaps(wm, "loadSession")
	runContract(t, r, task.ID, ProviderGLM, "first", testRoleText)
	runContract(t, r, task.ID, ProviderGLM, "second", testRoleText)
	got := promptBlocks(t, task)
	if len(got) != 2 || len(got[1]) != 1 || got[1][0] != "second" {
		t.Fatalf("prompt blocks = %q, want the resumed prompt to be just the user text", got)
	}
}

// The preface is added inside RunPrompt: the caller's prompt (what the
// registry records as runs.prompt) is untouched and no event carries it.
func TestRun_PromptAndTranscriptStayUserText(t *testing.T) {
	t.Parallel()
	for _, p := range []Provider{ProviderGLM, ProviderClaudeNative, ProviderCodexNative} {
		t.Run(string(p), func(t *testing.T) {
			t.Parallel()
			scenario := ""
			if p == ProviderClaudeNative {
				scenario = "echo-args"
			} else if p == ProviderCodexNative {
				scenario = "reply"
			}
			wm, task := newTestTask(t, scenario)
			var r *Runner
			switch p {
			case ProviderClaudeNative:
				r = claudeNativeRunner(t, wm)
			case ProviderCodexNative:
				r = codexRunner(wm)
			default:
				r = glmRunnerWithCaps(wm, "loadSession")
			}
			events := runContract(t, r, task.ID, p, "user text", testRoleText)
			for _, e := range events {
				if strings.Contains(e.Text, "Role instructions") || strings.Contains(e.Text, testRoleText) {
					t.Fatalf("event leaks the role text: %+v", e)
				}
			}
		})
	}
}
