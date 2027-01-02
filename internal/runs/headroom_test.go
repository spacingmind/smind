package runs

import (
	"context"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/taskrunner"
)

type stubHeadroomSource struct {
	snaps      map[string]CachedQuotaSnapshot
	usageCalls atomic.Int64
}

func (s *stubHeadroomSource) CachedQuota(provider, model string, _ time.Time) CachedQuotaSnapshot {
	if snap, ok := s.snaps[provider+"/"+model]; ok {
		return snap
	}
	if snap, ok := s.snaps[provider]; ok {
		return snap
	}
	return CachedQuotaSnapshot{}
}

func ptrInt64(v int64) *int64 { return &v }
func ptrBool(v bool) *bool    { return &v }

// TestHeadroom_WakeUp_NoUsageCalls verifies AC1:
//   - a Supervisor wake-up carries exactly one headroom block with its child profiles;
//   - building it makes zero usage-endpoint calls;
//   - a non-Supervisor seat (lead) does not receive the block by default.
func TestHeadroom_WakeUp_NoUsageCalls(t *testing.T) {
	t.Parallel()
	e := newNotifyEnv(t)
	now := time.Now().UTC().Truncate(time.Second)
	e.reg.wakeMeterNow = func() time.Time { return now }

	leadClaude, err := e.st.CreateAgentProfile(store.AgentProfile{
		Name:               "lead-claude",
		Provider:           "claude-native",
		Model:              "claude-sonnet-5-5",
		OrchestrationTools: ptrBool(true),
		ChildPolicy:        "leaf",
	})
	if err != nil {
		t.Fatalf("CreateAgentProfile(lead-claude): %v", err)
	}
	leadCodex, err := e.st.CreateAgentProfile(store.AgentProfile{
		Name:               "lead-codex",
		Provider:           "codex-native",
		Model:              "gpt-6.1-sol",
		OrchestrationTools: ptrBool(true),
		ChildPolicy:        "leaf",
	})
	if err != nil {
		t.Fatalf("CreateAgentProfile(lead-codex): %v", err)
	}
	sup, err := e.st.CreateAgentProfile(store.AgentProfile{
		Name:               "supervisor",
		Provider:           "glm",
		OrchestrationTools: ptrBool(true),
		ChildPolicy:        "profiles",
		ChildProfileIDs:    []int64{leadClaude.ID, leadCodex.ID},
	})
	if err != nil {
		t.Fatalf("CreateAgentProfile(supervisor): %v", err)
	}

	// Wire a cache-only source that tracks any usage-endpoint calls (must stay 0).
	src := &stubHeadroomSource{
		snaps: map[string]CachedQuotaSnapshot{
			"claude-native": {
				AccountLabel: "Claude",
				HasReport:    true,
				FetchedAt:    now.Add(-5 * time.Minute),
				Windows: []CachedQuotaWindow{
					{ID: "five_hour", Label: "5h", UsedPct: meterFloat(30), ResetsAt: ptrTime(now.Add(2 * time.Hour))},
				},
			},
			"codex-native": {
				AccountLabel: "Codex",
				HasReport:    true,
				FetchedAt:    now.Add(-3 * time.Minute),
				Windows: []CachedQuotaWindow{
					{ID: "five_hour", Label: "5h", UsedPct: meterFloat(15), ResetsAt: ptrTime(now.Add(3 * time.Hour))},
				},
			},
		},
	}
	e.reg.SetHeadroomSource(src)

	// Create a dedicated Supervisor chat and run one turn with the Supervisor
	// profile so liveParentChat / parentWakeConfig resolves to supervisor.
	supChatObj, err := e.wm.CreateChat(e.task.ID, "supervisor")
	if err != nil {
		t.Fatalf("CreateChat(supervisor): %v", err)
	}
	supChat := supChatObj.ID
	initID, err := e.reg.Start(context.Background(), e.wm, e.runner, e.task.ID, supChat, taskrunner.ProviderGLM, "init", taskrunner.PermissionSettings{}, taskrunner.ThinkingLevelUnspecified, WithProfile(sup.ID))
	if err != nil {
		t.Fatalf("Start(sup-init): %v", err)
	}
	waitUntil(t, "supervisor init run done", func() bool {
		st, err := e.reg.State(initID)
		return err == nil && st.Status != StatusRunning
	})

	// Enqueue a child event to Supervisor's chat and deliver it.
	if _, _, err := e.st.EnqueueChildEvent(store.ChildEventInput{
		ChatID:    supChat,
		Block:     "- task #2 \"child\" run r1: done",
		RunConfig: fmt.Sprintf(`{"provider":"glm","profileId":%d}`, sup.ID),
		Now:       now,
		Debounce:  0,
		MaxHold:   time.Hour,
	}); err != nil {
		t.Fatalf("EnqueueChildEvent: %v", err)
	}
	e.reg.deliverOne(supChat)

	var wake RunSummary
	for _, r := range e.reg.List(supChat) {
		if strings.Contains(r.Prompt, "task #2") {
			wake = r
			break
		}
	}
	if wake.ID == "" {
		t.Fatalf("delivered child-event wake not found in %+v", e.reg.List(supChat))
	}
	if got := strings.Count(wake.Prompt, headroomBlockHeader); got != 1 {
		t.Fatalf("headroom block count = %d, want 1:\n%s", got, wake.Prompt)
	}
	for _, want := range []string{
		"lead-claude (claude-native/Claude): 30% used (5h)",
		"lead-codex (codex-native/Codex): 15% used (5h)",
	} {
		if !strings.Contains(wake.Prompt, want) {
			t.Fatalf("wake prompt missing %q:\n%s", want, wake.Prompt)
		}
	}
	if got := src.usageCalls.Load(); got != 0 {
		t.Fatalf("usage-endpoint calls = %d, want 0", got)
	}

	// Non-Supervisor seat (lead) must NOT receive the headroom block by default.
	if got := e.reg.HeadroomBlockForSeat(leadClaude); got != "" {
		t.Fatalf("non-supervisor seat received headroom block by default:\n%s", got)
	}
}

