package runs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/taskrunner"
)

// TestTimeline_ProviderSwitch_RecordsBoundary verifies #1295 AC1:
// one daemon-owned timeline per chat, per-provider session handles preserved
// across switches, and each provider switch recorded as a timeline boundary.
func TestTimeline_ProviderSwitch_RecordsBoundary(t *testing.T) {
	t.Parallel()
	e := newCarryTestEnv(t)
	chat, err := e.st.CreateChatWithSeed(e.task.ID, "timeline", true)
	if err != nil {
		t.Fatal(err)
	}

	run1, mode1 := e.carryOf(t, chat.ID, taskrunner.ProviderGLM, "turn one on glm")
	if mode1 != store.RunCarryNone {
		t.Fatalf("turn 1 carry = %q, want %q", mode1, store.RunCarryNone)
	}
	run2, mode2 := e.carryOf(t, chat.ID, taskrunner.ProviderKimi, "turn two on kimi", WithSwitchProvider())
	if mode2 != store.RunCarrySummary {
		t.Fatalf("turn 2 carry = %q, want %q", mode2, store.RunCarrySummary)
	}
	run3, mode3 := e.carryOf(t, chat.ID, taskrunner.ProviderGLM, "turn three back on glm", WithSwitchProvider())
	if mode3 != store.RunCarryNative {
		t.Fatalf("turn 3 carry = %q, want %q", mode3, store.RunCarryNative)
	}

	// All three turns belong to the one chat timeline.
	runsOnChat, err := e.st.ListUserRunsByChat(chat.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(runsOnChat) != 3 || runsOnChat[0].ID != run1 || runsOnChat[1].ID != run2 || runsOnChat[2].ID != run3 {
		t.Fatalf("timeline runs = %d, want [%s, %s, %s]", len(runsOnChat), run1, run2, run3)
	}

	// Both providers have distinct saved session handles on the chat.
	sessions, err := e.st.ListChatProviderSessions(chat.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, prov := range []string{string(taskrunner.ProviderGLM), string(taskrunner.ProviderKimi)} {
		raw, ok := sessions[prov]
		if !ok || raw == "" {
			t.Fatalf("missing saved session handle for provider %q: %+v", prov, sessions)
		}
		var h taskrunner.SessionHandle
		if err := json.Unmarshal([]byte(raw), &h); err != nil {
			t.Fatalf("unmarshal session handle for %q: %v", prov, err)
		}
		if string(h.Provider) != prov || h.SessionID == "" {
			t.Fatalf("provider %q handle = %+v, want matching provider and session id", prov, h)
		}
	}

	// Two switch boundaries recorded in timeline order.
	boundaries, err := e.reg.ListTimelineBoundaries(chat.ID, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(boundaries) != 2 {
		t.Fatalf("boundaries = %d, want 2: %+v", len(boundaries), boundaries)
	}
	b1, b2 := boundaries[0], boundaries[1]
	if b1.FromProvider != string(taskrunner.ProviderGLM) || b1.ToProvider != string(taskrunner.ProviderKimi) ||
		b1.BeforeRunID != run1 || b1.AfterRunID != run2 || b1.Reason != store.BoundaryReasonSwitch || b1.CarryMode != store.RunCarrySummary {
		t.Fatalf("boundary 1 = %+v", b1)
	}
	if b2.FromProvider != string(taskrunner.ProviderKimi) || b2.ToProvider != string(taskrunner.ProviderGLM) ||
		b2.BeforeRunID != run2 || b2.AfterRunID != run3 || b2.Reason != store.BoundaryReasonSwitch || b2.CarryMode != store.RunCarryNative {
		t.Fatalf("boundary 2 = %+v", b2)
	}
}

// TestTimeline_SeededContinuation_WithinBudget verifies #1295 AC2:
// on switch, the next turn starts the new provider seeded with bounded history
// (within a configurable token budget, with recent turns plus a summary of
// older turns) and the task's brief.
func TestTimeline_SeededContinuation_WithinBudget(t *testing.T) {
	t.Parallel()
	e := newCarryTestEnv(t)

	// Give the task a distinctive title (brief) and configure a tight budget.
	const briefTitle = "Ship cross-provider timeline #1295"
	task, err := e.wm.CreateTask(e.task.WorkspaceID, nil, briefTitle)
	if err != nil {
		t.Fatal(err)
	}
	chat, err := e.st.CreateChatWithSeed(task.ID, "budget-chat", true)
	if err != nil {
		t.Fatal(err)
	}

	const budgetTokens = 500
	e.reg.SetCompactSettings(CompactSettings{
		KeepTurns:    2,
		Budget:       6000,
		SwitchBudget: budgetTokens,
	})

	// Seed 6 finished turns on GLM with large prompt & reply payloads so older
	// turns must be summarised and bounded to fit within budgetTokens.
	for i := 1; i <= 6; i++ {
		prompt := fmt.Sprintf("turn-%d-prompt %s", i, strings.Repeat("alpha ", 80))
		runID, err := e.reg.Start(context.Background(), e.wm, e.runner, task.ID, chat.ID, taskrunner.ProviderGLM, prompt, taskrunner.PermissionSettings{}, "")
		if err != nil {
			t.Fatalf("Start turn %d: %v", i, err)
		}
		waitForStatus(t, e.reg, runID, StatusDone, 10*time.Second)
	}

	// Switch to Kimi: should start fresh seeded with bounded history + task brief.
	switchRunID, err := e.reg.Start(context.Background(), e.wm, e.runner, task.ID, chat.ID, taskrunner.ProviderKimi, "continue on kimi", taskrunner.PermissionSettings{}, "", WithSwitchProvider())
	if err != nil {
		t.Fatalf("Start switch: %v", err)
	}
	st := waitForStatus(t, e.reg, switchRunID, StatusDone, 10*time.Second)
	if st.Carry != store.RunCarrySummary {
		t.Fatalf("switch run carry = %q, want %q", st.Carry, store.RunCarrySummary)
	}

	seed, err := e.st.GetRunCarriedSeed(switchRunID)
	if err != nil {
		t.Fatal(err)
	}
	if seed == "" {
		t.Fatal("carried seed is empty")
	}
	if gotTokens := EstimateTokens(len(seed)); gotTokens > budgetTokens {
		t.Fatalf("carried seed tokens = %d (%d bytes), exceeds budget %d tokens", gotTokens, len(seed), budgetTokens)
	}
	if !strings.Contains(seed, briefTitle) {
		t.Fatalf("carried seed missing task brief %q:\n%s", briefTitle, seed)
	}
	if !strings.Contains(seed, "Summary of older turns:") {
		t.Fatalf("carried seed missing older-turns summary:\n%s", seed)
	}
	if !strings.Contains(seed, "Recent turns, verbatim:") {
		t.Fatalf("carried seed missing recent turns section:\n%s", seed)
	}
	if !strings.Contains(seed, "turn-6-prompt") {
		t.Fatalf("carried seed missing newest turn:\n%s", seed)
	}
	if !strings.Contains(seed, forkSeedEnd) {
		t.Fatalf("carried seed missing end boundary marker:\n%s", seed)
	}

	// Stored run prompt remains the user's own text, while the delivered prompt
	// carried the seed ahead of it.
	row, err := e.st.GetRun(switchRunID)
	if err != nil {
		t.Fatal(err)
	}
	if row.Prompt != "continue on kimi" {
		t.Fatalf("stored run prompt = %q, want %q", row.Prompt, "continue on kimi")
	}
	e.reg.mu.Lock()
	delivered := e.reg.runs[switchRunID].deliveredPrompt
	e.reg.mu.Unlock()
	if !strings.HasPrefix(delivered, seed) || !strings.HasSuffix(delivered, "continue on kimi") {
		t.Fatalf("deliveredPrompt did not prepend seed ahead of user prompt")
	}
}

// TestTimeline_SwitchKeepsPolicyAndOwner verifies #1295 AC2:
// switching providers changes only provider/model for the next turn; the
// owning agent/task/chat, permission policy, and profile stay the same, and
// workspace policy restrictions still apply.
func TestTimeline_SwitchKeepsPolicyAndOwner(t *testing.T) {
	t.Parallel()
	e := newCarryTestEnv(t)

	prof, err := e.st.CreateAgentProfile(store.AgentProfile{
		Name:           "lead-owner",
		Provider:       string(taskrunner.ProviderGLM),
		PermissionMode: "default",
		Instructions:   "stay within scope",
	})
	if err != nil {
		t.Fatal(err)
	}
	chat, err := e.st.CreateChatWithSeed(e.task.ID, "owner-chat", true)
	if err != nil {
		t.Fatal(err)
	}

	// Turn 1 starts under prof on GLM.
	run1, err := e.reg.Start(context.Background(), e.wm, e.runner, e.task.ID, chat.ID, taskrunner.ProviderGLM, "initial task", taskrunner.PermissionSettings{Mode: "default"}, "", WithProfile(prof.ID))
	if err != nil {
		t.Fatalf("Start turn 1: %v", err)
	}
	waitForStatus(t, e.reg, run1, StatusDone, 10*time.Second)

	// Switch to Kimi without passing a new profile or permission mode:
	// owning task, chat, profile, and permission policy stay the same.
	run2, err := e.reg.Start(context.Background(), e.wm, e.runner, e.task.ID, chat.ID, taskrunner.ProviderKimi, "continue on kimi", taskrunner.PermissionSettings{}, "", WithSwitchProvider())
	if err != nil {
		t.Fatalf("Start switch turn 2: %v", err)
	}
	waitForStatus(t, e.reg, run2, StatusDone, 10*time.Second)

	row1, err := e.st.GetRun(run1)
	if err != nil {
		t.Fatal(err)
	}
	row2, err := e.st.GetRun(run2)
	if err != nil {
		t.Fatal(err)
	}
	if row2.TaskID != row1.TaskID || row2.ChatID != row1.ChatID {
		t.Fatalf("owner changed: task %d->%d chat %d->%d", row1.TaskID, row2.TaskID, row1.ChatID, row2.ChatID)
	}
	if row2.ProfileID != prof.ID {
		t.Fatalf("switched run ProfileID = %d, want owning profile %d", row2.ProfileID, prof.ID)
	}
	if row2.PermissionMode != row1.PermissionMode || row2.AutoAccept != row1.AutoAccept {
		t.Fatalf("permission policy changed: (%q, %v) -> (%q, %v)", row1.PermissionMode, row1.AutoAccept, row2.PermissionMode, row2.AutoAccept)
	}
	if row2.Provider != string(taskrunner.ProviderKimi) {
		t.Fatalf("provider = %q, want %q", row2.Provider, taskrunner.ProviderKimi)
	}

	// Workspace policy still blocks switching to a disallowed provider and rolls
	// the chat back cleanly to Kimi.
	if _, err := e.st.SetWorkspacePolicy(e.task.WorkspaceID, store.WorkspacePolicy{
		AllowProviders: []string{string(taskrunner.ProviderKimi)},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.reg.Start(context.Background(), e.wm, e.runner, e.task.ID, chat.ID, taskrunner.ProviderGLM, "blocked switch", taskrunner.PermissionSettings{}, "", WithSwitchProvider()); err == nil {
		t.Fatal("switch to policy-disallowed provider was accepted")
	}
	after, err := e.st.GetChat(chat.ID)
	if err != nil {
		t.Fatal(err)
	}
	if after.Provider == nil || *after.Provider != string(taskrunner.ProviderKimi) {
		t.Fatalf("chat provider after refused switch = %v, want %q", after.Provider, taskrunner.ProviderKimi)
	}
}

// TestTimeline_RewindToBoundary verifies #1295 AC3:
// rewinding to a recorded boundary retires turns from that boundary onward
// (leaving them stored, never deleted), restores the prior provider and its
// saved handle when still valid, and invalidates stale handles when the prior
// provider also ran after the boundary.
func TestTimeline_RewindToBoundary(t *testing.T) {
	t.Parallel()
	e := newCarryTestEnv(t)
	chat, err := e.st.CreateChatWithSeed(e.task.ID, "rewind-chat", true)
	if err != nil {
		t.Fatal(err)
	}

	run1, _ := e.carryOf(t, chat.ID, taskrunner.ProviderGLM, "glm turn 1")
	run2, _ := e.carryOf(t, chat.ID, taskrunner.ProviderKimi, "kimi turn 2", WithSwitchProvider())
	run3, _ := e.carryOf(t, chat.ID, taskrunner.ProviderKimi, "kimi turn 3")

	boundaries, err := e.reg.ListTimelineBoundaries(chat.ID, false)
	if err != nil || len(boundaries) != 1 {
		t.Fatalf("boundaries = %+v, %v; want 1", boundaries, err)
	}
	b1 := boundaries[0]

	res, err := e.reg.RewindChatToBoundary(chat.ID, b1.ID)
	if err != nil {
		t.Fatalf("RewindChatToBoundary: %v", err)
	}
	if res.RestoredProvider != string(taskrunner.ProviderGLM) || !res.ResumedHandle {
		t.Fatalf("rewind result = %+v, want restored glm with resumed handle", res)
	}
	if len(res.RetiredRunIDs) != 2 || res.RetiredRunIDs[0] != run2 || res.RetiredRunIDs[1] != run3 {
		t.Fatalf("retired runs = %v, want [%s, %s]", res.RetiredRunIDs, run2, run3)
	}

	// Retired turns remain stored with retired_at stamped, never deleted.
	for _, id := range []string{run2, run3} {
		r, err := e.st.GetRun(id)
		if err != nil {
			t.Fatalf("GetRun(%s) after rewind: %v", id, err)
		}
		if r.RetiredAt == nil {
			t.Fatalf("run %s RetiredAt is nil after rewind", id)
		}
	}
	r1, err := e.st.GetRun(run1)
	if err != nil || r1.RetiredAt != nil {
		t.Fatalf("run1 = %+v (%v), want non-retired", r1, err)
	}

	// Active timeline (store + registry) shows only run1; active boundaries empty.
	activeRuns := e.reg.ListFiltered(0, chat.ID, "")
	if len(activeRuns) != 1 || activeRuns[0].ID != run1 {
		t.Fatalf("active registry runs = %+v, want only %s", activeRuns, run1)
	}
	activeBounds, err := e.reg.ListTimelineBoundaries(chat.ID, false)
	if err != nil || len(activeBounds) != 0 {
		t.Fatalf("active boundaries = %+v (%v), want 0", activeBounds, err)
	}
	allBounds, err := e.reg.ListTimelineBoundaries(chat.ID, true)
	if err != nil || len(allBounds) != 1 || allBounds[0].RewoundAt == nil {
		t.Fatalf("all boundaries = %+v (%v), want 1 rewound", allBounds, err)
	}

	// Rewinding the same boundary again is refused.
	if _, err := e.reg.RewindChatToBoundary(chat.ID, b1.ID); !errors.Is(err, store.ErrBoundaryAlreadyRewound) {
		t.Fatalf("second rewind err = %v, want ErrBoundaryAlreadyRewound", err)
	}

	// Kimi's handle was cleared; GLM's pre-boundary handle was preserved so
	// turn 4 resumes GLM natively without needing a switch.
	sessions, err := e.st.ListChatProviderSessions(chat.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, hasKimi := sessions[string(taskrunner.ProviderKimi)]; hasKimi {
		t.Fatalf("kimi session handle survived rewind: %+v", sessions)
	}
	if _, hasGLM := sessions[string(taskrunner.ProviderGLM)]; !hasGLM {
		t.Fatalf("glm session handle lost on rewind: %+v", sessions)
	}
	run4, mode4 := e.carryOf(t, chat.ID, taskrunner.ProviderGLM, "glm turn 4 after rewind")
	if mode4 != store.RunCarryNative {
		t.Fatalf("turn 4 carry = %q, want %q", mode4, store.RunCarryNative)
	}

	// Second case: GLM -> Kimi (b2) -> GLM (b3), then rewind to b2.
	// Because GLM also ran AFTER b2, GLM's handle is stale and invalidated, so
	// the next turn on GLM starts fresh with a seeded summary of the active turns.
	_, _ = e.carryOf(t, chat.ID, taskrunner.ProviderKimi, "kimi branch", WithSwitchProvider())
	_, _ = e.carryOf(t, chat.ID, taskrunner.ProviderGLM, "glm after kimi", WithSwitchProvider())
	bounds2, err := e.reg.ListTimelineBoundaries(chat.ID, false)
	if err != nil || len(bounds2) != 2 {
		t.Fatalf("bounds2 = %+v (%v), want 2", bounds2, err)
	}
	res2, err := e.reg.RewindChatToBoundary(chat.ID, bounds2[0].ID)
	if err != nil {
		t.Fatalf("RewindChatToBoundary(b2): %v", err)
	}
	if res2.ResumedHandle || !res2.NeedsSeed {
		t.Fatalf("res2 = %+v, want ResumedHandle=false NeedsSeed=true", res2)
	}
	runAfterStale, modeAfterStale := e.carryOf(t, chat.ID, taskrunner.ProviderGLM, "glm fresh after stale rewind")
	if modeAfterStale != store.RunCarrySummary {
		t.Fatalf("turn after stale rewind carry = %q, want %q", modeAfterStale, store.RunCarrySummary)
	}
	seed, err := e.st.GetRunCarriedSeed(runAfterStale)
	if err != nil || !strings.Contains(seed, "glm turn 4 after rewind") {
		t.Fatalf("post-rewind seed = %q (%v), want turn 4 (%s) included", seed, err, run4)
	}
}

// TestQuotaFallback_SwitchesInPlace verifies #1295 AC4:
// with chat.fallbackInPlace enabled, a quota failure fallback (E4, #1208)
// switches providers in place on the same chat instead of forking a sibling
// chat, recording a fallback boundary and carrying bounded history.
func TestQuotaFallback_SwitchesInPlace(t *testing.T) {
	t.Parallel()
	e := newFallbackEnv(t, "")
	e.reg.SetFallbackInPlace(true)
	rec := &failoverRecorder{}
	e.reg.SetNotifier(rec)

	pid, _ := fallbackProfiles(t, e.st)
	chat, err := e.wm.DefaultChat(e.task.ID)
	if err != nil {
		t.Fatal(err)
	}

	// Turn 1 succeeds on GLM so there is prior timeline history to carry.
	turn1 := startWithOpts(t, e, "first glm turn", WithProfile(pid))
	waitForStatus(t, e.reg, turn1, StatusDone, 10*time.Second)

	// Turn 2 hits quota exhaustion on GLM.
	writeScenario(t, e.task, "quota-error")
	failedID := startWithOpts(t, e, "second turn hits quota", WithProfile(pid))
	waitForStatus(t, e.reg, failedID, StatusError, 10*time.Second)

	// Fallback switches providers in place on the SAME chat: no sibling chat forked.
	row := successorRow(t, e, failedID)
	waitForStatus(t, e.reg, row.ID, StatusDone, 10*time.Second)
	row, err = e.st.GetRun(row.ID)
	if err != nil {
		t.Fatal(err)
	}

	if extras := extraChats(t, e, e.task.ID); len(extras) != 0 {
		t.Fatalf("in-place fallback created sibling chats: %+v", extras)
	}
	if row.ChatID != chat.ID {
		t.Fatalf("successor ChatID = %d, want original chat %d", row.ChatID, chat.ID)
	}
	if row.Provider != string(taskrunner.ProviderClaudeNative) || row.Model != "haiku" {
		t.Fatalf("successor provider/model = %q/%q, want claude-native/haiku", row.Provider, row.Model)
	}
	if row.ProfileID != pid {
		t.Fatalf("successor ProfileID = %d, want owning profile %d", row.ProfileID, pid)
	}
	if row.FailoverOf != failedID {
		t.Fatalf("successor FailoverOf = %q, want %q", row.FailoverOf, failedID)
	}
	if row.CarryMode != store.RunCarrySummary {
		t.Fatalf("successor CarryMode = %q, want %q", row.CarryMode, store.RunCarrySummary)
	}
	seed, err := e.st.GetRunCarriedSeed(row.ID)
	if err != nil || !strings.Contains(seed, "first glm turn") {
		t.Fatalf("in-place fallback seed = %q (%v), want turn 1 carried", seed, err)
	}

	// Chat is now bound to claude-native and recorded a fallback boundary.
	updatedChat, err := e.wm.GetChat(chat.ID)
	if err != nil {
		t.Fatal(err)
	}
	if updatedChat.Provider == nil || *updatedChat.Provider != string(taskrunner.ProviderClaudeNative) {
		t.Fatalf("chat provider = %v, want claude-native", updatedChat.Provider)
	}
	boundaries, err := e.reg.ListTimelineBoundaries(chat.ID, false)
	if err != nil || len(boundaries) != 1 {
		t.Fatalf("boundaries = %+v (%v), want 1", boundaries, err)
	}
	if boundaries[0].FromProvider != string(taskrunner.ProviderGLM) ||
		boundaries[0].ToProvider != string(taskrunner.ProviderClaudeNative) ||
		boundaries[0].AfterRunID != row.ID ||
		boundaries[0].Reason != store.BoundaryReasonFallback ||
		boundaries[0].CarryMode != store.RunCarrySummary {
		t.Fatalf("fallback boundary = %+v", boundaries[0])
	}

	// Failover notification points at the same chat.
	var gotNotify bool
	for _, c := range rec.calls() {
		if c.from == failedID && c.to == row.ID && c.toChatID == chat.ID {
			gotNotify = true
		}
	}
	if !gotNotify {
		t.Fatalf("missing in-place NotifyRunFailover for chat %d: %+v", chat.ID, rec.calls())
	}
}
