package main

import (
	"strconv"
	"strings"
	"testing"
)

func TestTaskSend_FlagsAfterPositionals(t *testing.T) {
	_, id := hangingTask(t)
	// Flags after positionals (the form the usage line shows) must parse
	// the same as flags before positionals.
	code, stdout, stderr := sendCaptured(t, []string{
		"task", "send", id, "glm", "hello", "--when-busy", "queue", "--detach",
	})
	if code != 0 {
		t.Fatalf("flags-after: exit=%d stderr=%q stdout=%q", code, stderr, stdout)
	}
	if strings.TrimSpace(stdout) == "" {
		t.Fatalf("flags-after: expected run id in stdout, got %q", stdout)
	}

	code2, stdout2, stderr2 := sendCaptured(t, []string{
		"task", "send", "--when-busy", "queue", "--detach", id, "glm", "hello-before",
	})
	if code2 != 0 {
		t.Fatalf("flags-before: exit=%d stderr=%q stdout=%q", code2, stderr2, stdout2)
	}
	if strings.TrimSpace(stdout2) == "" {
		t.Fatalf("flags-before: expected run id in stdout, got %q", stdout2)
	}
}

func TestTaskSend_UsageErrorNamesProblem(t *testing.T) {
	_, id := hangingTask(t)
	// A bad invocation must name the problem, not just print usage.
	code, _, stderr := sendCaptured(t, []string{
		"task", "send", id, "--bogus",
	})
	if code != 2 {
		t.Fatalf("exit=%d want 2 stderr=%q", code, stderr)
	}
	if !strings.Contains(stderr, "bogus") {
		t.Fatalf("stderr should name the unrecognized argument, got %q", stderr)
	}
}

func TestTaskSend_PromptStartingWithDashAfterDoubleDash(t *testing.T) {
	_, id := hangingTask(t)
	// A prompt starting with '-' must be accepted after '--'.
	code, stdout, stderr := sendCaptured(t, []string{
		"task", "send", id, "glm", "--detach", "--", "-starts-with-dash",
	})
	if code != 0 {
		t.Fatalf("exit=%d stderr=%q stdout=%q", code, stderr, stdout)
	}
	if strings.TrimSpace(stdout) == "" {
		t.Fatalf("expected run id in stdout, got %q", stdout)
	}
}

func TestTaskSend_TwoPositionals_ContinuesLastProfile(t *testing.T) {
	client, id := hangingTask(t)
	profID := seedGLMProfile(t, client, map[string]any{"permissionMode": "plan"})
	_ = seatThenStop(t, client, id, profID)

	// Two positionals, no --profile: <taskId> <prompt> continues the chat's
	// last profile/provider.
	code, stdout, stderr := sendCaptured(t, []string{"task", "send", id, "continue this", "--detach"})
	if code != 0 {
		t.Fatalf("exit=%d stderr=%q stdout=%q", code, stderr, stdout)
	}
	runID := strings.TrimSpace(stdout)
	defer stopRun(t, client, runID)
	waitForRunStatus(t, client, runID, "running")

	run, err := daemonStoreFor(t, client).GetRun(runID)
	if err != nil {
		t.Fatalf("GetRun: %v", err)
	}
	wantID, _ := strconv.ParseInt(profID, 10, 64)
	if run.Prompt != "continue this" || run.Provider != "glm" || run.ProfileID != wantID {
		t.Fatalf("run prompt=%q provider=%q profile=%d want prompt=%q provider=glm profile=%d", run.Prompt, run.Provider, run.ProfileID, "continue this", wantID)
	}
}

func TestTaskSend_ThreePositionals_ProviderAndPrompt(t *testing.T) {
	client, id := hangingTask(t)
	code, stdout, stderr := sendCaptured(t, []string{"task", "send", id, "glm", "hello world", "--detach"})
	if code != 0 {
		t.Fatalf("exit=%d stderr=%q stdout=%q", code, stderr, stdout)
	}
	runID := strings.TrimSpace(stdout)
	defer stopRun(t, client, runID)
	waitForRunStatus(t, client, runID, "running")

	run, err := daemonStoreFor(t, client).GetRun(runID)
	if err != nil {
		t.Fatalf("GetRun: %v", err)
	}
	if run.Provider != "glm" || run.Prompt != "hello world" {
		t.Fatalf("run provider=%q prompt=%q want provider=glm prompt=%q", run.Provider, run.Prompt, "hello world")
	}
}
