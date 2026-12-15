package wsapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/spacingmind/smind/internal/knowledge"
	"github.com/spacingmind/smind/internal/store"
)

// Workspace knowledge search RPCs (#1298, Discussion #1149):
//
//	knowledge.search   bounded, cited, untrusted-fenced search over a workspace's
//	                   knowledge index (run-scoped; an agent searches only its
//	                   own task's workspace)
//	knowledge.rebuild  rebuild a workspace's knowledge index from disk + store
//	                   (HUMAN-ONLY)
//	knowledge.status   read-only freshness/index status for a workspace (Human)

func knowledgeHandlers(db *store.Store, svc *knowledge.Service) map[string]handlerFunc {
	return map[string]handlerFunc{
		"knowledge.search": func(ctx context.Context, rc *requestContext, raw json.RawMessage) (any, error) {
			return knowledgeSearch(ctx, db, svc, rc, raw)
		},
		"knowledge.rebuild": func(ctx context.Context, rc *requestContext, raw json.RawMessage) (any, error) {
			const m = "knowledge.rebuild"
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
			res, err := svc.RebuildWorkspace(ctx, p.WorkspaceID)
			if err != nil {
				return nil, knowledgeError(m, err)
			}
			return res, nil
		},
		"knowledge.status": func(_ context.Context, rc *requestContext, raw json.RawMessage) (any, error) {
			const m = "knowledge.status"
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
			st, err := svc.Status(p.WorkspaceID)
			if err != nil {
				return nil, knowledgeError(m, err)
			}
			return map[string]any{"workspaceId": p.WorkspaceID, "freshness": st}, nil
		},
	}
}

func knowledgeSearch(ctx context.Context, db *store.Store, svc *knowledge.Service, rc *requestContext, raw json.RawMessage) (any, error) {
	const m = "knowledge.search"
	var p struct {
		WorkspaceID int64    `json:"workspaceId"`
		TaskID      int64    `json:"taskId"`
		Query       string   `json:"query"`
		Sources     []string `json:"sources"`
		Limit       int      `json:"limit"`
	}
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, fmt.Errorf("%s: invalid params: %w", m, err)
	}
	if strings.TrimSpace(p.Query) == "" {
		return nil, &rpcCodeError{code: codeInvalid, msg: m + ": query is required"}
	}
	if rc != nil && rc.runScoped {
		task, err := db.GetTask(rc.ident.taskID)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", m, err)
		}
		if p.WorkspaceID != 0 && p.WorkspaceID != task.WorkspaceID {
			return nil, forbidden(m + ": an agent searches only its own task's workspace")
		}
		if p.TaskID != 0 && p.TaskID != task.ID {
			return nil, forbidden(m + ": an agent searches only its own task's workspace")
		}
		p.WorkspaceID = task.WorkspaceID
	} else {
		if p.WorkspaceID <= 0 && p.TaskID > 0 {
			if t, err := db.GetTask(p.TaskID); err == nil {
				p.WorkspaceID = t.WorkspaceID
			}
		}
		if p.WorkspaceID <= 0 {
			return nil, &rpcCodeError{code: codeInvalid, msg: m + ": workspaceId (or taskId) is required"}
		}
	}
	res, err := svc.Search(ctx, knowledge.SearchRequest{
		WorkspaceID: p.WorkspaceID,
		Query:       p.Query,
		Sources:     p.Sources,
		Limit:       p.Limit,
	})
	if err != nil {
		return nil, knowledgeError(m, err)
	}
	return res, nil
}

func knowledgeError(m string, err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return &rpcCodeError{code: codeNotFound, msg: m + ": workspace not found"}
	}
	if strings.Contains(err.Error(), "unknown knowledge source") || strings.Contains(err.Error(), "is required") {
		return &rpcCodeError{code: codeInvalid, msg: m + ": " + err.Error()}
	}
	return fmt.Errorf("%s: %w", m, err)
}

// Knowledge returns the workspace knowledge search service (#1298).
func (a *API) Knowledge() *knowledge.Service { return a.knowledge }

// KnowledgeConsumer returns the journal consumer that incrementally updates
// workspace knowledge indexes (#1298).
func (a *API) KnowledgeConsumer() *knowledge.Consumer {
	if a.knowledge == nil {
		return nil
	}
	return a.knowledge.Consumer()
}
