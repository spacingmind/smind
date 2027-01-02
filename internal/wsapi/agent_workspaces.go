package wsapi

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"

	"github.com/spacingmind/smind/internal/runs"
	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/toolsets"
	"github.com/spacingmind/smind/internal/workspace"
)

func handleAgentWorkspaceCreate(wm *workspace.Manager) handlerFunc {
	return func(_ context.Context, rc *requestContext, raw json.RawMessage) (any, error) {
		if err := requireAgentTool(rc, toolsets.Workspaces); err != nil {
			return nil, err
		}
		var p struct {
			Path  string `json:"path"`
			Title string `json:"title"`
		}
		dec := json.NewDecoder(bytes.NewReader(raw))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&p); err != nil {
			return nil, fmt.Errorf("agentWorkspace.create: %w", err)
		}
		return wm.CreateAgentWorkspace(p.Path, p.Title, rc.ident.runID)
	}
}

type workspaceRenameParams struct {
	ID    int64  `json:"id"`
	Title string `json:"title"`
}

func handleWorkspaceRename(db *store.Store) handlerFunc {
	return func(_ context.Context, rc *requestContext, raw json.RawMessage) (any, error) {
		if err := refuseAgent("workspace.rename", rc); err != nil {
			return nil, err
		}
		var p workspaceRenameParams
		if err := json.Unmarshal(raw, &p); err != nil {
			return nil, fmt.Errorf("workspace.rename: %w", err)
		}
		return db.RenameWorkspace(p.ID, p.Title)
	}
}

func handleAgentWorkspaceChange(wm *workspace.Manager, reg *runs.Registry, db *store.Store, remove bool) handlerFunc {
	return func(_ context.Context, rc *requestContext, raw json.RawMessage) (any, error) {
		if err := requireAgentTool(rc, toolsets.Workspaces); err != nil {
			return nil, err
		}
		var p workspaceRenameParams
		if err := json.Unmarshal(raw, &p); err != nil {
			return nil, fmt.Errorf("agentWorkspace: %w", err)
		}
		w, err := db.GetWorkspace(p.ID)
		if err != nil || !w.AgentCreated() {
			return nil, forbidden("only an agent-created workspace can be changed")
		}
		tasks, release, err := reg.BeginIdleWorkspaceChange(w.ID)
		if err != nil {
			return nil, err
		}
		defer release()
		if !remove {
			return db.RenameWorkspace(w.ID, p.Title)
		}
		summary, err := wm.RemoveWorkspaceEntry(w.ID, tasks)
		return deleteSummaryResult(summary), err
	}
}