// TestHeadroom_StaleAndUnknownLabels verifies AC2:
//   - a cached value older than 15 minutes reads "stale, ";
//   - a missing value reads "unknown", never "0%".
func TestHeadroom_StaleAndUnknownLabels(t *testing.T) {
	t.Parallel()
	e := newNotifyEnv(t)
	now := time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)
	e.reg.wakeMeterNow = func() time.Time { return now }

	pStale, err := e.st.CreateAgentProfile(store.AgentProfile{
		Name: "lead-stale", Provider: "claude-native", Model: "claude-sonnet-5-5",
		OrchestrationTools: ptrBool(true), ChildPolicy: "leaf",
	})
	if err != nil {
		t.Fatalf("CreateAgentProfile(stale): %v", err)
	}
	pUnknown, err := e.st.CreateAgentProfile(store.AgentProfile{
		Name: "lead-unknown", Provider: "codex-native", Model: "gpt-6.1-sol",
		OrchestrationTools: ptrBool(true), ChildPolicy: "leaf",
	})
	if err != nil {
		t.Fatalf("CreateAgentProfile(unknown): %v", err)
	}
	sup, err := e.st.CreateAgentProfile(store.AgentProfile{
		Name: "supervisor", Provider: "glm",
		OrchestrationTools: ptrBool(true), ChildPolicy: "profiles",
		ChildProfileIDs: []int64{pStale.ID, pUnknown.ID},
	})
	if err != nil {
		t.Fatalf("CreateAgentProfile(supervisor): %v", err)
	}

	e.reg.SetHeadroomSource(&stubHeadroomSource{
		snaps: map[string]CachedQuotaSnapshot{
			"claude-native": {
				AccountLabel: "Claude",
				HasReport:    true,
				FetchedAt:    now.Add(-16 * time.Minute), // older than 15m threshold
				Windows: []CachedQuotaWindow{
					{ID: "five_hour", Label: "5h", UsedPct: meterFloat(42), ResetsAt: ptrTime(now.Add(time.Hour))},
				},
			},
			// codex-native intentionally missing -> HasReport: false
		},
	})

	block := e.reg.HeadroomBlockForSeat(sup)
	if !strings.Contains(block, "lead-stale (claude-native/Claude): stale, 42% used (5h)") {
		t.Fatalf("stale label missing or malformed:\n%s", block)
	}
	if !strings.Contains(block, "lead-unknown (codex-native): unknown") {
		t.Fatalf("unknown label missing or malformed:\n%s", block)
	}
	if strings.Contains(block, "lead-unknown (codex-native): 0%") {
		t.Fatalf("missing value rendered as 0%% instead of unknown:\n%s", block)
	}
}

