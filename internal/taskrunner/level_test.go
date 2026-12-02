package taskrunner

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spacingmind/smind/internal/providers"
)

func levelCatalog() ProviderInfo {
	return ProviderInfo{ID: ProviderCodexNative, ModelsDiscovered: true, Models: []ModelInfo{
		{ID: "gpt-a", Default: true, Efforts: []EffortInfo{{ID: "low"}, {ID: "medium"}, {ID: "xhigh"}}, DefaultEffort: "medium"},
		{ID: "gpt-b", Efforts: []EffortInfo{{ID: "low"}}},
		{ID: "gpt-none"},
	}}
}

func TestThinkingLevelSyntax(t *testing.T) {
	t.Parallel()
	for _, ok := range []ThinkingLevel{"", "off", "xhigh", "level_2", "a.b-c"} {
		if !ok.IsValid() {
			t.Errorf("%q should be valid", ok)
		}
	}
	for _, bad := range []ThinkingLevel{"High", "-x", "1x", "a b", "a;b", ThinkingLevel(strings.Repeat("a", 33))} {
		if bad.IsValid() {
			t.Errorf("%q should be invalid", bad)
		}
	}
}

func TestResolveLevel(t *testing.T) {
	t.Parallel()
	claude := ProviderInfo{ID: ProviderClaudeNative}
	acp := ProviderInfo{ID: ProviderGLM}
	cases := []struct {
		name     string
		catalog  ProviderInfo
		kind     providers.Runner
		model    string
		level    ThinkingLevel
		explicit bool
		want     ThinkingLevel
		wantNote bool
		wantErr  string
	}{
		{"unspecified", levelCatalog(), providers.RunnerCodex, "gpt-a", "", true, "", false, ""},
		{"codex supported explicit", levelCatalog(), providers.RunnerCodex, "gpt-a", "xhigh", true, "xhigh", false, ""},
		{"codex default model used", levelCatalog(), providers.RunnerCodex, "", "xhigh", true, "xhigh", false, ""},
		{"codex unsupported explicit names the list", levelCatalog(), providers.RunnerCodex, "gpt-b", "xhigh", true, "", false, "supported: low"},
		{"codex off explicit rejected with list", levelCatalog(), providers.RunnerCodex, "gpt-a", "off", true, "", false, "supported: low, medium, xhigh"},
		{"codex unsupported inherited dropped", levelCatalog(), providers.RunnerCodex, "gpt-b", "xhigh", false, "", true, ""},
		{"codex old standard inherited dropped", levelCatalog(), providers.RunnerCodex, "gpt-a", "standard", false, "", true, ""},
		{"codex model without efforts: any non-claude level passes", levelCatalog(), providers.RunnerCodex, "gpt-none", "max", true, "max", false, ""},
		{"codex model without efforts: claude word rejected", levelCatalog(), providers.RunnerCodex, "gpt-none", "extended", true, "", false, "not discovered"},
		{"codex undiscovered: claude word dropped when inherited", ProviderInfo{ID: ProviderCodexNative}, providers.RunnerCodex, "", "standard", false, "", true, ""},
		{"codex undiscovered: effort passes through", ProviderInfo{ID: ProviderCodexNative}, providers.RunnerCodex, "", "high", true, "high", false, ""},
		{"claude supported", claude, providers.RunnerClaude, "sonnet", "extended", true, "extended", false, ""},
		{"claude codex effort explicit rejected", claude, providers.RunnerClaude, "sonnet", "medium", true, "", false, "supported: off, standard, extended"},
		{"claude codex effort inherited dropped", claude, providers.RunnerClaude, "sonnet", "xhigh", false, "", true, ""},
		{"acp drops with a note", acp, providers.RunnerACP, "", "high", true, "", true, ""},
	}
	for _, tc := range cases {
		got, note, err := ResolveLevel(tc.catalog, tc.kind, tc.model, tc.level, tc.explicit)
		if tc.wantErr != "" {
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Errorf("%s: err = %v, want containing %q", tc.name, err, tc.wantErr)
			}
			continue
		}
		if err != nil || got != tc.want || (note != "") != tc.wantNote {
			t.Errorf("%s: got (%q, %q, %v), want level %q note=%v", tc.name, got, note, err, tc.want, tc.wantNote)
		}
	}
}

