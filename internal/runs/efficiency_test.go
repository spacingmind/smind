package runs

import (
	"encoding/json"
	"math"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/taskrunner"
)

func makeRawEvent(t *testing.T, seq int64, at time.Time, ev taskrunner.Event) store.RunEvent {
	t.Helper()
	data, err := encodeEvent(ev)
	if err != nil {
		t.Fatalf("encodeEvent: %v", err)
	}
	return store.RunEvent{
		ID:        seq,
		RunID:     "run-1",
		Seq:       seq,
		EventData: data,
		CreatedAt: at,
	}
}

func TestEfficiency_TurnAndToolCounts(t *testing.T) {
	t0 := time.Date(2026, 12, 10, 10, 0, 0, 0, time.UTC)
	finished := t0.Add(25 * time.Second)
	run := store.Run{
		ID:         "run-1",
		TaskID:     7,
		ChatID:     11,
		Provider:   "claude-native",
		Model:      "claude-sonnet-4-5",
		ProfileID:  3,
		Status:     string(StatusDone),
		StartedAt:  t0,
		FinishedAt: &finished,
	}

	readContent := strings.Repeat("a", 1200)
	grepContent := "match1\nmatch2\n"
	events := []store.RunEvent{
		// Turn 1: TTFT = 500ms, calls Read + Bash (rg)
		makeRawEvent(t, 1, t0.Add(500*time.Millisecond), taskrunner.Event{
			Type: taskrunner.EventTypeText, Text: "Let me check the code.",
		}),
		makeRawEvent(t, 2, t0.Add(600*time.Millisecond), taskrunner.Event{
			Type:       taskrunner.EventTypeToolCall,
			ToolCallID: "tc-read-1",
			ToolName:   "Read",
			ToolStatus: taskrunner.ToolStatusRunning,
			ToolInput:  json.RawMessage(`{"file_path":"internal/app.go"}`),
		}),
		makeRawEvent(t, 3, t0.Add(700*time.Millisecond), taskrunner.Event{
			Type:       taskrunner.EventTypeToolCall,
			ToolCallID: "tc-rg-1",
			ToolName:   "Bash",
			ToolStatus: taskrunner.ToolStatusRunning,
			ToolInput:  json.RawMessage(`{"command":"rg -n Foo internal/"}`),
		}),
		makeRawEvent(t, 4, t0.Add(1500*time.Millisecond), taskrunner.Event{
			Type:       taskrunner.EventTypeToolCall,
			ToolCallID: "tc-read-1",
			ToolStatus: taskrunner.ToolStatusSuccess,
			ToolResult: json.RawMessage(`"` + readContent + `"`),
		}),
		makeRawEvent(t, 5, t0.Add(2000*time.Millisecond), taskrunner.Event{
			Type:       taskrunner.EventTypeToolCall,
			ToolCallID: "tc-rg-1",
			ToolStatus: taskrunner.ToolStatusSuccess,
			ToolResult: json.RawMessage(`"match1\nmatch2\n"`),
		}),

		// Turn 2: TTFT = 1200ms after tc-rg-1 result; edits internal/app.go and runs go test (not read-only search)
		makeRawEvent(t, 6, t0.Add(3200*time.Millisecond), taskrunner.Event{
			Type:       taskrunner.EventTypeToolCall,
			ToolCallID: "tc-edit-1",
			ToolName:   "Edit",
			ToolStatus: taskrunner.ToolStatusRunning,
			ToolInput:  json.RawMessage(`{"file_path":"internal/app.go"}`),
		}),
		makeRawEvent(t, 7, t0.Add(3400*time.Millisecond), taskrunner.Event{
			Type:       taskrunner.EventTypeToolCall,
			ToolCallID: "tc-edit-1",
			ToolStatus: taskrunner.ToolStatusSuccess,
			ToolResult: json.RawMessage(`"ok"`),
		}),

		// Turn 3: TTFT = 800ms; edits internal/app.go AGAIN (same-file edit split!) and runs git diff (read-only shell)
		makeRawEvent(t, 8, t0.Add(4200*time.Millisecond), taskrunner.Event{
			Type:       taskrunner.EventTypeToolCall,
			ToolCallID: "tc-edit-2",
			ToolName:   "Edit",
			ToolStatus: taskrunner.ToolStatusRunning,
			ToolInput:  json.RawMessage(`{"file_path":"./internal/app.go"}`),
		}),
		makeRawEvent(t, 9, t0.Add(4300*time.Millisecond), taskrunner.Event{
			Type:       taskrunner.EventTypeToolCall,
			ToolCallID: "tc-diff-1",
			ToolName:   "Bash",
			ToolStatus: taskrunner.ToolStatusRunning,
			ToolInput:  json.RawMessage(`{"command":"git diff --stat"}`),
		}),
		makeRawEvent(t, 10, t0.Add(4400*time.Millisecond), taskrunner.Event{
			Type:       taskrunner.EventTypeToolCall,
			ToolCallID: "tc-edit-2",
			ToolStatus: taskrunner.ToolStatusSuccess,
			ToolResult: json.RawMessage(`"ok"`),
		}),
		makeRawEvent(t, 11, t0.Add(4600*time.Millisecond), taskrunner.Event{
			Type:       taskrunner.EventTypeToolCall,
			ToolCallID: "tc-diff-1",
			ToolStatus: taskrunner.ToolStatusSuccess,
			ToolResult: json.RawMessage(`"1 file changed"`),
		}),

		// Turn 4: TTFT = 400ms; runs go test (NOT read-only search) + final answer
		makeRawEvent(t, 12, t0.Add(5000*time.Millisecond), taskrunner.Event{
			Type:       taskrunner.EventTypeToolCall,
			ToolCallID: "tc-test-1",
			ToolName:   "Bash",
			ToolStatus: taskrunner.ToolStatusRunning,
			ToolInput:  json.RawMessage(`{"command":"go test ./..."}`),
		}),
		makeRawEvent(t, 13, t0.Add(6000*time.Millisecond), taskrunner.Event{
			Type:       taskrunner.EventTypeToolCall,
			ToolCallID: "tc-test-1",
			ToolStatus: taskrunner.ToolStatusSuccess,
			ToolResult: json.RawMessage(`"PASS"`),
		}),
		makeRawEvent(t, 14, t0.Add(6500*time.Millisecond), taskrunner.Event{
			Type: taskrunner.EventTypeText, Text: "All done.",
		}),
		makeRawEvent(t, 15, t0.Add(6600*time.Millisecond), taskrunner.Event{
			Type: taskrunner.EventTypeDone, StopReason: "end_turn",
		}),
	}

	inTok, cachedTok, cacheWriteTok, outTok := int64(2000), int64(8000), int64(0), int64(500)
	usage := &store.RunUsage{
		RunID:             run.ID,
		Provider:          run.Provider,
		InputTokens:       &inTok,
		CachedInputTokens: &cachedTok,
		CacheWriteTokens:  &cacheWriteTok,
		OutputTokens:      &outTok,
		Source:            string(taskrunner.UsageSourceClaudeResult),
	}

	eff := ComputeRunEfficiency(run, events, usage, nil)

	if eff.Turns == nil || *eff.Turns != 5 {
		t.Fatalf("turns = %v, want 5", eff.Turns)
	}
	if eff.ToolCalls == nil || *eff.ToolCalls != 6 {
		t.Fatalf("toolCalls = %v, want 6", eff.ToolCalls)
	}
	if eff.ToolCallsPerTurn == nil || math.Abs(*eff.ToolCallsPerTurn-1.2) > 1e-6 {
		t.Fatalf("toolCallsPerTurn = %v, want 1.2", eff.ToolCallsPerTurn)
	}
	if eff.SameFileEditSplits == nil || *eff.SameFileEditSplits != 1 {
		t.Fatalf("sameFileEditSplits = %v, want 1", eff.SameFileEditSplits)
	}
	if eff.ReadOnlyShellSearches == nil || *eff.ReadOnlyShellSearches != 2 {
		t.Fatalf("readOnlyShellSearches = %v, want 2 (rg + git diff)", eff.ReadOnlyShellSearches)
	}
	wantReadBytes := int64(len(readContent) + len(grepContent) + len("1 file changed"))
	if eff.ReadBytes == nil || *eff.ReadBytes != wantReadBytes {
		t.Fatalf("readBytes = %v, want %d", eff.ReadBytes, wantReadBytes)
	}
	// TTFT samples: [500, 1200, 800, 400, 500] -> sorted [400, 500, 500, 800, 1200]
	// median = 500, p90 (ceil(4.5)-1 = 4) = 1200
	if !eff.TTFTEstimated {
		t.Fatalf("ttftEstimated = false, want true for event-derived TTFT")
	}
	if eff.TTFTMedianMs == nil || *eff.TTFTMedianMs != 500 {
		t.Fatalf("ttftMedianMs = %v, want 500", eff.TTFTMedianMs)
	}
	if eff.TTFTP90Ms == nil || *eff.TTFTP90Ms != 1200 {
		t.Fatalf("ttftP90Ms = %v, want 1200", eff.TTFTP90Ms)
	}
	if !eff.UsageReported {
		t.Fatalf("usageReported = false, want true")
	}
	if eff.CacheHitRatio == nil || math.Abs(*eff.CacheHitRatio-0.8) > 1e-6 {
		t.Fatalf("cacheHitRatio = %v, want 0.8", eff.CacheHitRatio)
	}
	if eff.LongGaps == nil || *eff.LongGaps != 0 {
		t.Fatalf("longGaps = %v, want 0", eff.LongGaps)
	}
	// Only run-level usage (no per-turn usage events) -> GapCacheMisses stays unknown (nil).
	if eff.GapCacheMisses != nil {
		t.Fatalf("gapCacheMisses = %v, want nil when per-turn usage is absent", *eff.GapCacheMisses)
	}
}