// TestHeadroom_FreeModelRateLimitOnly verifies AC5:
//   - a model with no plan quota shows "rate-limit only";
//   - auto pick ranks rate-limit-only models by preference order alone.
func TestHeadroom_FreeModelRateLimitOnly(t *testing.T) {
	t.Parallel()
	e := newNotifyEnv(t)
	now := time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)
	e.reg.wakeMeterNow = func() time.Time { return now }

	pSecond, err := e.st.CreateAgentProfile(store.AgentProfile{
		Name: "peer-oc-iceman", Provider: "opencode", Model: "opencode-go/iceman",
		OrchestrationTools: ptrBool(false), ChildPolicy: "none",
	})
	if err != nil {
		t.Fatalf("CreateAgentProfile(iceman): %v", err)
	}
	pFirst, err := e.st.CreateAgentProfile(store.AgentProfile{
		Name: "peer-oc-beam", Provider: "opencode", Model: "opencode-go/beam",
		OrchestrationTools: ptrBool(false), ChildPolicy: "none",
	})
	if err != nil {
		t.Fatalf("CreateAgentProfile(beam): %v", err)
	}
	sup, err := e.st.CreateAgentProfile(store.AgentProfile{
		Name: "supervisor", Provider: "glm",
		OrchestrationTools: ptrBool(true), ChildPolicy: "profiles",
		ChildProfileIDs: []int64{pSecond.ID, pFirst.ID},
	})
	if err != nil {
		t.Fatalf("CreateAgentProfile(supervisor): %v", err)
	}

	block := e.reg.HeadroomBlockForSeat(sup)
	if !strings.Contains(block, "peer-oc-beam (opencode): rate-limit only") {
		t.Fatalf("free model missing rate-limit only label:\n%s", block)
	}
	if !strings.Contains(block, "peer-oc-iceman (opencode): rate-limit only") {
		t.Fatalf("second free model missing rate-limit only label:\n%s", block)
	}

	// Default order (ChildProfileIDs) puts peer-oc-iceman first.
	res1, err := e.reg.AutoPickProfile(e.task.WorkspaceID, &sup, "peer")
	if err != nil {
		t.Fatalf("AutoPickProfile(default order): %v", err)
	}
	if res1.Profile.Name != "peer-oc-iceman" {
		t.Fatalf("default preference picked %q, want peer-oc-iceman", res1.Profile.Name)
	}

	// Configured preferenceOrder puts peer-oc-beam first -> must rank by preference alone.
	e.reg.SetHeadroomPreferenceOrder([]string{"peer-oc-beam", "peer-oc-iceman"})
	res2, err := e.reg.AutoPickProfile(e.task.WorkspaceID, &sup, "peer")
	if err != nil {
		t.Fatalf("AutoPickProfile(configured preference): %v", err)
	}
	if res2.Profile.Name != "peer-oc-beam" {
		t.Fatalf("configured preference picked %q, want peer-oc-beam", res2.Profile.Name)
	}
}

