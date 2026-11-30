package taskrunner

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/providers"
)

const providerAntigravity Provider = Provider(providers.IDAntigravity)

var (
	acpPkgFakeAgentOnce sync.Once
	acpPkgFakeAgentBin  string
	acpPkgFakeAgentErr  error
)

func buildACPPkgFakeAgent(t *testing.T) string {
	t.Helper()
	acpPkgFakeAgentOnce.Do(func() {
		bin := filepath.Join(os.TempDir(), fmt.Sprintf("smind-acp-pkg-fakeagent-%d", os.Getpid()))
		cmd := exec.Command("go", "build", "-o", bin, "../acp/fakeagent")
		if out, err := cmd.CombinedOutput(); err != nil {
			acpPkgFakeAgentErr = fmt.Errorf("build ../acp/fakeagent: %w\n%s", err, out)
			return
		}
		acpPkgFakeAgentBin = bin
	})
	if acpPkgFakeAgentErr != nil {
		t.Fatal(acpPkgFakeAgentErr)
	}
	return acpPkgFakeAgentBin
}

type agyCountingDecider struct {
	calls    atomic.Int32
	optionID string
}

func (d *agyCountingDecider) Decide(_ context.Context, _ string, _ []PermissionOption) (string, error) {
	d.calls.Add(1)
	return d.optionID, nil
}

func TestAntigravity_PerModelThinkingOptions_OrchestratorHasNone(t *testing.T) {
	bin := buildACPPkgFakeAgent(t)
	methodLog := filepath.Join(t.TempDir(), "methods.log")
	t.Setenv("FAKEAGENT_DEFER_SCENARIO", "none")
	t.Setenv("FAKEAGENT_METHOD_LOG", methodLog)

	_, wm, _ := newTestStoreAndManager(t)
	task := newTestTaskUnder(t, wm)
	r := New(wm, WithACPCommand(providerAntigravity, []string{bin, "agy-models"}))

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	if err := r.probeACPModes(ctx, providerAntigravity); err != nil {
		t.Fatalf("probeACPModes() error = %v", err)
	}

	cat, ok := r.ProviderCatalogFor(providerAntigravity)
	if !ok {
		t.Fatalf("ProviderCatalogFor(%q) not found", providerAntigravity)
	}
	if !cat.ModelsDiscovered {
		t.Fatalf("ModelsDiscovered = false, want true")
	}

	byID := map[string]ModelInfo{}
	for _, m := range cat.Models {
		byID[m.ID] = m
	}

	neon, ok := byID["gemini-4-neon"]
	if !ok {
		t.Fatalf("missing gemini-4-neon in discovered models: %+v", cat.Models)
	}
	if !neon.Default {
		t.Errorf("gemini-4-neon Default = false, want true")
	}
	if neon.DefaultEffort != "medium" {
		t.Errorf("gemini-4-neon DefaultEffort = %q, want medium", neon.DefaultEffort)
	}
	var gotEfforts []string
	for _, e := range neon.Efforts {
		gotEfforts = append(gotEfforts, e.ID)
	}
	if strings.Join(gotEfforts, ",") != "low,medium,high" {
		t.Errorf("gemini-4-neon Efforts = %v, want [low medium high]", gotEfforts)
	}

	orch, ok := byID["orchestrator"]
	if !ok {
		t.Fatalf("missing orchestrator in discovered models: %+v", cat.Models)
	}
	if len(orch.Efforts) != 0 || orch.DefaultEffort != "" {
		t.Errorf("orchestrator Efforts = %+v, DefaultEffort = %q, want empty", orch.Efforts, orch.DefaultEffort)
	}

	probeLog, err := os.ReadFile(methodLog)
	if err != nil {
		t.Fatalf("read probe method log: %v", err)
	}
	for _, want := range []string{
		"session/set_config_option:model=orchestrator",
		"session/set_config_option:model=gemini-4-neon",
	} {
		if !strings.Contains(string(probeLog), want) {
			t.Fatalf("probe method log = %q, want %q", string(probeLog), want)
		}
	}

	// Clear log before running a prompt with explicit thinkingLevel="high".
	if err := os.WriteFile(methodLog, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	events := make(chan Event)
	errCh := make(chan error, 1)
	go func() {
		errCh <- r.RunPrompt(ctx, task.ID, task.ID, providerAntigravity, "hi", nil, PermissionSettings{}, "high", "gemini-4-neon", events)
	}()
	drainEvents(events)
	if err := <-errCh; err != nil {
		t.Fatalf("RunPrompt() error = %v", err)
	}
	rawLog, err := os.ReadFile(methodLog)
	if err != nil {
		t.Fatalf("read method log: %v", err)
	}
	if !strings.Contains(string(rawLog), "session/set_config_option:thought-level=high") {
		t.Fatalf("method log = %q, want session/set_config_option:thought-level=high", string(rawLog))
	}
}

func TestAntigravity_ResolveLevel_PerModelAndOrchestrator(t *testing.T) {
	t.Parallel()
	catalog := ProviderInfo{
		ID:                      providerAntigravity,
		Runner:                  string(providers.RunnerACP),
		PerModelThinkingOptions: true,
		ModelsDiscovered:        true,
		Models: []ModelInfo{
			{
				ID:            "gemini-4-neon",
				Default:       true,
				Efforts:       []EffortInfo{{ID: "low"}, {ID: "medium"}, {ID: "high"}},
				DefaultEffort: "medium",
			},
			{
				ID: "orchestrator",
			},
		},
	}

	cases := []struct {
		name     string
		model    string
		level    ThinkingLevel
		explicit bool
		want     ThinkingLevel
		wantNote bool
		wantErr  string
	}{
		{"valid explicit on named model", "gemini-4-neon", "high", true, "high", false, ""},
		{"valid explicit on default model", "", "low", true, "low", false, ""},
		{"invalid explicit on named model", "gemini-4-neon", "xhigh", true, "", false, "supported: low, medium, high"},
		{"invalid inherited on named model drops with note", "gemini-4-neon", "xhigh", false, "", true, ""},
		{"explicit level on orchestrator rejected", "orchestrator", "high", true, "", false, "takes no reasoning level"},
		{"inherited level on orchestrator drops with note", "orchestrator", "high", false, "", true, ""},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, note, err := ResolveLevel(catalog, providers.RunnerACP, tc.model, tc.level, tc.explicit)
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("err = %v, want containing %q", err, tc.wantErr)
				}
				return
			}
			if err != nil || got != tc.want || (note != "") != tc.wantNote {
				t.Fatalf("got (%q, %q, %v), want level=%q note=%v", got, note, err, tc.want, tc.wantNote)
			}
		})
	}
}

