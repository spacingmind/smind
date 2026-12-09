package wsapi

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/spacingmind/smind/internal/push"
	"github.com/spacingmind/smind/internal/runs"
)

func TestLineStop_AgentPullsCannotRelease(t *testing.T) {
	t.Parallel()

	wm, db := newTestWorkspaceManager(t)
	reg, err := runs.New(db)
	if err != nil {
		t.Fatalf("runs.New: %v", err)
	}
	t.Cleanup(reg.CloseAll)
	bus := newEventBus()
	hs := lineStopHandlers(db, reg, bus)

	repo := newTestRepo(t)
	ws, err := wm.CreateWorkspace(repo, "ws", "manual", nil)
	if err != nil {
		t.Fatalf("CreateWorkspace: %v", err)
	}

	agent := &requestContext{runScoped: true, ident: runIdentity{taskID: 7, chatID: 1, runID: "r1"}}
	pull := hs["line.stop.pull"]
	res, err := pull(context.Background(), agent, json.RawMessage(fmt.Sprintf(`{"workspaceId":%d,"reason":"incident"}`, ws.ID)))
	if err != nil {
		t.Fatalf("agent pull: %v", err)
	}
	m := res.(map[string]any)
	ls := m["lineStop"].(LineStopResult)
	if !ls.Active || ls.PulledBy != "agent:task:7" || ls.Reason != "incident" {
		t.Fatalf("pull result=%+v", ls)
	}
	if created, _ := m["created"].(bool); !created {
		t.Fatalf("expected created=true")
	}

	// A second pull by the same agent within the window is rate-limited
	// (one pull per agent per hour).
	_, err = pull(context.Background(), agent, json.RawMessage(fmt.Sprintf(`{"workspaceId":%d,"reason":"again"}`, ws.ID)))
	if err == nil || !strings.Contains(err.Error(), "rate limited") {
		t.Fatalf("second agent pull err=%v want rate limited", err)
	}

	// Agent cannot release.
	release := hs["line.stop.release"]
	_, err = release(context.Background(), agent, json.RawMessage(fmt.Sprintf(`{"workspaceId":%d}`, ws.ID)))
	if err == nil {
		t.Fatalf("agent release should be refused")
	}

	// Human can release.
	human := &requestContext{local: true}
	rel, err := release(context.Background(), human, json.RawMessage(fmt.Sprintf(`{"workspaceId":%d}`, ws.ID)))
	if err != nil {
		t.Fatalf("human release: %v", err)
	}
	got := rel.(LineStopResult)
	if got.Active {
		t.Fatalf("expected released, got %+v", got)
	}
}

func TestLineStop_HaltRuns(t *testing.T) {
	t.Parallel()

	wm, db := newTestWorkspaceManager(t)
	reg, err := runs.New(db)
	if err != nil {
		t.Fatalf("runs.New: %v", err)
	}
	t.Cleanup(reg.CloseAll)
	bus := newEventBus()
	hs := lineStopHandlers(db, reg, bus)

	repo := newTestRepo(t)
	ws, err := wm.CreateWorkspace(repo, "ws", "manual", nil)
	if err != nil {
		t.Fatalf("CreateWorkspace: %v", err)
	}
	_, err = wm.CreateTask(ws.ID, nil, "t")
	if err != nil {
		t.Fatalf("CreateTask: %v", err)
	}

	human := &requestContext{local: true}
	pull := hs["line.stop.pull"]
	res, err := pull(context.Background(), human, json.RawMessage(fmt.Sprintf(`{"workspaceId":%d,"reason":"halt","haltRuns":true}`, ws.ID)))
	if err != nil {
		t.Fatalf("pull with haltRuns: %v", err)
	}
	m := res.(map[string]any)
	ls := m["lineStop"].(LineStopResult)
	if !ls.Active {
		t.Fatalf("expected active stop")
	}
}

func TestLineStop_SingleInboxAndPush(t *testing.T) {
	t.Parallel()

	wm, db := newTestWorkspaceManager(t)
	reg, err := runs.New(db)
	if err != nil {
		t.Fatalf("runs.New: %v", err)
	}
	t.Cleanup(reg.CloseAll)
	bus := newEventBus()
	hs := lineStopHandlers(db, reg, bus)
	repo := newTestRepo(t)
	ws, err := wm.CreateWorkspace(repo, "ws", "manual", nil)
	if err != nil {
		t.Fatalf("CreateWorkspace: %v", err)
	}
	human := &requestContext{local: true}
	pull := hs["line.stop.pull"]
	res, err := pull(context.Background(), human, json.RawMessage(fmt.Sprintf(`{"workspaceId":%d,"reason":"oops"}`, ws.ID)))
	if err != nil {
		t.Fatalf("pull: %v", err)
	}
	m := res.(map[string]any)
	if created, _ := m["created"].(bool); !created {
		t.Fatalf("expected created")
	}
	// Second pull by same actor within the hour is rate-limited (and would not
	// create a new stop/notification). The active stop remains the single one.
	_, err = pull(context.Background(), human, json.RawMessage(fmt.Sprintf(`{"workspaceId":%d,"reason":"again"}`, ws.ID)))
	if err == nil {
		t.Fatalf("expected rate limit on second pull")
	}

	// The mapping produces exactly one push input for the single pull event.
	in, ok := pushInput(Event{Topic: TopicLineStopPulled, Payload: lineStopPulledPayload{WorkspaceID: ws.ID, PulledBy: "human", Reason: "oops", PulledAt: "2026-12-09T00:00:00Z"}})
	if !ok {
		t.Fatalf("pushInput did not map line stop")
	}
	if in.Key == "" || in.Title == "" || in.Kind != push.KindError {
		t.Fatalf("pushInput=%+v", in)
	}

	// Inbox derives exactly one line_stop item for the active stop.
	stops, err := db.ListLineStops()
	if err != nil {
		t.Fatalf("ListLineStops: %v", err)
	}
	if len(stops) != 1 {
		t.Fatalf("stops=%d want 1", len(stops))
	}
}