func TestEfficiency_CacheMissAfterGap(t *testing.T) {
	t0 := time.Date(2026, 12, 10, 11, 0, 0, 0, time.UTC)
	finished := t0.Add(120 * time.Second)
	run := store.Run{
		ID:         "run-gap",
		TaskID:     8,
		Provider:   "claude-native",
		Status:     string(StatusDone),
		StartedAt:  t0,
		FinishedAt: &finished,
	}

	in1, cached1, cw1 := int64(500), int64(9500), int64(0)    // 95% cache hit
	in2, cached2, cw2 := int64(1000), int64(200), int64(8800) // 2% cache hit after 90s gap -> miss!
	in3, cached3, cw3 := int64(200), int64(9800), int64(0)    // 98% cache hit after 5s gap -> hit!

	events := []store.RunEvent{
		// Turn 1
		makeRawEvent(t, 1, t0.Add(1*time.Second), taskrunner.Event{
			Type:       taskrunner.EventTypeToolCall,
			ToolCallID: "tc-1",
			ToolName:   "Bash",
			ToolStatus: taskrunner.ToolStatusRunning,
			ToolInput:  json.RawMessage(`{"command":"go test ./..."}`),
		}),
		makeRawEvent(t, 2, t0.Add(2*time.Second), taskrunner.Event{
			Type: taskrunner.EventTypeUsage,
			Usage: &taskrunner.Usage{
				Input: &in1, CachedInput: &cached1, CacheWrite: &cw1,
				Source: taskrunner.UsageSourceClaudeResult,
			},
		}),
		makeRawEvent(t, 3, t0.Add(3*time.Second), taskrunner.Event{
			Type: taskrunner.EventTypePermissionRequest, PermissionRequestID: "perm-1",
		}),
		// 90s gap waiting for human approval
		makeRawEvent(t, 4, t0.Add(93*time.Second), taskrunner.Event{
			Type: taskrunner.EventTypePermissionResolved, PermissionRequestID: "perm-1",
		}),
		makeRawEvent(t, 5, t0.Add(94*time.Second), taskrunner.Event{
			Type:       taskrunner.EventTypeToolCall,
			ToolCallID: "tc-1",
			ToolStatus: taskrunner.ToolStatusSuccess,
			ToolResult: json.RawMessage(`"ok"`),
		}),
		// Turn 2 after >60s gap -> cache miss
		makeRawEvent(t, 6, t0.Add(95*time.Second), taskrunner.Event{
			Type:       taskrunner.EventTypeToolCall,
			ToolCallID: "tc-2",
			ToolName:   "Read",
			ToolStatus: taskrunner.ToolStatusRunning,
			ToolInput:  json.RawMessage(`{"file_path":"a.go"}`),
		}),
		makeRawEvent(t, 7, t0.Add(96*time.Second), taskrunner.Event{
			Type: taskrunner.EventTypeUsage,
			Usage: &taskrunner.Usage{
				Input: &in2, CachedInput: &cached2, CacheWrite: &cw2,
				Source: taskrunner.UsageSourceClaudeResult,
			},
		}),
		makeRawEvent(t, 8, t0.Add(97*time.Second), taskrunner.Event{
			Type:       taskrunner.EventTypeToolCall,
			ToolCallID: "tc-2",
			ToolStatus: taskrunner.ToolStatusSuccess,
			ToolResult: json.RawMessage(`"package a"`),
		}),
		// Turn 3 after short 5s gap -> cache hit
		makeRawEvent(t, 9, t0.Add(100*time.Second), taskrunner.Event{
			Type: taskrunner.EventTypeText, Text: "Done.",
		}),
		makeRawEvent(t, 10, t0.Add(101*time.Second), taskrunner.Event{
			Type: taskrunner.EventTypeUsage,
			Usage: &taskrunner.Usage{
				Input: &in3, CachedInput: &cached3, CacheWrite: &cw3,
				Source: taskrunner.UsageSourceClaudeResult,
			},
		}),
		makeRawEvent(t, 11, t0.Add(102*time.Second), taskrunner.Event{
			Type: taskrunner.EventTypeDone, StopReason: "end_turn",
		}),
	}

	eff := ComputeRunEfficiency(run, events, nil, nil)
	if !eff.PerTurnUsageReported {
		t.Fatalf("perTurnUsageReported = false, want true")
	}
	if eff.LongGaps == nil || *eff.LongGaps != 1 {
		t.Fatalf("longGaps = %v, want 1", eff.LongGaps)
	}
	if eff.MaxGapMs == nil || *eff.MaxGapMs < 90_000 {
		t.Fatalf("maxGapMs = %v, want >= 90000", eff.MaxGapMs)
	}
	if eff.GapCacheMisses == nil || *eff.GapCacheMisses != 1 {
		t.Fatalf("gapCacheMisses = %v, want 1", eff.GapCacheMisses)
	}
	// Pooled cache hit ratio across all 3 turns: (9500+200+9800) / (30000) = 0.65
	if eff.CacheHitRatio == nil || math.Abs(*eff.CacheHitRatio-0.65) > 1e-6 {
		t.Fatalf("cacheHitRatio = %v, want 0.65", eff.CacheHitRatio)
	}
}

