package wsapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/spacingmind/smind/internal/runs"
	"github.com/spacingmind/smind/internal/store"
)

// The scoped agent memory RPCs (#1293, Discussion #1148).
//
//	memory.write    an agent's create or compare-and-set update, in its own
//	                task's workspace and scope (run-scoped; agents only)
//	memory.search   active entries matching words (run-scoped; an agent sees
//	                its workspace and its own task's entries)
//	memory.list     entries with filters, pending ones included (Human)
//	memory.get      one entry with its history (Human)
//	memory.set      the Human's create or compare-and-set edit (HUMAN-ONLY)
//	memory.activate make a pending entry active (HUMAN-ONLY)
//	memory.delete   remove an entry and its history for good (HUMAN-ONLY)
//
// memory.write refuses a connection that has not identified as a run, so an
// entry's author is always the daemon's account of who wrote it.

const (
	memorySearchDefaultLimit = 20
	memorySearchMaxLimit     = 50
	memoryListMaxLimit       = 500
)

type memoryWriteParams struct {
	ID      int64  `json:"id"`
	Version int    `json:"version"`
	Kind    string `json:"kind"`
	Body    string `json:"body"`
	Scope   string `json:"scope"`
	// WorkspaceID and TaskID pick the scope for memory.set; an agent's
	// memory.write may only name its own.
	WorkspaceID int64 `json:"workspaceId"`
	TaskID      int64 `json:"taskId"`
}

type memoryWriteResult struct {
	Entry store.MemoryEntry `json:"entry"`
	// Pending says the entry waits for the Human's approval and is not read
	// into prompts until then.
	Pending bool `json:"pending"`
}

func memoryError(m string, err error) error {
	switch {
	case errors.Is(err, store.ErrMemoryNotFound):
		return &rpcCodeError{code: codeNotFound, msg: m + ": " + err.Error()}
	case errors.Is(err, store.ErrMemoryStale), errors.Is(err, store.ErrMemoryInvalid), errors.Is(err, store.ErrMemoryScopeFull):
		return &rpcCodeError{code: codeInvalid, msg: m + ": " + err.Error()}
	}
	return fmt.Errorf("%s: %w", m, err)
}

func memoryChanged(bus *eventBus, e store.MemoryEntry, op string) {
	if bus == nil {
		return
	}
	var taskID int64
	if e.TaskID != nil {
		taskID = *e.TaskID
	}
	bus.PublishNotifier(Event{Topic: TopicMemoryChanged, Payload: memoryChangedPayload{ID: e.ID, WorkspaceID: e.WorkspaceID, TaskID: taskID,
		Op: op, Version: e.Version, Status: e.Status, Kind: e.Kind, Scope: e.Scope}})
}