func TestAntigravity_WaitForInitialCommandsBeforeFirstPrompt(t *testing.T) {
	bin := buildACPPkgFakeAgent(t)
	methodLog := filepath.Join(t.TempDir(), "methods.log")
	t.Setenv("FAKEAGENT_LATE_COMMANDS_MS", "60")
	t.Setenv("FAKEAGENT_DEFER_SCENARIO", "none")
	t.Setenv("FAKEAGENT_METHOD_LOG", methodLog)

	_, wm, _ := newTestStoreAndManager(t)
	task := newTestTaskUnder(t, wm)
	r := New(wm, WithACPCommand(providerAntigravity, []string{bin}))

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	events := make(chan Event)
	errCh := make(chan error, 1)
	go func() {
		errCh <- r.RunPrompt(ctx, task.ID, task.ID, providerAntigravity, "hi", nil, PermissionSettings{}, "", "", events)
	}()
	drainEvents(events)
	if err := <-errCh; err != nil {
		t.Fatalf("RunPrompt() error = %v", err)
	}

	raw, err := os.ReadFile(methodLog)
	if err != nil {
		t.Fatalf("read method log: %v", err)
	}
	logStr := string(raw)
	cmdIdx := strings.Index(logStr, "sent:available_commands_update")
	promptIdx := strings.Index(logStr, "session/prompt")
	if cmdIdx < 0 || promptIdx < 0 || cmdIdx >= promptIdx {
		t.Fatalf("expected available_commands_update before session/prompt; log:\n%s", logStr)
	}
}