func TestEfficiency_UnknownWhenNoUsage(t *testing.T) {
	t0 := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	finished := t0.Add(10 * time.Second)
	run := store.Run{
		ID:         "run-no-usage",
		TaskID:     9,
		Provider:   "acp-custom",
		Status:     string(StatusDone),
		StartedAt:  t0,
		FinishedAt: &finished,
	}
	events := []store.RunEvent{
		makeRawEvent(t, 1, t0.Add(1*time.Second), taskrunner.Event{
			Type: taskrunner.EventTypeText, Text: "Hello",
		}),
		makeRawEvent(t, 2, t0.Add(2*time.Second), taskrunner.Event{
			Type:  taskrunner.EventTypeUsage,
			Usage: &taskrunner.Usage{Source: taskrunner.UsageSourceNotReported},
		}),
		makeRawEvent(t, 3, t0.Add(3*time.Second), taskrunner.Event{
			Type: taskrunner.EventTypeDone, StopReason: "end_turn",
		}),
	}
	notReported := &store.RunUsage{
		RunID:    run.ID,
		Provider: run.Provider,
		Source:   string(taskrunner.UsageSourceNotReported),
	}

	eff := ComputeRunEfficiency(run, events, notReported, nil)
	if eff.UsageReported {
		t.Fatalf("usageReported = true, want false")
	}
	if eff.CacheHitRatio != nil {
		t.Fatalf("cacheHitRatio = %v, want nil (unknown, never guessed)", *eff.CacheHitRatio)
	}
	if eff.GapCacheMisses != nil {
		t.Fatalf("gapCacheMisses = %v, want nil (unknown)", *eff.GapCacheMisses)
	}
	if eff.Turns == nil || *eff.Turns != 1 {
		t.Fatalf("turns = %v, want 1", eff.Turns)
	}
}

