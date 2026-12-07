package wsapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/spacingmind/smind/internal/events"
	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/treechannel"
)

func handleTreePost(db *store.Store, lim *treechannel.Limiter) handlerFunc {
	return func(ctx context.Context, rc *requestContext, raw json.RawMessage) (any, error) {
		var p struct {
			RootTaskID  int64  `json:"rootTaskId"`
			TaskID      int64  `json:"taskId"` // author; filled from identity for run-scoped callers
			Body        string `json:"body"`
			MentionTask int64  `json:"mentionTaskId"`
		}
		if err := json.Unmarshal(raw, &p); err != nil {
			return nil, fmt.Errorf("tree.post: invalid params: %w", err)
		}
		if rc != nil && rc.runScoped {
			if rc.ident.taskID == 0 {
				return nil, forbidden("tree.post: no task identity")
			}
			p.TaskID = rc.ident.taskID
		}
		if p.TaskID <= 0 {
			return nil, &rpcCodeError{code: codeInvalid, msg: "tree.post: taskId (author) is required"}
		}
		if p.RootTaskID <= 0 {
			// default to author's root
			root, err := treechannel.RootOf(db, p.TaskID)
			if err != nil {
				return nil, fmt.Errorf("tree.post: %w", err)
			}
			p.RootTaskID = root
		}
		// Membership: author must be in the tree.
		in, err := treechannel.InTree(db, p.RootTaskID, p.TaskID)
		if err != nil {
			return nil, fmt.Errorf("tree.post: %w", err)
		}
		if !in {
			return nil, forbidden("tree.post: author is not in the tree")
		}
		// Run-scoped callers may only post to their own tree.
		if rc != nil && rc.runScoped {
			inRoot, err := treechannel.InTree(db, p.RootTaskID, rc.ident.taskID)
			if err != nil || !inRoot {
				return nil, forbidden("tree.post: you may only post to your own task tree")
			}
		}
		res, err := treechannel.PostMessage(ctx, db, lim, treechannel.PostInput{
			RootTaskID: p.RootTaskID, AuthorTaskID: p.TaskID, Body: p.Body, MentionTask: p.MentionTask,
		}, time.Now())
		if err != nil {
			switch {
			case errors.Is(err, treechannel.ErrDeadMention):
				return nil, &rpcCodeError{code: codeInvalid, msg: err.Error()}
			case errors.Is(err, treechannel.ErrRateLimited):
				return nil, &rpcCodeError{code: codeInvalid, msg: err.Error()}
			case errors.Is(err, treechannel.ErrEmptyBody), errors.Is(err, treechannel.ErrBodyTooLong):
				return nil, &rpcCodeError{code: codeInvalid, msg: err.Error()}
			default:
				return nil, fmt.Errorf("tree.post: %w", err)
			}
		}
		return res, nil
	}
}

func handleTreeRead(db *store.Store) handlerFunc {
	return func(ctx context.Context, rc *requestContext, raw json.RawMessage) (any, error) {
		var p struct {
			RootTaskID int64 `json:"rootTaskId"`
			TaskID     int64 `json:"taskId"` // membership check
			Cursor     int64 `json:"cursor"`
			MaxBytes   int   `json:"maxBytes"`
		}
		if err := json.Unmarshal(raw, &p); err != nil {
			return nil, fmt.Errorf("tree.read: invalid params: %w", err)
		}
		taskID := p.TaskID
		if rc != nil && rc.runScoped {
			if rc.ident.taskID == 0 {
				return nil, forbidden("tree.read: no task identity")
			}
			taskID = rc.ident.taskID
		}
		if p.RootTaskID <= 0 {
			if taskID <= 0 {
				return nil, &rpcCodeError{code: codeInvalid, msg: "tree.read: rootTaskId or taskId is required"}
			}
			root, err := treechannel.RootOf(db, taskID)
			if err != nil {
				return nil, fmt.Errorf("tree.read: %w", err)
			}
			p.RootTaskID = root
		}
		if taskID > 0 {
			in, err := treechannel.InTree(db, p.RootTaskID, taskID)
			if err != nil {
				return nil, fmt.Errorf("tree.read: %w", err)
			}
			if !in {
				return nil, forbidden("tree.read: task is not in the tree")
			}
		} else if rc != nil && rc.runScoped {
			return nil, forbidden("tree.read: no task identity")
		}
		res, err := treechannel.Read(ctx, db.DB(), p.RootTaskID, p.Cursor, p.MaxBytes)
		if err != nil {
			if errors.Is(err, events.ErrResyncRequired) {
				return treechannel.ReadResult{Posts: []treechannel.Post{}, NextCursor: 0, Resync: true}, nil
			}
			return nil, fmt.Errorf("tree.read: %w", err)
		}
		return res, nil
	}
}

func handleTreeOverview(db *store.Store, narrator *treechannel.Narrator) handlerFunc {
	return func(_ context.Context, rc *requestContext, raw json.RawMessage) (any, error) {
		var p struct {
			RootTaskID int64 `json:"rootTaskId"`
			TaskID     int64 `json:"taskId"`
		}
		if err := json.Unmarshal(raw, &p); err != nil {
			return nil, fmt.Errorf("tree.overview: invalid params: %w", err)
		}
		taskID := p.TaskID
		if rc != nil && rc.runScoped {
			if rc.ident.taskID == 0 {
				return nil, forbidden("tree.overview: no task identity")
			}
			taskID = rc.ident.taskID
		}
		if p.RootTaskID <= 0 {
			if taskID <= 0 {
				return nil, &rpcCodeError{code: codeInvalid, msg: "tree.overview: rootTaskId or taskId is required"}
			}
			root, err := treechannel.RootOf(db, taskID)
			if err != nil {
				return nil, fmt.Errorf("tree.overview: %w", err)
			}
			p.RootTaskID = root
		}
		if taskID > 0 {
			in, err := treechannel.InTree(db, p.RootTaskID, taskID)
			if err != nil {
				return nil, fmt.Errorf("tree.overview: %w", err)
			}
			if !in {
				return nil, forbidden("tree.overview: task is not in the tree")
			}
		}
		if narrator == nil {
			return treechannel.Overview{RootTaskID: p.RootTaskID}, nil
		}
		return narrator.Overview(p.RootTaskID), nil
	}
}

// TreeNarrator returns the tree channel narrator consumer (E9, #1278).
func (a *API) TreeNarrator() *treechannel.Narrator { return a.treeNarrator }