// runCodexLevel runs one codex turn on a discovered catalog with the
// fake's turn/start recording on, returning the events and the recorded
// turn/start params ("" when none).
func runCodexLevel(t *testing.T, level ThinkingLevel, model string) ([]Event, string) {
	t.Helper()
	wm, task := newTestTask(t, "reply")
	r := codexRunner(wm)
	r.acpModeProbe = true
	waitForDiscoveredModels(t, r, ProviderCodexNative)
	rec := filepath.Join(*task.WorktreePath, "record-prompt-blocks")
	if err := os.WriteFile(rec, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	events := make(chan Event)
	errCh := make(chan error, 1)
	go func() {
		errCh <- r.RunPrompt(context.Background(), task.ID, task.ID, ProviderCodexNative, "hi", nil, PermissionSettings{}, level, model, events)
	}()
	got := drainEvents(events)
	if err := <-errCh; err != nil {
		t.Fatalf("RunPrompt() error = %v", err)
	}
	raw, _ := os.ReadFile(filepath.Join(*task.WorktreePath, "turn-input"))
	return got, string(raw)
}

func TestRunCodexAppliesSupportedEffort(t *testing.T) {
	t.Parallel()
	_, turn := runCodexLevel(t, "high", "gpt-fake-a")
	if !strings.Contains(turn, `"effort":"high"`) {
		t.Fatalf("turn/start = %s, want effort high on the wire", turn)
	}
}

func TestRunCodexUnspecifiedEffortSendsNothing(t *testing.T) {
	t.Parallel()
	events, turn := runCodexLevel(t, "", "gpt-fake-a")
	if turn == "" || strings.Contains(turn, "effort") {
		t.Fatalf("turn/start = %q, want a turn without an effort key", turn)
	}
	for _, e := range events {
		if e.Type == EventTypeSessionNote && strings.Contains(e.Text, "reasoning level") {
			t.Fatalf("unexpected note %q", e.Text)
		}
	}
}

// An inherited level the model does not list never reaches Codex and never
// fails the run: it is dropped with a session note.
func TestRunCodexDropsUnsupportedInheritedEffort(t *testing.T) {
	t.Parallel()
	for _, level := range []ThinkingLevel{"xhigh", "standard"} {
		events, turn := runCodexLevel(t, level, "gpt-fake-b")
		if turn == "" || strings.Contains(turn, "effort") {
			t.Fatalf("%s: turn/start = %q, want no effort", level, turn)
		}
		noted := false
		for _, e := range events {
			noted = noted || (e.Type == EventTypeSessionNote && strings.Contains(e.Text, "not supported"))
		}
		if !noted {
			t.Fatalf("%s: no drop note in %+v", level, events)
		}
	}
}

func claudeEffortCatalog() ProviderInfo {
	return ProviderInfo{ID: ProviderClaudeNative, Models: claudeModels()}
}

// TestClaudeLevels_IncludeEffortIDs: the Claude effort ids are thinkingLevel
// values on the static catalog (#1061 AC8-AC9, D4), and they stay out of the
// thinking-word list Codex uses to reject Claude's own vocabulary.
func TestClaudeLevels_IncludeEffortIDs(t *testing.T) {
	t.Parallel()
	want := []string{"low", "medium", "high", "xhigh", "max"}
	if len(claudeEffortLevels) != len(want) {
		t.Fatalf("claudeEffortLevels = %v, want %v", claudeEffortLevels, want)
	}
	for i, id := range want {
		level := ThinkingLevel(id)
		if claudeEffortLevels[i] != level || !level.IsValid() || !IsClaudeEffort(level) {
			t.Errorf("effort %q missing from the vocabulary", id)
		}
		if isClaudeLevel(level) {
			t.Errorf("effort %q must not be a Claude thinking word", id)
		}
	}
	for _, word := range []ThinkingLevel{"off", "standard", "extended"} {
		if IsClaudeEffort(word) {
			t.Errorf("%q is a thinking word, not an effort id", word)
		}
	}
	models := claudeModels()
	if len(models) != 7 {
		t.Fatalf("claude models = %d, want 7", len(models))
	}
	for _, m := range models {
		var ids []string
		for _, e := range m.Efforts {
			ids = append(ids, e.ID)
		}
		if strings.Join(ids, ",") != strings.Join(want, ",") {
			t.Errorf("%s efforts = %v, want %v", m.ID, ids, want)
		}
	}
}

// TestResolveLevel_ClaudeEffortPerModel gates an effort through the model's
// advertised efforts (#1061 AC9). An explicit level the model does not list
// is rejected naming the supported ones; an inherited one is dropped with a note.
func TestResolveLevel_ClaudeEffortPerModel(t *testing.T) {
	t.Parallel()
	cat := claudeEffortCatalog()
	for _, model := range []string{"sonnet", "opus", "haiku", "claude-fable-5-1", "claude-opus-5-5", "claude-sonnet-5-5", "claude-haiku-5-5"} {
		for _, level := range []ThinkingLevel{"off", "standard", "extended", "low", "medium", "high", "xhigh", "max"} {
			got, note, err := ResolveLevel(cat, providers.RunnerClaude, model, level, true)
			if err != nil || note != "" || got != level {
				t.Errorf("%s %s: got (%q, %q, %v), want the level", model, level, got, note, err)
			}
		}
	}

	// A model flagged default is the one an empty model string resolves against.
	defaulted := cat
	defaulted.Models = append([]ModelInfo(nil), cat.Models...)
	defaulted.Models[0].Default = true
	got, note, err := ResolveLevel(defaulted, providers.RunnerClaude, "", "xhigh", true)
	if err != nil || note != "" || got != "xhigh" {
		t.Errorf("default model: got (%q, %q, %v), want xhigh", got, note, err)
	}

	// Unknown id: thinking words only. Explicit effort is rejected naming them.
	_, _, err = ResolveLevel(cat, providers.RunnerClaude, "claude-future-9-9", "high", true)
	if err == nil || !strings.Contains(err.Error(), "supported: off, standard, extended") || strings.Contains(err.Error(), "xhigh") {
		t.Errorf("unknown model explicit = %v, want supported thinking words and no effort ids", err)
	}
	got, note, err = ResolveLevel(cat, providers.RunnerClaude, "claude-future-9-9", "high", false)
	if err != nil || got != "" || !strings.Contains(note, "not supported") {
		t.Errorf("unknown model inherited = (%q, %q, %v), want a drop note", got, note, err)
	}

	// A model that lists a subset rejects an unlisted id and names that subset
	// together with the thinking words.
	subset := ProviderInfo{ID: ProviderClaudeNative, Models: []ModelInfo{{
		ID: "partial", Efforts: []EffortInfo{{ID: "low"}, {ID: "medium"}},
	}}}
	_, _, err = ResolveLevel(subset, providers.RunnerClaude, "partial", "xhigh", true)
	if err == nil || !strings.Contains(err.Error(), "supported: off, standard, extended, low, medium") {
		t.Errorf("subset explicit = %v, want the advertised subset", err)
	}
	got, note, err = ResolveLevel(subset, providers.RunnerClaude, "partial", "max", false)
	if err != nil || got != "" || !strings.Contains(note, "not supported") || !strings.Contains(note, "provider default") {
		t.Errorf("subset inherited = (%q, %q, %v), want a drop note", got, note, err)
	}

	// An instance model the catalog cannot resolve (no Efforts) sends no effort.
	instance := ProviderInfo{ID: "gw", Models: staticModels(providers.Spec{
		Runner: providers.RunnerClaude,
		Models: []providers.Model{{ID: "gateway-only"}},
	})}
	_, _, err = ResolveLevel(instance, providers.RunnerClaude, "gateway-only", "medium", true)
	if err == nil || !strings.Contains(err.Error(), "supported: off, standard, extended") {
		t.Errorf("instance model explicit = %v, want thinking words only", err)
	}
	if _, note, err = ResolveLevel(instance, providers.RunnerClaude, "gateway-only", "medium", false); err != nil || note == "" {
		t.Errorf("instance model inherited = (%q, %v), want a drop note", note, err)
	}
}

func TestRunClaudeRejectsCodexEffortLevel(t *testing.T) {
	t.Parallel()
	got, note, err := ResolveLevel(ProviderInfo{ID: ProviderClaudeNative}, providers.RunnerClaude, "sonnet", "medium", false)
	if err != nil || got != "" || note == "" {
		t.Fatalf("inherited codex effort on claude = (%q, %q, %v), want dropped with note", got, note, err)
	}
}