func TestEfficiency_SkeletonReadBytesAndRouterTTFB(t *testing.T) {
	t0 := time.Date(2026, 12, 10, 13, 0, 0, 0, time.UTC)
	run := store.Run{
		ID:        "run-skel",
		TaskID:    10,
		Provider:  "claude-native",
		Status:    string(StatusDone),
		StartedAt: t0,
	}
	// v2 skeleton row whose output payload was moved out, preserving skel.out.n = 65432.
	rawJSON := `{"type":6,"toolCallId":"tc-r","toolName":"Read","toolStatus":"success","v":2,"skel":{"out":{"n":65432,"ex":true}}}`
	events := []store.RunEvent{
		{ID: 1, RunID: run.ID, Seq: 1, EventData: rawJSON, CreatedAt: t0.Add(2 * time.Second)},
	}
	eff := ComputeRunEfficiency(run, events, nil, []int64{120, 240, 360})
	if eff.ReadBytes == nil || *eff.ReadBytes != 65432 {
		t.Fatalf("readBytes = %v, want 65432 from skel.out.n", eff.ReadBytes)
	}
	if eff.TTFTEstimated {
		t.Fatalf("ttftEstimated = true, want false when router request_log samples exist")
	}
	if eff.TTFTMedianMs == nil || *eff.TTFTMedianMs != 240 {
		t.Fatalf("ttftMedianMs = %v, want 240", eff.TTFTMedianMs)
	}
	if eff.TTFTP90Ms == nil || *eff.TTFTP90Ms != 360 {
		t.Fatalf("ttftP90Ms = %v, want 360", eff.TTFTP90Ms)
	}
}

