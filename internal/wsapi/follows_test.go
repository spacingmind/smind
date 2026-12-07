package wsapi

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/store"
)

// TestTaskFollow_CreateAndCancel: task.follow creates an explicit standing
// follow and task.unfollow cancels it; the follower defaults to the caller's
// own task only for a run-scoped connection, so a local call names both.
func TestTaskFollow_CreateAndCancel(t *testing.T) {
	t.Parallel()
	wm, db := newTestWorkspaceManager(t)
	follower := newTestTask(t, wm, "")
	target := newTestTask(t, wm, "")
	srv := newTestWSServer(t, wm, newTestRunner(wm), db, "tok")
	ws := dialWS(t, srv, "tok")

	sendRequest(t, ws, "1", "task.follow", map[string]any{"followerTaskId": follower.ID, "targetTaskId": target.ID, "kinds": "failure,handoff"})
	resp := readEnvelopeFor(t, ws, "1", 5*time.Second)
	if resp.Error != nil {
		t.Fatalf("task.follow: %+v", resp.Error)
	}
	var out struct {
		Follow     followView `json:"follow"`
		Suppressed string     `json:"suppressed"`
	}
	if err := json.Unmarshal(resp.Result, &out); err != nil {
		t.Fatal(err)
	}
	if out.Suppressed != "" || out.Follow.ID == 0 || out.Follow.Origin != "explicit" || out.Follow.Kinds != "failure,handoff" || out.Follow.FollowerTaskID != follower.ID {
		t.Fatalf("task.follow = %+v", out)
	}

	sendRequest(t, ws, "2", "task.unfollow", map[string]any{"followId": out.Follow.ID})
	resp = readEnvelopeFor(t, ws, "2", 5*time.Second)
	if resp.Error != nil {
		t.Fatalf("task.unfollow: %+v", resp.Error)
	}
	var cancelled struct {
		Cancelled int64 `json:"cancelled"`
	}
	if err := json.Unmarshal(resp.Result, &cancelled); err != nil || cancelled.Cancelled != 1 {
		t.Fatalf("task.unfollow = %+v, %v, want 1 cancelled", cancelled, err)
	}

	// A run-scoped caller may follow only inside its own subtree: a notice
	// carries the target's final text.
	stranger := newTestTask(t, wm, "")
	h := handleTaskFollow(db)
	raw, _ := json.Marshal(map[string]any{"targetTaskId": stranger.ID})
	if _, err := h(context.Background(), &requestContext{runScoped: true, ident: runIdentity{taskID: follower.ID}}, raw); err == nil {
		t.Fatal("task.follow outside the caller's subtree: err = nil, want a refusal")
	}
	childRow, err := db.CreateTask(store.Task{WorkspaceID: follower.WorkspaceID, Title: "child", Status: "idle", ParentTaskID: &follower.ID})
	if err != nil {
		t.Fatal(err)
	}
	childID := childRow.ID
	raw, _ = json.Marshal(map[string]any{"targetTaskId": childID})
	if _, err := h(context.Background(), &requestContext{runScoped: true, ident: runIdentity{taskID: follower.ID}}, raw); err != nil {
		t.Fatalf("task.follow of an own-subtree task: %v", err)
	}
}
