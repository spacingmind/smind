package wsapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"time"

	"github.com/spacingmind/smind/internal/runs"
	"github.com/spacingmind/smind/internal/store"
)

// TopicLineStopPulled carries one workspace line stop pull (#1432).
const TopicLineStopPulled = "line.stop.pulled"

// lineStopPulledPayload is the payload of TopicLineStopPulled.
type lineStopPulledPayload struct {
	WorkspaceID int64  `json:"workspaceId"`
	PulledBy    string `json:"pulledBy"`
	Reason      string `json:"reason"`
	PulledAt    string `json:"pulledAt"`
}

type LineStopResult struct {
	Active      bool   `json:"active"`
	WorkspaceID int64  `json:"workspaceId"`
	PulledBy    string `json:"pulledBy,omitempty"`
	Reason      string `json:"reason,omitempty"`
	PulledAt    string `json:"pulledAt,omitempty"`
}

func lineStopResult(wsID int64, ls store.LineStop, ok bool) LineStopResult {
	if !ok {
		return LineStopResult{Active: false, WorkspaceID: wsID}
	}
	return LineStopResult{Active: true, WorkspaceID: ls.WorkspaceID, PulledBy: ls.PulledBy, Reason: ls.Reason, PulledAt: ls.PulledAt.UTC().Format(time.RFC3339)}
}

func lineStopHandlers(db *store.Store, reg *runs.Registry, bus *eventBus) map[string]handlerFunc {
	return map[string]handlerFunc{
		"line.report": handleLineReport(db),
		"line.stop.status": func(_ context.Context, _ *requestContext, raw json.RawMessage) (any, error) {
			var p struct {
				WorkspaceID int64 `json:"workspaceId"`
			}
			if err := json.Unmarshal(raw, &p); err != nil {
				return nil, fmt.Errorf("line.stop.status: invalid params: %w", err)
			}
			if p.WorkspaceID <= 0 {
				return nil, &rpcCodeError{code: codeInvalid, msg: "line.stop.status: workspaceId is required"}
			}
			ls, ok, err := db.GetLineStop(p.WorkspaceID)
			if err != nil {
				return nil, err
			}
			return lineStopResult(p.WorkspaceID, ls, ok), nil
		},
		"line.stop.pull": func(ctx context.Context, rc *requestContext, raw json.RawMessage) (any, error) {
			return lineStopPull(ctx, db, reg, bus, rc, raw)
		},
		"line.stop.release": func(_ context.Context, rc *requestContext, raw json.RawMessage) (any, error) {
			return lineStopRelease(db, reg, bus, rc, raw)
		},
	}
}

func lineStopActor(rc *requestContext) string {
	if rc != nil && rc.runScoped && rc.ident.taskID > 0 {
		return fmt.Sprintf("agent:task:%d", rc.ident.taskID)
	}
	if rc != nil && rc.deviceID != "" {
		return "human:" + rc.deviceID
	}
	return "human"
}

func lineStopPull(_ context.Context, db *store.Store, reg *runs.Registry, bus *eventBus, rc *requestContext, raw json.RawMessage) (any, error) {
	const m = "line.stop.pull"
	var p struct {
		WorkspaceID int64  `json:"workspaceId"`
		Reason      string `json:"reason"`
		HaltRuns    bool   `json:"haltRuns"`
	}
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, fmt.Errorf("%s: invalid params: %w", m, err)
	}
	if p.WorkspaceID <= 0 {
		return nil, &rpcCodeError{code: codeInvalid, msg: m + ": workspaceId is required"}
	}
	reason := p.Reason
	if reason == "" {
		return nil, &rpcCodeError{code: codeInvalid, msg: m + ": reason is required"}
	}
	actor := lineStopActor(rc)
	ls, created, err := db.PullLineStop(p.WorkspaceID, actor, reason, time.Now())
	if err != nil {
		if errors.Is(err, store.ErrLineStopRateLimited) {
			return nil, &rpcCodeError{code: codeInvalid, msg: m + ": " + err.Error()}
		}
		return nil, err
	}
	if created {
		if bus != nil {
			// One push notification per pull (mapped in pushInput) and one inbox refresh.
			bus.Publish(Event{Topic: TopicLineStopPulled, Payload: lineStopPulledPayload{WorkspaceID: ls.WorkspaceID, PulledBy: ls.PulledBy, Reason: ls.Reason, PulledAt: ls.PulledAt.UTC().Format(time.RFC3339)}})
			bus.Publish(Event{Topic: TopicInboxChanged})
		}
	}
	if p.HaltRuns && reg != nil {
		haltWorkspaceRuns(reg, db, p.WorkspaceID)
	}
	res := lineStopResult(p.WorkspaceID, ls, true)
	return map[string]any{"lineStop": res, "created": created}, nil
}

func lineStopRelease(db *store.Store, reg *runs.Registry, bus *eventBus, rc *requestContext, raw json.RawMessage) (any, error) {
	const m = "line.stop.release"
	if err := refuseAgent(m, rc); err != nil {
		return nil, err
	}
	var p struct {
		WorkspaceID int64 `json:"workspaceId"`
	}
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, fmt.Errorf("%s: invalid params: %w", m, err)
	}
	if p.WorkspaceID <= 0 {
		return nil, &rpcCodeError{code: codeInvalid, msg: m + ": workspaceId is required"}
	}
	if err := db.ReleaseLineStop(p.WorkspaceID); err != nil {
		return nil, err
	}
	if bus != nil {
		bus.Publish(Event{Topic: TopicInboxChanged})
	}
	// Releasing the stop lets queued work start again in its original order.
	if reg != nil {
		reg.DeliverQueued()
	}
	return lineStopResult(p.WorkspaceID, store.LineStop{}, false), nil
}

func haltWorkspaceRuns(reg *runs.Registry, db *store.Store, workspaceID int64) {
	// Stop running runs in this workspace through the existing stop path.
	tasks, err := db.ListTasksByWorkspace(workspaceID)
	if err != nil {
		log.Printf("line.stop: halt runs: list tasks: %v", err)
		return
	}
	for _, t := range tasks {
		if t.ArchivedAt != nil {
			continue
		}
		rows, err := db.ListRunsByTask(t.ID, 20)
		if err != nil {
			continue
		}
		for _, r := range rows {
			if r.Status == string(runs.StatusRunning) {
				_ = reg.Stop(r.ID)
			}
		}
	}
}