func TestEfficiency_PrunedHistoryAndAggregation(t *testing.T) {
	dir := t.TempDir()
	db, err := store.Open(filepath.Join(dir, "smind.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer db.Close()

	ws, err := db.CreateWorkspace(store.Workspace{Path: dir, Title: "ws"})
	if err != nil {
		t.Fatalf("CreateWorkspace: %v", err)
	}
	task, err := db.CreateTask(store.Task{WorkspaceID: ws.ID, Title: "t1", Status: "active"})
	if err != nil {
		t.Fatalf("CreateTask: %v", err)
	}
	prof, err := db.CreateAgentProfile(store.AgentProfile{
		Name:     "Fast Coder",
		Provider: "claude-native",
	})
	if err != nil {
		t.Fatalf("CreateAgentProfile: %v", err)
	}

	t0 := time.Date(2026, 12, 10, 14, 0, 0, 0, time.UTC)
	t1 := t0.Add(10 * time.Second)
	if _, err := db.CreateRun(store.Run{
		ID: "r-ok", TaskID: task.ID, Provider: "claude-native", Prompt: "hi",
		Status: string(StatusDone), StartedAt: t0, FinishedAt: &t1, ProfileID: prof.ID,
	}); err != nil {
		t.Fatalf("CreateRun: %v", err)
	}
	evData, _ := encodeEvent(taskrunner.Event{Type: taskrunner.EventTypeText, Text: "answer"})
	if _, err := db.AppendRunEvent("r-ok", 1, evData); err != nil {
		t.Fatalf("AppendRunEvent: %v", err)
	}
	inTok, cachedTok := int64(1000), int64(3000)
	if err := db.UpsertRunUsage(store.RunUsage{
		RunID: "r-ok", TaskID: task.ID, Provider: "claude-native",
		InputTokens: &inTok, CachedInputTokens: &cachedTok, Source: string(taskrunner.UsageSourceClaudeResult),
	}); err != nil {
		t.Fatalf("UpsertRunUsage: %v", err)
	}

	// Second run with no usage and no profile.
	if _, err := db.CreateRun(store.Run{
		ID: "r-none", TaskID: task.ID, Provider: "codex-native", Prompt: "hi",
		Status: string(StatusDone), StartedAt: t0.Add(time.Minute), FinishedAt: &t1,
	}); err != nil {
		t.Fatalf("CreateRun: %v", err)
	}

	rep, err := EfficiencySummary(db, store.CompletedRunsFilter{}, "profile")
	if err != nil {
		t.Fatalf("EfficiencySummary: %v", err)
	}
	if len(rep.Aggregates) != 2 {
		t.Fatalf("len(aggregates) = %d, want 2", len(rep.Aggregates))
	}
	byKey := map[string]EfficiencyAggregate{}
	for _, a := range rep.Aggregates {
		byKey[a.Key] = a
	}
	fast := byKey["1"]
	if fast.Label != "Fast Coder" || fast.Runs != 1 || fast.RunsWithUsage != 1 {
		t.Fatalf("fast aggregate = %+v", fast)
	}
	if fast.CacheHitRatio == nil || math.Abs(*fast.CacheHitRatio-0.75) > 1e-6 {
		t.Fatalf("fast cacheHitRatio = %v, want 0.75", fast.CacheHitRatio)
	}
	none := byKey["none"]
	if none.Label != "No profile" || none.Runs != 1 || none.RunsWithUsage != 0 || none.CacheHitRatio != nil {
		t.Fatalf("none aggregate = %+v", none)
	}

	// Pruned history run leaves event fields unknown while preserving run_usage.
	prunedAt := t1.Add(time.Hour)
	pruned := ComputeRunEfficiency(store.Run{
		ID: "r-pruned", Provider: "claude-native", Status: string(StatusDone),
		StartedAt: t0, FinishedAt: &t1, HistoryPrunedAt: &prunedAt,
	}, nil, &store.RunUsage{
		RunID: "r-pruned", Provider: "claude-native",
		InputTokens: &inTok, CachedInputTokens: &cachedTok, Source: string(taskrunner.UsageSourceClaudeResult),
	}, nil)
	if !pruned.HistoryPruned || pruned.Turns != nil || pruned.ToolCalls != nil || pruned.CacheHitRatio == nil {
		t.Fatalf("pruned run = %+v", pruned)
	}
}