func TestAntigravity_LoadReplayQuietPeriod(t *testing.T) {
	bin := buildACPPkgFakeAgent(t)
	dir := t.TempDir()
	lateReplayFile := filepath.Join(dir, "late-replay.json")
	lateJSON := `[{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"late-replay-chunk"}}]`
	if err := os.WriteFile(lateReplayFile, []byte(lateJSON), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("FAKEAGENT_LATE_REPLAY", lateReplayFile)
	t.Setenv("FAKEAGENT_LATE_REPLAY_MS", "60")

	r := New(nil, WithACPCommand(providerAntigravity, []string{bin}))
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	evs, err := r.ReplayACPSession(ctx, providerAntigravity, "fake-session-1", dir, 1<<20)
	if err != nil {
		t.Fatalf("ReplayACPSession() error = %v", err)
	}
	found := false
	for _, e := range evs {
		if e.Type == EventTypeText && e.Text == "late-replay-chunk" {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("late replay chunk not captured in events: %+v", evs)
	}
}

func TestAntigravity_DeferTurn_RunningToolDaemonAndRecurringSchedule(t *testing.T) {
	bin := buildACPPkgFakeAgent(t)

	t.Run("running tool holds turn open for follow-up", func(t *testing.T) {
		t.Setenv("FAKEAGENT_DEFER_SCENARIO", "running")
		_, wm, _ := newTestStoreAndManager(t)
		task := newTestTaskUnder(t, wm)
		r := New(wm, WithACPCommand(providerAntigravity, []string{bin}))

		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()

		events := make(chan Event)
		errCh := make(chan error, 1)
		go func() {
			errCh <- r.RunPrompt(ctx, task.ID, task.ID, providerAntigravity, "hi", nil, PermissionSettings{}, "", "", events)
		}()
		got := drainEvents(events)
		if err := <-errCh; err != nil {
			t.Fatalf("RunPrompt() error = %v", err)
		}
		joined := strings.Join(eventTexts(got), "")
		if !strings.Contains(joined, "follow-up done") {
			t.Fatalf("texts = %q, want follow-up reply after deferred tool finished", joined)
		}
	})

	for _, scenario := range []string{"daemon", "recurring_schedule"} {
		t.Run(scenario+" does not hold turn open", func(t *testing.T) {
			t.Setenv("FAKEAGENT_DEFER_SCENARIO", scenario)
			_, wm, _ := newTestStoreAndManager(t)
			task := newTestTaskUnder(t, wm)
			r := New(wm, WithACPCommand(providerAntigravity, []string{bin}))

			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()

			start := time.Now()
			events := make(chan Event)
			errCh := make(chan error, 1)
			go func() {
				errCh <- r.RunPrompt(ctx, task.ID, task.ID, providerAntigravity, "hi", nil, PermissionSettings{}, "", "", events)
			}()
			got := drainEvents(events)
			if err := <-errCh; err != nil {
				t.Fatalf("RunPrompt() error = %v", err)
			}
			if elapsed := time.Since(start); elapsed > 5*time.Second {
				t.Fatalf("%s took %v, should not have waited on deferred quiet limit", scenario, elapsed)
			}
			hasDone := false
			for _, e := range got {
				if e.Type == EventTypeDone {
					hasDone = true
				}
			}
			if !hasDone {
				t.Fatalf("expected EventTypeDone in %+v", got)
			}
		})
	}
}

func TestAntigravity_DefaultModeRaisesPermissionCard(t *testing.T) {
	t.Parallel()
	wm, task := newTestTask(t, "permission")
	r := New(wm, WithACPCommand(providerAntigravity, []string{fakeACPAgentPath, "modes:session"}))

	cat, ok := r.ProviderCatalogFor(providerAntigravity)
	if !ok {
		t.Fatalf("ProviderCatalogFor(%q) not found", providerAntigravity)
	}
	if cat.DefaultMode == "full-access" {
		t.Fatalf("DefaultMode = %q, must not default to full-access", cat.DefaultMode)
	}
	if ModeAutoApproves(cat, PermissionSettings{}) {
		t.Fatalf("ModeAutoApproves(empty) = true, want false")
	}

	decider := &agyCountingDecider{optionID: "allow-1"}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	events := make(chan Event)
	errCh := make(chan error, 1)
	go func() {
		errCh <- r.RunPrompt(ctx, task.ID, task.ID, providerAntigravity, "hi", decider, PermissionSettings{Mode: ""}, "", "", events)
	}()
	got := drainEvents(events)
	if err := <-errCh; err != nil {
		t.Fatalf("RunPrompt() error = %v", err)
	}
	if decider.calls.Load() == 0 {
		t.Fatalf("decider was not invoked for default mode; expected permission card to be raised")
	}
	if texts := eventTexts(got); len(texts) != 1 || texts[0] != "chose:allow-1" {
		t.Fatalf("got texts %v, want [chose:allow-1]", texts)
	}
}

func TestAntigravity_FullAccessMapsToNativeDefault(t *testing.T) {
	bin := buildACPPkgFakeAgent(t)
	methodLog := filepath.Join(t.TempDir(), "methods.log")
	// Start the fake agent in a NON-default mode ("accept_edits") so we can prove the
	// wire actually receives session/set_mode with modeId="default" for full-access.
	t.Setenv("FAKEAGENT_INITIAL_MODE", "accept_edits")
	t.Setenv("FAKEAGENT_DEFER_SCENARIO", "none")
	t.Setenv("FAKEAGENT_METHOD_LOG", methodLog)

	_, wm, _ := newTestStoreAndManager(t)
	task := newTestTaskUnder(t, wm)
	r := New(wm, WithACPCommand(providerAntigravity, []string{bin}))

	cat, ok := r.ProviderCatalogFor(providerAntigravity)
	if !ok {
		t.Fatalf("ProviderCatalogFor(%q) not found", providerAntigravity)
	}
	var fullAccess *ModeInfo
	for i := range cat.Modes {
		if cat.Modes[i].ID == "full-access" {
			fullAccess = &cat.Modes[i]
			break
		}
	}
	if fullAccess == nil || !fullAccess.AutoApproves {
		t.Fatalf("full-access mode missing or not AutoApproves in static catalog: %+v", cat.Modes)
	}
	if !ModeAutoApproves(cat, PermissionSettings{Mode: "full-access"}) {
		t.Fatalf("ModeAutoApproves(full-access) = false, want true")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	events := make(chan Event)
	errCh := make(chan error, 1)
	go func() {
		errCh <- r.RunPrompt(ctx, task.ID, task.ID, providerAntigravity, "hi", nil, PermissionSettings{Mode: "full-access"}, "", "", events)
	}()
	got := drainEvents(events)
	if err := <-errCh; err != nil {
		t.Fatalf("RunPrompt(full-access) error = %v", err)
	}
	rawLog, err := os.ReadFile(methodLog)
	if err != nil {
		t.Fatalf("read method log: %v", err)
	}
	if !strings.Contains(string(rawLog), "session/set_mode:default") {
		t.Fatalf("method log = %q, want wire session/set_mode:default for full-access", string(rawLog))
	}
	sawInitialFullAccess := false
	for _, e := range got {
		if e.Type == EventTypePermissionModeChanged && e.Initial && e.Text == "full-access" {
			sawInitialFullAccess = true
		}
	}
	if !sawInitialFullAccess {
		t.Fatalf("missing initial EventTypePermissionModeChanged=full-access in %+v", got)
	}

	// When a decider IS installed (all real runs via internal/runs), full-access
	// must NOT bypass the decider so live switches, seat floor, and audit pairs
	// stay active.
	wm2, task2 := newTestTask(t, "permission")
	r2 := New(wm2, WithACPCommand(providerAntigravity, []string{fakeACPAgentPath, "modes:session"}))
	decider := &agyCountingDecider{optionID: "allow-1"}
	events2 := make(chan Event)
	errCh2 := make(chan error, 1)
	go func() {
		errCh2 <- r2.RunPrompt(ctx, task2.ID, task2.ID, providerAntigravity, "hi", decider, PermissionSettings{Mode: "full-access"}, "", "", events2)
	}()
	drainEvents(events2)
	if err := <-errCh2; err != nil {
		t.Fatalf("RunPrompt(full-access with decider) error = %v", err)
	}
	if decider.calls.Load() != 1 {
		t.Fatalf("decider was called %d times under full-access, want 1 (decider stays in the loop)", decider.calls.Load())
	}

	// After the run recorded the agent's advertised modes, full-access must
	// still be present in the catalog while defaultMode remains "default".
	catAfter, _ := r2.ProviderCatalogFor(providerAntigravity)
	if !catAfter.ModesDiscovered {
		t.Fatalf("ModesDiscovered = false after run")
	}
	if catAfter.DefaultMode != "default" {
		t.Fatalf("DefaultMode after discovery = %q, want default", catAfter.DefaultMode)
	}
	hasFull := false
	for _, m := range catAfter.Modes {
		if m.ID == "full-access" && m.AutoApproves {
			hasFull = true
		}
	}
	if !hasFull {
		t.Fatalf("full-access missing after discovery: %+v", catAfter.Modes)
	}
}

func TestAntigravity_CurrentModeUpdateDuringFullAccessDoesNotDesync(t *testing.T) {
	bin := buildACPPkgFakeAgent(t)
	t.Setenv("FAKEAGENT_DEFER_SCENARIO", "mode_updates")
	t.Setenv("FAKEAGENT_MODE_UPDATES", "default,accept_edits")

	_, wm, _ := newTestStoreAndManager(t)
	task := newTestTaskUnder(t, wm)
	r := New(wm, WithACPCommand(providerAntigravity, []string{bin}))

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	events := make(chan Event)
	errCh := make(chan error, 1)
	go func() {
		errCh <- r.RunPrompt(ctx, task.ID, task.ID, providerAntigravity, "hi", nil, PermissionSettings{Mode: "full-access"}, "", "", events)
	}()
	got := drainEvents(events)
	if err := <-errCh; err != nil {
		t.Fatalf("RunPrompt() error = %v", err)
	}
	var modes []string
	for _, e := range got {
		if e.Type == EventTypePermissionModeChanged {
			modes = append(modes, e.Text)
		}
	}
	// Initial "full-access", then wire "default" mapped back to "full-access",
	// then genuine agent switch to "accept_edits".
	want := "full-access,full-access,accept_edits"
	if strings.Join(modes, ",") != want {
		t.Fatalf("permission mode events = %v, want [%s]", modes, want)
	}
}

func TestACP_OtherProviderIgnoresThinkingLevelWhenFlagOff(t *testing.T) {
	// An opencode/GLM-like ACP provider has PerModelThinkingOptions=false.
	// Even with ModelsDiscovered=true, an explicit thinking level must produce
	// the historical "ignored" note (never a hard error) and send no
	// session/set_config_option for thought_level.
	catalog := ProviderInfo{
		ID:                      Provider(providers.IDOpenCode),
		Runner:                  string(providers.RunnerACP),
		PerModelThinkingOptions: false,
		ModelsDiscovered:        true,
		Models: []ModelInfo{
			{ID: "default-model", Label: "Default", Default: true},
		},
	}
	got, note, err := ResolveLevel(catalog, providers.RunnerACP, "default-model", "high", true)
	if err != nil {
		t.Fatalf("ResolveLevel(opencode, explicit high) err = %v, want nil (ignored with note)", err)
	}
	if got != "" || !strings.Contains(note, "ignored") {
		t.Fatalf("ResolveLevel(opencode, explicit high) = (%q, %q), want (\"\", ignored note)", got, note)
	}

	bin := buildACPPkgFakeAgent(t)
	methodLog := filepath.Join(t.TempDir(), "methods.log")
	t.Setenv("FAKEAGENT_DEFER_SCENARIO", "none")
	t.Setenv("FAKEAGENT_METHOD_LOG", methodLog)

	_, wm, _ := newTestStoreAndManager(t)
	task := newTestTaskUnder(t, wm)
	r := New(wm, WithACPCommand(Provider(providers.IDOpenCode), []string{bin, "agy-models"}))

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	events := make(chan Event)
	errCh := make(chan error, 1)
	go func() {
		errCh <- r.RunPrompt(ctx, task.ID, task.ID, Provider(providers.IDOpenCode), "hi", nil, PermissionSettings{}, "high", "", events)
	}()
	evts := drainEvents(events)
	if err := <-errCh; err != nil {
		t.Fatalf("RunPrompt(opencode, thinking=high) error = %v", err)
	}
	sawNote := false
	for _, e := range evts {
		if e.Type == EventTypeSessionNote && strings.Contains(e.Text, "ignored") {
			sawNote = true
		}
	}
	if !sawNote {
		t.Fatalf("expected session note ignoring reasoning level on opencode, got events: %+v", evts)
	}
	rawLog, err := os.ReadFile(methodLog)
	if err != nil {
		t.Fatalf("read method log: %v", err)
	}
	if strings.Contains(string(rawLog), "session/set_config_option:thought-level=") {
		t.Fatalf("opencode sent thought_level set_config_option when PerModelThinkingOptions=false: %q", string(rawLog))
	}
}