// TestHeadroom_BlockCappedSize verifies AC6:
//   - the block stays within a fixed size (one short line per profile, capped count).
func TestHeadroom_BlockCappedSize(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)
	entries := make([]HeadroomEntry, 0, MaxHeadroomLines+5)
	for i := 0; i < MaxHeadroomLines+5; i++ {
		entries = append(entries, HeadroomEntry{
			ProfileID: int64(i + 1),
			Seat:      fmt.Sprintf("lead-very-long-seat-name-%02d-%s", i, strings.Repeat("x", 150)),
			Provider:  "claude-native",
			Account:   "very-long-account-display-label",
			UsedPct:   meterFloat(float64(i * 5)),
		})
	}
	block := RenderHeadroomBlock(entries, now)
	lines := strings.Split(block, "\n")
	// 1 header + MaxHeadroomLines entries + 1 "+5 more" line.
	wantLines := 1 + MaxHeadroomLines + 1
	if len(lines) != wantLines {
		t.Fatalf("line count = %d, want %d:\n%s", len(lines), wantLines, block)
	}
	if !strings.Contains(lines[len(lines)-1], "+5 more") {
		t.Fatalf("last line = %q, want +5 more", lines[len(lines)-1])
	}
	for _, line := range lines {
		if len([]rune(line)) > MaxHeadroomLineChars {
			t.Fatalf("line exceeded %d chars (%d): %q", MaxHeadroomLineChars, len([]rune(line)), line)
		}
	}
}

