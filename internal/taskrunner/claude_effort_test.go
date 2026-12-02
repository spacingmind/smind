package taskrunner

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spacingmind/smind/internal/providers"
	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/taskrunner/fakeclaude"
)

// TestRunClaudeNative_InstanceBaseURLOnlySafeSubset: a claude-native instance
// with a custom endpoint offers only low|medium|high, and a model the catalog
// cannot resolve sends no effort (#1061 AC10, D5). The gate reads the
// instance spec, not the daemon's own environment.
func TestRunClaudeNative_InstanceBaseURLOnlySafeSubset(t *testing.T) {
	const dead = "http://127.0.0.1:1"
	t.Run("env base url", func(t *testing.T) {
		r, task, _ := recipeRunner(t, []providers.Spec{{
			ID: "gw", Extends: providers.IDClaudeNative,
			Env: map[string]string{"ANTHROPIC_BASE_URL": dead},
		}}, nil)
		assertSafeEffortLaunch(t, r, task, "gw")
	})
	t.Run("endpoint base url", func(t *testing.T) {
		r, task, _ := recipeRunner(t, []providers.Spec{{
			ID: "gw", Extends: providers.IDClaudeNative,
			Endpoint: providers.Endpoint{BaseURL: dead},
		}}, nil)
		assertSafeEffortLaunch(t, r, task, "gw")
	})
	t.Run("unresolved model sends nothing", func(t *testing.T) {
		r, task, _ := recipeRunner(t, []providers.Spec{{
			ID: "gw", Extends: providers.IDClaudeNative,
			Env:    map[string]string{"ANTHROPIC_BASE_URL": dead},
			Models: []providers.Model{{ID: "gateway-only"}},
		}}, nil)
		args := runRecipeTurn(t, r, task, 1, "gw", ThinkingLevelMedium, "gateway-only")
		if _, ok := flagValue(args, "--effort"); ok {
			t.Fatalf("--effort present for an unresolved model: %v", args)
		}
	})
	t.Run("daemon env does not shrink the built-in catalog", func(t *testing.T) {
		t.Setenv("ANTHROPIC_BASE_URL", dead)
		wm, task := newTestTask(t, "echo-args")
		r := claudeNativeRunner(t, wm)
		cat, ok := r.ProviderCatalogFor(ProviderClaudeNative)
		if !ok {
			t.Fatal("no claude-native catalog")
		}
		if !catalogListsEffort(cat, testClaudeModel, "xhigh") {
			t.Fatal("built-in catalog dropped xhigh because the daemon env set ANTHROPIC_BASE_URL")
		}
		events := make(chan Event)
		errCh := make(chan error, 1)
		go func() {
			errCh <- r.RunPrompt(context.Background(), task.ID, task.ID, ProviderClaudeNative, "hi", nil, PermissionSettings{}, ThinkingLevelXHigh, testClaudeModel, events)
		}()
		drainEvents(events)
		if err := <-errCh; err != nil {
			t.Fatalf("RunPrompt() error = %v", err)
		}
		args := readLaunchArgv(t, task)
		if v, ok := flagValue(args, "--effort"); !ok || v != "xhigh" {
			t.Fatalf("--effort = %q present=%v, want xhigh on the built-in provider", v, ok)
		}
	})
}

func assertSafeEffortLaunch(t *testing.T, r *Runner, task store.Task, provider Provider) {
	t.Helper()
	cat, ok := r.ProviderCatalogFor(provider)
	if !ok {
		t.Fatalf("no catalog for %s", provider)
	}
	if !catalogListsEffort(cat, testClaudeModel, "high") || catalogListsEffort(cat, testClaudeModel, "xhigh") || catalogListsEffort(cat, testClaudeModel, "max") {
		t.Fatalf("%s efforts = %+v, want low|medium|high only", testClaudeModel, effortsOf(cat, testClaudeModel))
	}
	high := runRecipeTurn(t, r, task, 1, provider, ThinkingLevelHigh, testClaudeModel)
	if v, ok := flagValue(high, "--effort"); !ok || v != "high" {
		t.Fatalf("high: --effort = %q present=%v, want high", v, ok)
	}
	for _, level := range []ThinkingLevel{ThinkingLevelXHigh, ThinkingLevelMax} {
		args := runRecipeTurn(t, r, task, int64(len(level))+2, provider, level, testClaudeModel)
		if _, ok := flagValue(args, "--effort"); ok {
			t.Fatalf("%s: --effort present, want none (%v)", level, args)
		}
	}
}

func catalogListsEffort(cat ProviderInfo, model, id string) bool {
	for _, got := range effortsOf(cat, model) {
		if got == id {
			return true
		}
	}
	return false
}

func effortsOf(cat ProviderInfo, model string) []string {
	for _, m := range cat.Models {
		if m.ID != model {
			continue
		}
		ids := make([]string, len(m.Efforts))
		for i, e := range m.Efforts {
			ids[i] = e.ID
		}
		return ids
	}
	return nil
}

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
