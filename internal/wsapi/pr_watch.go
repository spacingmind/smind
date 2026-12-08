package wsapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/spacingmind/smind/internal/automation"
	"github.com/spacingmind/smind/internal/prwatch"
	"github.com/spacingmind/smind/internal/store"
)

// pr.watch, pr.unwatch and pr.watches (#1385). Authority, as decided there:
//
//   - a human on a direct connection and a relay session (a paired device) may
//     watch and unwatch, bounded by the 20-active-watch cap;
//   - a run-scoped agent may watch ITS OWN task's PR only (pr.watch is the
//     single watch method on RunScopedMethods): notification-only, and it ends
//     with the task. pr.unwatch and pr.watches are not agent methods;
//   - a run an automation started may not watch at all;
//   - enabling the follow-up is an automation.* call: human + local only, so
//     neither an agent nor a relay session can arm a run.

// prWatchMethods are the watch RPCs; a test walks them.
var prWatchMethods = []string{"pr.watch", "pr.unwatch", "pr.watches"}

// prWatchRunScoped is the only watch method an agent may call.
const prWatchRunScoped = "pr.watch"

type prWatchHost struct {
	db  *store.Store
	now func() time.Time
}

type prWatchView struct {
	ID            int64   `json:"id"`
	TaskID        int64   `json:"taskId"`
	Repo          string  `json:"repo"`
	PRNumber      int     `json:"prNumber"`
	Status        string  `json:"status"`
	CreatedBy     string  `json:"createdBy"`
	PollMinutes   int     `json:"pollMinutes"`
	LastPolledAt  *string `json:"lastPolledAt,omitempty"`
	NextPollAt    *string `json:"nextPollAt,omitempty"`
	LastErrorCode string  `json:"lastErrorCode,omitempty"`
	Failures      int     `json:"failures,omitempty"`
}

func viewPRWatch(w store.PRWatch) prWatchView {
	v := prWatchView{ID: w.ID, TaskID: w.TaskID, Repo: w.Repo, PRNumber: w.PRNumber, Status: w.Status, CreatedBy: w.CreatedBy,
		PollMinutes: w.PollMinutes, LastErrorCode: w.LastErrorCode, Failures: w.ConsecutiveFailures}
	if w.LastPolledAt != nil {
		s := w.LastPolledAt.UTC().Format(time.RFC3339)
		v.LastPolledAt = &s
	}
	if w.NextAllowedAt != nil {
		s := w.NextAllowedAt.UTC().Format(time.RFC3339)
		v.NextPollAt = &s
	}
	return v
}

func prWatchHandlers(h *prWatchHost) map[string]handlerFunc {
	return map[string]handlerFunc{
		"pr.watch":   h.watch,
		"pr.unwatch": h.unwatch,
		"pr.watches": h.list,
	}
}

func (h *prWatchHost) clock() time.Time {
	if h.now != nil {
		return h.now()
	}
	return time.Now()
}

func (h *prWatchHost) watch(_ context.Context, rc *requestContext, raw json.RawMessage) (any, error) {
	var p struct {
		TaskID int64 `json:"taskId"`
	}
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, &rpcCodeError{code: codeInvalid, msg: "pr.watch: invalid params: " + err.Error()}
	}
	createdBy := "human"
	switch {
	case rc != nil && rc.runScoped:
		id := rc.ident
		if id.taskID == 0 {
			return nil, forbidden("pr.watch: no task identity")
		}
		if p.TaskID == 0 {
			p.TaskID = id.taskID
		}
		if id.taskID != p.TaskID {
			return nil, forbidden("pr.watch: an agent may watch only its own task's PR")
		}
		if run, err := h.db.GetRun(id.runID); err == nil && run.Origin == automation.OriginAutomation {
			return nil, forbidden("pr.watch: a task an automation started may not watch")
		}
		if _, ok, _ := h.db.AutomationAuditForTask(id.taskID); ok {
			return nil, forbidden("pr.watch: a task an automation started may not watch")
		}
		createdBy = "run:" + id.runID
	case rc != nil && !rc.local:
		createdBy = "relay"
		if rc.deviceID != "" {
			createdBy = "relay:" + rc.deviceID
		}
	}
	if p.TaskID <= 0 {
		return nil, &rpcCodeError{code: codeInvalid, msg: "pr.watch: taskId is required"}
	}
	w, created, err := prwatch.Ensure(h.db, p.TaskID, createdBy, h.clock())
	switch {
	case errors.Is(err, prwatch.ErrNoPR), errors.Is(err, prwatch.ErrTaskArchived):
		return nil, &rpcCodeError{code: codeInvalid, msg: "pr.watch: " + err.Error()}
	case errors.Is(err, store.ErrPRWatchCap):
		return nil, &rpcCodeError{code: codeConflict, msg: fmt.Sprintf("pr.watch: %d PR watches are already active; unwatch one first", store.MaxActivePRWatches)}
	case err != nil:
		return nil, fmt.Errorf("pr.watch: %w", err)
	}
	return map[string]any{"watch": viewPRWatch(w), "created": created}, nil
}

func (h *prWatchHost) unwatch(_ context.Context, rc *requestContext, raw json.RawMessage) (any, error) {
	if rc != nil && rc.runScoped {
		return nil, forbidden("pr.unwatch is not available to agents")
	}
	var p struct {
		TaskID int64 `json:"taskId"`
	}
	if err := json.Unmarshal(raw, &p); err != nil || p.TaskID <= 0 {
		return nil, &rpcCodeError{code: codeInvalid, msg: "pr.unwatch: taskId is required"}
	}
	ok, err := h.db.EndPRWatch(p.TaskID, store.PRWatchEnded, h.clock())
	if err != nil {
		return nil, fmt.Errorf("pr.unwatch: %w", err)
	}
	return map[string]any{"ended": ok}, nil
}

func (h *prWatchHost) list(_ context.Context, rc *requestContext, raw json.RawMessage) (any, error) {
	if rc != nil && rc.runScoped {
		return nil, forbidden("pr.watches is not available to agents")
	}
	var p struct {
		TaskID int64 `json:"taskId"`
	}
	_ = json.Unmarshal(raw, &p)
	watches, err := h.db.ListPRWatches(true)
	if err != nil {
		return nil, fmt.Errorf("pr.watches: %w", err)
	}
	out := []prWatchView{}
	for _, w := range watches {
		if p.TaskID != 0 && w.TaskID != p.TaskID {
			continue
		}
		out = append(out, viewPRWatch(w))
	}
	if p.TaskID != 0 && len(out) == 0 {
		// A finished watch still tells the panel how it ended.
		if w, err := h.db.LatestPRWatchForTask(p.TaskID); err == nil {
			out = append(out, viewPRWatch(w))
		}
	}
	return map[string]any{"watches": out, "max": store.MaxActivePRWatches}, nil
}

// autoWatch is the createPr hook (#1385): the task that opened a PR watches
// it, in the notification lane, so its followers hear about CI, reviews and
// the merge. A refusal (the cap) is not an error of the PR it follows.
func autoWatch(db *store.Store, taskID int64) {
	if db == nil {
		return
	}
	_, _, _ = prwatch.Ensure(db, taskID, "auto", time.Now())
}