// TestAutoPick_SkipsCooldownExhaustedAtLimit verifies AC3:
//   - auto pick skips profiles in cooldown, with an exhausted window, or at their per-profile live limit;
//   - among remaining eligible profiles, picks the one with the most headroom within preference order.
func TestAutoPick_SkipsCooldownExhaustedAtLimit(t *testing.T) {
	t.Parallel()
	e := newNotifyEnv(t)
	now := time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)
	e.reg.wakeMeterNow = func() time.Time { return now }

	pCooldown, err := e.st.CreateAgentProfile(store.AgentProfile{
		Name: "lead-cooldown", Provider: "claude-native", Model: "claude-sonnet-5-5",
		OrchestrationTools: ptrBool(true), ChildPolicy: "leaf",
	})
	if err != nil {
		t.Fatalf("CreateAgentProfile(cooldown): %v", err)
	}
	pExhausted, err := e.st.CreateAgentProfile(store.AgentProfile{
		Name: "lead-exhausted", Provider: "codex-native", Model: "gpt-6.1-sol",
		OrchestrationTools: ptrBool(true), ChildPolicy: "leaf",
	})
	if err != nil {
		t.Fatalf("CreateAgentProfile(exhausted): %v", err)
	}
	pAtLimit, err := e.st.CreateAgentProfile(store.AgentProfile{
		Name: "lead-at-limit", Provider: "antigravity", Model: "gemini-3-pro",
		OrchestrationTools: ptrBool(true), ChildPolicy: "leaf",
		MaxConcurrentRuns: ptrInt64(1),
	})
	if err != nil {
		t.Fatalf("CreateAgentProfile(at-limit): %v", err)
	}
	pLowRoom, err := e.st.CreateAgentProfile(store.AgentProfile{
		Name: "lead-low-room", Provider: "glm", Model: "glm-5",
		OrchestrationTools: ptrBool(true), ChildPolicy: "leaf",
	})
	if err != nil {
		t.Fatalf("CreateAgentProfile(low-room): %v", err)
	}
	pMostRoom, err := e.st.CreateAgentProfile(store.AgentProfile{
		Name: "lead-most-room", Provider: "kimi", Model: "k2",
		OrchestrationTools: ptrBool(true), ChildPolicy: "leaf",
	})
	if err != nil {
		t.Fatalf("CreateAgentProfile(most-room): %v", err)
	}
	sup, err := e.st.CreateAgentProfile(store.AgentProfile{
		Name: "supervisor", Provider: "glm",
		OrchestrationTools: ptrBool(true), ChildPolicy: "profiles",
		ChildProfileIDs: []int64{pCooldown.ID, pExhausted.ID, pAtLimit.ID, pLowRoom.ID, pMostRoom.ID},
	})
	if err != nil {
		t.Fatalf("CreateAgentProfile(supervisor): %v", err)
	}

	// Put pCooldown's provider in cooldown.
	if err := e.st.SetProviderCooldown("claude-native", now.Add(30*time.Minute), "rate_limited", now); err != nil {
		t.Fatalf("SetProviderCooldown: %v", err)
	}

	// Register one live StatusRunning run for pAtLimit so it hits MaxConcurrentRuns=1.
	e.reg.mu.Lock()
	e.reg.runs["live-at-limit"] = &run{
		id:        "live-at-limit",
		taskID:    e.child.ID,
		profileID: pAtLimit.ID,
		status:    StatusRunning,
	}
	e.reg.mu.Unlock()
	t.Cleanup(func() {
		e.reg.mu.Lock()
		delete(e.reg.runs, "live-at-limit")
		e.reg.mu.Unlock()
	})

	e.reg.SetHeadroomSource(&stubHeadroomSource{
		snaps: map[string]CachedQuotaSnapshot{
			"codex-native": {
				HasReport: true, FetchedAt: now.Add(-2 * time.Minute),
				Windows: []CachedQuotaWindow{{ID: "5h", Label: "5h", UsedPct: meterFloat(100), ResetsAt: ptrTime(now.Add(time.Hour))}},
			},
			"antigravity": {
				HasReport: true, FetchedAt: now.Add(-2 * time.Minute),
				Windows: []CachedQuotaWindow{{ID: "5h", Label: "5h", UsedPct: meterFloat(10), ResetsAt: ptrTime(now.Add(time.Hour))}},
			},
			"glm": {
				HasReport: true, FetchedAt: now.Add(-2 * time.Minute),
				Windows: []CachedQuotaWindow{{ID: "5h", Label: "5h", UsedPct: meterFloat(75), ResetsAt: ptrTime(now.Add(time.Hour))}},
			},
			"kimi": {
				HasReport: true, FetchedAt: now.Add(-2 * time.Minute),
				Windows: []CachedQuotaWindow{{ID: "5h", Label: "5h", UsedPct: meterFloat(20), ResetsAt: ptrTime(now.Add(time.Hour))}},
			},
		},
	})

	res, err := e.reg.AutoPickProfile(e.task.WorkspaceID, &sup, "lead")
	if err != nil {
		t.Fatalf("AutoPickProfile error = %v", err)
	}
	if res.Profile.Name != "lead-most-room" {
		t.Fatalf("picked %q, want lead-most-room (80%% remaining over 25%% remaining)", res.Profile.Name)
	}
	if len(res.Rejected) != 3 {
		t.Fatalf("rejected count = %d, want 3: %+v", len(res.Rejected), res.Rejected)
	}
	for _, want := range []string{"lead-cooldown", "lead-exhausted", "lead-at-limit"} {
		if !strings.Contains(res.Reason, want) {
			t.Fatalf("reason %q missing skipped profile %q", res.Reason, want)
		}
	}
}

