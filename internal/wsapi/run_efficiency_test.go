package wsapi

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/runs"
	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/taskrunner"
)

func TestRunsEfficiencyRPC(t *testing.T) {
	t.Parallel()
	db, err := store.Open(filepath.Join(t.TempDir(), "smind.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	ws, err := db.CreateWorkspace(store.Workspace{Path: t.TempDir(), Title: "ws"})
	if err != nil {
		t.Fatalf("CreateWorkspace: %v", err)
	}
	task, err := db.CreateTask(store.Task{WorkspaceID: ws.ID, Title: "task", Status: "active"})
	if err != nil {
		t.Fatalf("CreateTask: %v", err)
	}
	prof, err := db.CreateAgentProfile(store.AgentProfile{Name: "Builder", Provider: "claude-native"})
	if err != nil {
		t.Fatalf("CreateAgentProfile: %v", err)
	}

	t0 := time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)
	t1 := t0.Add(5 * time.Second)
	if _, err := db.CreateRun(store.Run{
		ID: "run-eff-1", TaskID: task.ID, Provider: "claude-native", Prompt: "build",
		Status: string(runs.StatusDone), StartedAt: t0, FinishedAt: &t1, ProfileID: prof.ID,
	}); err != nil {
		t.Fatalf("CreateRun: %v", err)
	}
	ev, err := runs.EncodeStoredEvent(taskrunner.Event{Type: taskrunner.EventTypeText, Text: "done"})
	if err != nil {
		t.Fatalf("EncodeStoredEvent: %v", err)
	}
	if _, err := db.AppendRunEvent("run-eff-1", 1, ev); err != nil {
		t.Fatalf("AppendRunEvent: %v", err)
	}
	inTok, cachedTok := int64(500), int64(1500)
	if err := db.UpsertRunUsage(store.RunUsage{
		RunID: "run-eff-1", TaskID: task.ID, Provider: "claude-native",
		InputTokens: &inTok, CachedInputTokens: &cachedTok,
		Source: string(taskrunner.UsageSourceClaudeResult),
	}); err != nil {
		t.Fatalf("UpsertRunUsage: %v", err)
	}

	handler := handleRunsEfficiency(db)

	// 1. Single run lookup.
	res, err := handler(context.Background(), &requestContext{}, json.RawMessage(`{"runId":"run-eff-1"}`))
	if err != nil {
		t.Fatalf("single run error: %v", err)
	}
	single, ok := res.(singleRunEfficiencyResult)
	if !ok {
		t.Fatalf("unexpected type %T", res)
	}
	if single.Run.RunID != "run-eff-1" || single.Run.ProfileName != "Builder" {
		t.Fatalf("single.Run = %+v", single.Run)
	}
	if single.Run.CacheHitRatio == nil || *single.Run.CacheHitRatio != 0.75 {
		t.Fatalf("cacheHitRatio = %v, want 0.75", single.Run.CacheHitRatio)
	}

	// 2. Profile selector by name.
	res, err = handler(context.Background(), &requestContext{}, json.RawMessage(`{"profile":"builder"}`))
	if err != nil {
		t.Fatalf("profile query error: %v", err)
	}
	rep, ok := res.(runs.EfficiencyReport)
	if !ok {
		t.Fatalf("unexpected type %T", res)
	}
	if rep.GroupBy != "profile" || len(rep.Aggregates) != 1 || rep.Aggregates[0].Label != "Builder" {
		t.Fatalf("rep = %+v", rep)
	}

	// 3. Unknown profile returns error.
	if _, err := handler(context.Background(), &requestContext{}, json.RawMessage(`{"profile":"missing"}`)); err == nil {
		t.Fatalf("expected error for unknown profile")
	}

	// 4. Unknown run returns error.
	if _, err := handler(context.Background(), &requestContext{}, json.RawMessage(`{"runId":"no-such-run"}`)); err == nil {
		t.Fatalf("expected error for unknown run")
	}
}
