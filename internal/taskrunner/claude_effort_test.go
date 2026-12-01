package taskrunner

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/taskrunner/fakeclaude"
)

func TestRunClaudeNative_EffortSendsFlag(t *testing.T) {
	t.Parallel()
	wm, task := newTestTask(t, "echo-args")
	r := claudeNativeRunner(t, wm)
	events := make(chan Event)
	errCh := make(chan error, 1)
	go func() {
		errCh <- r.RunPrompt(context.Background(), task.ID, task.ID, ProviderClaudeNative, "hi", nil, PermissionSettings{}, ThinkingLevelHigh, testClaudeModel, events)
	}()
	got := drainEvents(events)
	if err := <-errCh; err != nil {
		t.Fatalf("RunPrompt() error = %v", err)
	}
	if len(got) == 0 || got[len(got)-1].Type != EventTypeDone {
		t.Fatalf("expected a Done event, got %+v", got)
	}
	args := readArgv(t, task)
	if v, ok := flagValue(args, "--effort"); !ok || v != "high" {
		t.Fatalf("--effort = %q present=%v, want high (args %v)", v, ok, args)
	}
	if _, ok := flagValue(args, "--thinking"); ok {
		t.Fatalf("--thinking set alongside --effort: %v", args)
	}
	if _, ok := flagValue(args, "--max-thinking-tokens"); ok {
		t.Fatalf("--max-thinking-tokens set alongside --effort: %v", args)
	}
}

func TestRunClaudeNative_OffSendsNoEffort(t *testing.T) {
	t.Parallel()
	wm, task := newTestTask(t, "echo-args")
	r := claudeNativeRunner(t, wm)
	events := make(chan Event)
	errCh := make(chan error, 1)
	go func() {
		errCh <- r.RunPrompt(context.Background(), task.ID, task.ID, ProviderClaudeNative, "hi", nil, PermissionSettings{}, ThinkingLevelOff, testClaudeModel, events)
	}()
	got := drainEvents(events)
	if err := <-errCh; err != nil {
		t.Fatalf("RunPrompt() error = %v", err)
	}
	if len(got) == 0 || got[len(got)-1].Type != EventTypeDone {
		t.Fatalf("expected a Done event, got %+v", got)
	}
	args := readArgv(t, task)
	if _, ok := flagValue(args, "--effort"); ok {
		t.Fatalf("--effort present on an off run: %v", args)
	}
	if v, ok := flagValue(args, "--thinking"); !ok || v != "disabled" {
		t.Fatalf("--thinking = %q present=%v, want disabled", v, ok)
	}
}

func TestRunClaudeNative_EffortReadback(t *testing.T) {
	t.Run("downgrade notes the applied level", func(t *testing.T) {
		events := runEffortInit(t, "medium", ThinkingLevelHigh)
		if !hasEffortEvent(events, "medium", false) {
			t.Fatalf("events = %+v, want applied effort medium", events)
		}
		if !hasNote(events, `Claude applied effort "medium" instead of the requested "high"`) {
			t.Fatalf("events = %+v, want a downgrade note", events)
		}
	})
	t.Run("matching effort is silent", func(t *testing.T) {
		events := runEffortInit(t, "high", ThinkingLevelHigh)
		if !hasEffortEvent(events, "high", false) {
			t.Fatalf("events = %+v, want applied effort high", events)
		}
		if hasNote(events, "effort") {
			t.Fatalf("events = %+v, want no effort note", events)
		}
	})
	t.Run("missing field shows the request", func(t *testing.T) {
		events := runEffortInit(t, "-", ThinkingLevelXHigh)
		if !hasEffortEvent(events, "xhigh", true) {
			t.Fatalf("events = %+v, want requested xhigh", events)
		}
		if !hasNote(events, "shown as requested") {
			t.Fatalf("events = %+v, want a requested note", events)
		}
	})
	t.Run("off reads nothing", func(t *testing.T) {
		events := runEffortInit(t, "high", ThinkingLevelOff)
		for _, e := range events {
			if e.Type == EventTypeEffort {
				t.Fatalf("off emitted an effort event: %+v", e)
			}
		}
	})
}

func runEffortInit(t *testing.T, reported string, level ThinkingLevel) []Event {
	t.Helper()
	t.Setenv(fakeclaude.ReportedEffortEnv, reported)
	_, wm, _ := newTestStoreAndManager(t)
	task := newTestTaskUnder(t, wm)
	if err := os.WriteFile(filepath.Join(*task.WorktreePath, "scenario"), []byte("mode-init"), 0o644); err != nil {
		t.Fatalf("write scenario: %v", err)
	}
	r := claudeNativeRunner(t, wm)
	events := make(chan Event)
	errCh := make(chan error, 1)
	go func() {
		errCh <- r.RunPrompt(context.Background(), task.ID, task.ID, ProviderClaudeNative, "hi", denyAllDecider{}, PermissionSettings{}, level, testClaudeModel, events)
	}()
	got := drainEvents(events)
	if err := <-errCh; err != nil {
		t.Fatalf("RunPrompt() error = %v", err)
	}
	return got
}

func readArgv(t *testing.T, task store.Task) []string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(*task.WorktreePath, "args"))
	if err != nil {
		t.Fatalf("read args file: %v", err)
	}
	return strings.Split(string(data), "\n")
}

func hasEffortEvent(events []Event, level string, unconfirmed bool) bool {
	for _, e := range events {
		if e.Type == EventTypeEffort && e.Text == level && e.EffortUnconfirmed == unconfirmed {
			return true
		}
	}
	return false
}

func hasNote(events []Event, sub string) bool {
	for _, e := range events {
		if e.Type == EventTypeSessionNote && strings.Contains(e.Text, sub) {
			return true
		}
	}
	return false
}