func memoryHandlers(db *store.Store, reg *runs.Registry, bus *eventBus) map[string]handlerFunc {
	return map[string]handlerFunc{
		"memory.write": func(_ context.Context, rc *requestContext, raw json.RawMessage) (any, error) {
			return memoryWrite(db, reg, bus, rc, raw)
		},
		"memory.search": func(_ context.Context, rc *requestContext, raw json.RawMessage) (any, error) {
			return memorySearch(db, rc, raw)
		},
		"memory.list": func(_ context.Context, rc *requestContext, raw json.RawMessage) (any, error) {
			const m = "memory.list"
			if err := refuseAgent(m, rc); err != nil {
				return nil, err
			}
			var p struct {
				WorkspaceID int64  `json:"workspaceId"`
				TaskID      int64  `json:"taskId"`
				Scope       string `json:"scope"`
				Kind        string `json:"kind"`
				Status      string `json:"status"`
				Query       string `json:"query"`
				Limit       int    `json:"limit"`
			}
			if err := json.Unmarshal(raw, &p); err != nil {
				return nil, fmt.Errorf("%s: invalid params: %w", m, err)
			}
			if p.Limit <= 0 || p.Limit > memoryListMaxLimit {
				p.Limit = memoryListMaxLimit
			}
			entries, err := db.ListMemory(store.MemoryFilter{WorkspaceID: p.WorkspaceID, TaskID: p.TaskID, Scope: p.Scope, Kind: p.Kind, Status: p.Status, Query: p.Query, Limit: p.Limit})
			if err != nil {
				return nil, memoryError(m, err)
			}
			return map[string]any{"entries": nonNilEntries(entries)}, nil
		},
		"memory.get": func(_ context.Context, rc *requestContext, raw json.RawMessage) (any, error) {
			const m = "memory.get"
			if err := refuseAgent(m, rc); err != nil {
				return nil, err
			}
			var p struct {
				ID int64 `json:"id"`
			}
			if err := json.Unmarshal(raw, &p); err != nil {
				return nil, fmt.Errorf("%s: invalid params: %w", m, err)
			}
			e, err := db.GetMemory(p.ID)
			if err != nil {
				return nil, memoryError(m, err)
			}
			hist, err := db.MemoryHistory(p.ID)
			if err != nil {
				return nil, memoryError(m, err)
			}
			if hist == nil {
				hist = []store.MemoryRevision{}
			}
			return map[string]any{"entry": e, "history": hist}, nil
		},
		"memory.set": func(_ context.Context, rc *requestContext, raw json.RawMessage) (any, error) {
			return memorySet(db, bus, rc, raw)
		},
		"memory.activate": func(_ context.Context, rc *requestContext, raw json.RawMessage) (any, error) {
			const m = "memory.activate"
			if err := refuseAgent(m, rc); err != nil {
				return nil, err
			}
			var p struct {
				ID      int64 `json:"id"`
				Version int   `json:"version"`
			}
			if err := json.Unmarshal(raw, &p); err != nil {
				return nil, fmt.Errorf("%s: invalid params: %w", m, err)
			}
			before, err := db.GetMemory(p.ID)
			if err != nil {
				return nil, memoryError(m, err)
			}
			if p.Version == 0 {
				return nil, &rpcCodeError{code: codeInvalid, msg: m + ": version is required (the version you reviewed)"}
			}
			e, err := db.ApproveMemory(p.ID, p.Version)
			if err != nil {
				return nil, memoryError(m, err)
			}
			if e.Version != before.Version {
				memoryChanged(bus, e, "approved")
			}
			return map[string]any{"entry": e}, nil
		},
		"memory.delete": func(_ context.Context, rc *requestContext, raw json.RawMessage) (any, error) {
			const m = "memory.delete"
			if err := refuseAgent(m, rc); err != nil {
				return nil, err
			}
			var p struct {
				ID int64 `json:"id"`
			}
			if err := json.Unmarshal(raw, &p); err != nil {
				return nil, fmt.Errorf("%s: invalid params: %w", m, err)
			}
			e, err := db.DeleteMemory(p.ID)
			if err != nil {
				return nil, memoryError(m, err)
			}
			memoryChanged(bus, e, "deleted")
			return map[string]any{"deleted": e.ID}, nil
		},
	}
}

func nonNilEntries(es []store.MemoryEntry) []store.MemoryEntry {
	if es == nil {
		return []store.MemoryEntry{}
	}
	return es
}

// memoryScopeTask maps a write's scope onto the task id of the entry
// (0 for the workspace scope).
func memoryScopeTask(m, scope string, taskID int64) (int64, error) {
	switch scope {
	case "", store.MemoryScopeWorkspace:
		return 0, nil
	case store.MemoryScopeTask:
		if taskID <= 0 {
			return 0, &rpcCodeError{code: codeInvalid, msg: m + ": scope task needs a taskId"}
		}
		return taskID, nil
	}
	return 0, &rpcCodeError{code: codeInvalid, msg: fmt.Sprintf("%s: scope must be %s or %s, got %q", m, store.MemoryScopeWorkspace, store.MemoryScopeTask, scope)}
}

func memoryWrite(db *store.Store, reg *runs.Registry, bus *eventBus, rc *requestContext, raw json.RawMessage) (any, error) {
	const m = "memory.write"
	if rc == nil || !rc.runScoped || rc.ident.taskID <= 0 {
		return nil, forbidden(m + " is for agent runs; the Human uses memory.set")
	}
	var p memoryWriteParams
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, fmt.Errorf("%s: invalid params: %w", m, err)
	}
	own := rc.ident.taskID
	task, err := db.GetTask(own)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", m, err)
	}
	if p.WorkspaceID != 0 && p.WorkspaceID != task.WorkspaceID {
		return nil, forbidden(m + ": an agent writes only to its own task's workspace")
	}
	if p.TaskID != 0 && p.TaskID != own {
		return nil, forbidden(m + ": an agent writes only to its own task's scope")
	}
	w := store.MemoryWrite{Kind: p.Kind, Body: p.Body, Author: store.MemoryAgentAuthor(own), SourceTaskID: own, SourceRunID: rc.ident.runID}
	if reg != nil {
		w.Pending = reg.MemoryWriteNeedsApproval(p.Kind)
	} else {
		w.Pending = p.Kind == store.MemoryKindDecision
	}
	var e store.MemoryEntry
	op := "created"
	if p.ID > 0 {
		cur, err := db.GetMemory(p.ID)
		if err != nil {
			return nil, memoryError(m, err)
		}
		if cur.WorkspaceID != task.WorkspaceID || (cur.TaskID != nil && *cur.TaskID != own) {
			return nil, forbidden(m + ": the entry is outside your task's scope")
		}
		if cur.Author == store.MemoryAuthorHuman {
			return nil, forbidden(m + ": only the Human edits the Human's entries")
		}
		if p.Version <= 0 {
			return nil, &rpcCodeError{code: codeInvalid, msg: m + ": version is required to update an entry (compare-and-set)"}
		}
		if e, err = db.UpdateMemory(p.ID, p.Version, w); err != nil {
			return nil, memoryError(m, err)
		}
		op = "updated"
	} else {
		scopeTask, err := memoryScopeTask(m, p.Scope, own)
		if err != nil {
			return nil, err
		}
		if e, err = db.CreateMemory(task.WorkspaceID, scopeTask, w); err != nil {
			return nil, memoryError(m, err)
		}
	}
	memoryChanged(bus, e, op)
	return memoryWriteResult{Entry: e, Pending: e.Status == store.MemoryStatusPending}, nil
}