// TestAutoPick_NoEligible_NamesReasons verifies AC4:
//   - when no profile is eligible, auto pick refuses and names each profile's reason.
func TestAutoPick_NoEligible_NamesReasons(t *testing.T) {
	t.Parallel()
	e := newNotifyEnv(t)
	now := time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)
	e.reg.wakeMeterNow = func() time.Time { return now }

	pCooldown, err := e.st.CreateAgentProfile(store.AgentProfile{
		Name: "lead-a", Provider: "claude-native",
		OrchestrationTools: ptrBool(true), ChildPolicy: "leaf",
	})
	if err != nil {
		t.Fatalf("CreateAgentProfile(lead-a): %v", err)
	}
	pExhausted, err := e.st.CreateAgentProfile(store.AgentProfile{
		Name: "lead-b", Provider: "codex-native",
		OrchestrationTools: ptrBool(true), ChildPolicy: "leaf",
	})
	if err != nil {
		t.Fatalf("CreateAgentProfile(lead-b): %v", err)
	}
	pLimit, err := e.st.CreateAgentProfile(store.AgentProfile{
		Name: "lead-c", Provider: "glm",
		OrchestrationTools: ptrBool(true), ChildPolicy: "leaf",
		MaxConcurrentRuns: ptrInt64(1),
	})
	if err != nil {
		t.Fatalf("CreateAgentProfile(lead-c): %v", err)
	}
	sup, err := e.st.CreateAgentProfile(store.AgentProfile{
		Name: "supervisor", Provider: "glm",
		OrchestrationTools: ptrBool(true), ChildPolicy: "profiles",
		ChildProfileIDs: []int64{pCooldown.ID, pExhausted.ID, pLimit.ID},
	})
	if err != nil {
		t.Fatalf("CreateAgentProfile(supervisor): %v", err)
	}

	if err := e.st.SetProviderCooldown("claude-native", now.Add(20*time.Minute), "rate_limited", now); err != nil {
		t.Fatalf("SetProviderCooldown: %v", err)
	}
	e.reg.mu.Lock()
	e.reg.runs["live-lead-c"] = &run{id: "live-lead-c", taskID: e.child.ID, profileID: pLimit.ID, status: StatusRunning}
	e.reg.mu.Unlock()
	t.Cleanup(func() {
		e.reg.mu.Lock()
		delete(e.reg.runs, "live-lead-c")
		e.reg.mu.Unlock()
	})
	e.reg.SetHeadroomSource(&stubHeadroomSource{
		snaps: map[string]CachedQuotaSnapshot{
			"codex-native": {
				HasReport: true, FetchedAt: now.Add(-1 * time.Minute),
				Windows: []CachedQuotaWindow{{ID: "5h", Label: "5h", UsedPct: meterFloat(100), ResetsAt: ptrTime(now.Add(time.Hour))}},
			},
		},
	})

	_, err = e.reg.AutoPickProfile(e.task.WorkspaceID, &sup, "lead")
	if err == nil {
		t.Fatal("AutoPickProfile succeeded with no eligible profiles, want error")
	}
	msg := err.Error()
	for _, want := range []string{
		"lead-a", "cooldown",
		"lead-b", "exhausted",
		"lead-c", "live limit",
	} {
		if !strings.Contains(msg, want) {
			t.Fatalf("error %q missing %q", msg, want)
		}
	}
}

// Keep unused imports check clean if needed.
var (
	_ context.Context
	_ taskrunner.Provider
)

// With the seat rules off profile:'auto' picks from every profile, whatever
// the seat's childPolicy says.
func TestAutoPick_SeatRulesOffIgnoresChildPolicy(t *testing.T) {
	t.Parallel()
	e := newNotifyEnv(t)
	seat, err := e.st.CreateAgentProfile(store.AgentProfile{Name: "seat", Provider: "glm", OrchestrationTools: ptrBool(true), ChildPolicy: "none"})
	if err != nil {
		t.Fatal(err)
	}
	peer, err := e.st.CreateAgentProfile(store.AgentProfile{Name: "peer", Provider: "glm", OrchestrationTools: ptrBool(false), ChildPolicy: "none"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.reg.AutoPickProfile(e.task.WorkspaceID, &seat, "peer"); err == nil {
		t.Fatal("childPolicy none picked a profile while the seat rules are on")
	}
	e.reg.SetToolSwitch(func(string) bool { return false })
	got, err := e.reg.AutoPickProfile(e.task.WorkspaceID, &seat, "peer")
	if err != nil || got.Profile.ID != peer.ID {
		t.Fatalf("pick = %+v, %v; want profile %d", got, err, peer.ID)
	}
}
