package wsapi

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/spacingmind/smind/internal/store"
)

// task.follow / task.unfollow (#1276, E7 of Discussion #1229): explicit follows.
// A follow says who hears about a target task's finished runs; these RPCs create
// one with origin=explicit (kinds and an optional until) and cancel it again.
// A run-scoped caller follows only as its own task: the daemon fills the
// follower from the run identity and refuses a different one.

// followView is the wire shape of one follows row.
type followView struct {
	ID             int64   `json:"id"`
	FollowerTaskID int64   `json:"followerTaskId"`
	FollowerChatID int64   `json:"followerChatId"`
	TargetTaskID   int64   `json:"targetTaskId"`
	Origin         string  `json:"origin"`
	Kinds          string  `json:"kinds"`
	State          string  `json:"state"`
	FollowUntil    *string `json:"followUntil"`
	Since          string  `json:"since"`
}

func viewFollow(f store.Follow) followView {
	v := followView{ID: f.ID, FollowerTaskID: f.FollowerTaskID, FollowerChatID: f.FollowerChatID,
		TargetTaskID: f.TargetTaskID, Origin: f.Origin, Kinds: f.Kinds, State: f.State,
		Since: f.Since.UTC().Format(time.RFC3339)}
	if f.FollowUntil != nil {
		s := f.FollowUntil.UTC().Format(time.RFC3339)
		v.FollowUntil = &s
	}
	return v
}

func handleTaskFollow(db *store.Store) handlerFunc {
	return func(_ context.Context, rc *requestContext, raw json.RawMessage) (any, error) {
		var p struct {
			FollowerTaskID int64  `json:"followerTaskId"`
			FollowerChatID int64  `json:"followerChatId"`
			TargetTaskID   int64  `json:"targetTaskId"`
			Kinds          string `json:"kinds"`
			FollowUntil    string `json:"followUntil"`
		}
		if err := json.Unmarshal(raw, &p); err != nil {
			return nil, fmt.Errorf("task.follow: invalid params: %w", err)
		}
		if rc != nil && rc.runScoped {
			if rc.ident.taskID == 0 {
				return nil, forbidden("task.follow: no task identity")
			}
			if p.FollowerTaskID != 0 && p.FollowerTaskID != rc.ident.taskID {
				return nil, forbidden("task.follow: an agent follows only as its own task")
			}
			p.FollowerTaskID = rc.ident.taskID
		}
		if p.FollowerTaskID <= 0 {
			return nil, &rpcCodeError{code: codeInvalid, msg: "task.follow: followerTaskId is required"}
		}
		if p.TargetTaskID <= 0 {
			return nil, &rpcCodeError{code: codeInvalid, msg: "task.follow: targetTaskId is required"}
		}
		if rc != nil && rc.runScoped && !taskInSubtree(db, rc.ident.taskID, p.TargetTaskID) {
			// A notice carries the target's final text: an agent may follow only
			// itself or tasks in its own subtree.
			return nil, forbidden("task.follow: you may follow only tasks in your own task subtree")
		}
		var until *time.Time
		if p.FollowUntil != "" {
			t, err := time.Parse(time.RFC3339, p.FollowUntil)
			if err != nil {
				return nil, &rpcCodeError{code: codeInvalid, msg: "task.follow: followUntil must be an RFC3339 time"}
			}
			until = &t
		}
		f, suppressed, err := db.CreateExplicitFollow(p.FollowerTaskID, p.FollowerChatID, p.TargetTaskID, p.Kinds, until)
		if err != nil {
			return nil, fmt.Errorf("task.follow: %w", err)
		}
		out := map[string]any{"suppressed": suppressed}
		if suppressed == "" {
			out["follow"] = viewFollow(f)
		}
		return out, nil
	}
}

func handleTaskUnfollow(db *store.Store) handlerFunc {
	return func(_ context.Context, rc *requestContext, raw json.RawMessage) (any, error) {
		var p struct {
			FollowID       int64 `json:"followId"`
			FollowerTaskID int64 `json:"followerTaskId"`
			TargetTaskID   int64 `json:"targetTaskId"`
		}
		if err := json.Unmarshal(raw, &p); err != nil {
			return nil, fmt.Errorf("task.unfollow: invalid params: %w", err)
		}
		if rc != nil && rc.runScoped {
			if p.FollowerTaskID != 0 && p.FollowerTaskID != rc.ident.taskID {
				return nil, forbidden("task.unfollow: an agent unfollows only as its own task")
			}
			p.FollowerTaskID = rc.ident.taskID
		}
		if p.FollowID > 0 {
			f, err := db.GetFollow(p.FollowID)
			if err != nil {
				return nil, fmt.Errorf("task.unfollow: %w", err)
			}
			if rc != nil && rc.runScoped && f.FollowerTaskID != rc.ident.taskID {
				return nil, forbidden("task.unfollow: that follow belongs to another task")
			}
			ok, err := db.CancelFollow(p.FollowID)
			if err != nil {
				return nil, fmt.Errorf("task.unfollow: %w", err)
			}
			return map[string]any{"cancelled": boolCount(ok)}, nil
		}
		if p.FollowerTaskID <= 0 || p.TargetTaskID <= 0 {
			return nil, &rpcCodeError{code: codeInvalid, msg: "task.unfollow: followId, or followerTaskId and targetTaskId, are required"}
		}
		n, err := db.CancelFollowsOf(p.FollowerTaskID, p.TargetTaskID)
		if err != nil {
			return nil, fmt.Errorf("task.unfollow: %w", err)
		}
		return map[string]any{"cancelled": n}, nil
	}
}

func boolCount(ok bool) int64 {
	if ok {
		return 1
	}
	return 0
}

// taskInSubtree reports whether task is root or a descendant of it (a bounded
// parent walk, so a corrupt parent cycle cannot hang the caller).
func taskInSubtree(st *store.Store, root, task int64) bool {
	if root == 0 || task == 0 {
		return false
	}
	cur := task
	for hops := 0; cur != 0 && hops < 256; hops++ {
		if cur == root {
			return true
		}
		t, err := st.GetTask(cur)
		if err != nil || t.ParentTaskID == nil {
			return false
		}
		cur = *t.ParentTaskID
	}
	return false
}