func memorySet(db *store.Store, bus *eventBus, rc *requestContext, raw json.RawMessage) (any, error) {
	const m = "memory.set"
	if err := refuseAgent(m, rc); err != nil {
		return nil, err
	}
	var p memoryWriteParams
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, fmt.Errorf("%s: invalid params: %w", m, err)
	}
	w := store.MemoryWrite{Kind: p.Kind, Body: p.Body, Author: store.MemoryAuthorHuman}
	var e store.MemoryEntry
	var err error
	op := "created"
	if p.ID > 0 {
		if p.Version <= 0 {
			return nil, &rpcCodeError{code: codeInvalid, msg: m + ": version is required to edit an entry (compare-and-set)"}
		}
		if e, err = db.UpdateMemory(p.ID, p.Version, w); err != nil {
			return nil, memoryError(m, err)
		}
		op = "updated"
	} else {
		ws := p.WorkspaceID
		if p.TaskID > 0 {
			t, err := db.GetTask(p.TaskID)
			if err != nil {
				return nil, &rpcCodeError{code: codeNotFound, msg: fmt.Sprintf("%s: unknown task %d", m, p.TaskID)}
			}
			if ws != 0 && ws != t.WorkspaceID {
				return nil, &rpcCodeError{code: codeInvalid, msg: fmt.Sprintf("%s: task %d is not in workspace %d", m, p.TaskID, ws)}
			}
			ws = t.WorkspaceID
		}
		if ws <= 0 {
			return nil, &rpcCodeError{code: codeInvalid, msg: m + ": workspaceId (or taskId) is required"}
		}
		scope := p.Scope
		if scope == "" && p.TaskID > 0 {
			scope = store.MemoryScopeTask
		}
		scopeTask, err := memoryScopeTask(m, scope, p.TaskID)
		if err != nil {
			return nil, err
		}
		if e, err = db.CreateMemory(ws, scopeTask, w); err != nil {
			return nil, memoryError(m, err)
		}
	}
	memoryChanged(bus, e, op)
	return memoryWriteResult{Entry: e}, nil
}

func memorySearch(db *store.Store, rc *requestContext, raw json.RawMessage) (any, error) {
	const m = "memory.search"
	var p struct {
		Query       string `json:"query"`
		Kind        string `json:"kind"`
		Scope       string `json:"scope"`
		WorkspaceID int64  `json:"workspaceId"`
		TaskID      int64  `json:"taskId"`
		Limit       int    `json:"limit"`
	}
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, fmt.Errorf("%s: invalid params: %w", m, err)
	}
	if p.Limit <= 0 {
		p.Limit = memorySearchDefaultLimit
	}
	p.Limit = min(p.Limit, memorySearchMaxLimit)
	f := store.MemoryFilter{Query: p.Query, Kind: p.Kind, Scope: p.Scope, Status: store.MemoryStatusActive, Limit: p.Limit}
	if rc != nil && rc.runScoped {
		task, err := db.GetTask(rc.ident.taskID)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", m, err)
		}
		if (p.WorkspaceID != 0 && p.WorkspaceID != task.WorkspaceID) || (p.TaskID != 0 && p.TaskID != task.ID) {
			return nil, forbidden(m + ": an agent reads only its own task's workspace and scope")
		}
		f.WorkspaceID, f.TaskID = task.WorkspaceID, task.ID
	} else {
		if p.WorkspaceID <= 0 && p.TaskID > 0 {
			if t, err := db.GetTask(p.TaskID); err == nil {
				p.WorkspaceID = t.WorkspaceID
			}
		}
		if p.WorkspaceID <= 0 {
			return nil, &rpcCodeError{code: codeInvalid, msg: m + ": workspaceId (or taskId) is required"}
		}
		f.WorkspaceID, f.TaskID = p.WorkspaceID, p.TaskID
	}
	entries, err := db.ListMemory(f)
	if err != nil {
		return nil, memoryError(m, err)
	}
	return map[string]any{"entries": nonNilEntries(entries)}, nil
}
