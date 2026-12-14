package wsapi

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/workspace"
)

// The workspace agent context RPCs (#1170): what a new chat's first prompt
// carries about its workspace, for every provider.
//
//	workspace.agentContext.get  the stored settings plus a preview of the exact
//	                            text an agent receives (of a draft, when given)
//	workspace.agentContext.set  replace the settings (HUMAN-ONLY: the notes are
//	                            the Human's; an agent cannot write what agents read)
//
// Neither is on RunScopedMethods; set is on permpolicy.HumanOnlyRPCs.

// agentContextView is workspace.agentContext.get's result. Preview is the
// exact text the next new chat's first prompt would carry ("" = nothing);
// Snapshot is the snapshot block alone, built even while the snapshot is
// switched off, so the Human can see it before turning it on.
type agentContextView struct {
	WorkspaceID  int64                       `json:"workspaceId"`
	Context      store.WorkspaceAgentContext `json:"context"`
	Preview      string                      `json:"preview"`
	Snapshot     string                      `json:"snapshot"`
	MaxNotes     int                         `json:"maxNotesBytes"`
	MinByteCap   int                         `json:"minByteCap"`
	MaxByteCap   int                         `json:"maxByteCap"`
	PreviewOfDir string                      `json:"previewDir"`
}

func agentContextHandlers(db *store.Store) map[string]handlerFunc {
	workspaceOf := func(method string, id int64) (store.Workspace, error) {
		if id <= 0 {
			return store.Workspace{}, fmt.Errorf("%s: workspaceId is required", method)
		}
		ws, err := db.GetWorkspace(id)
		if err != nil {
			return store.Workspace{}, &rpcCodeError{code: codeNotFound, msg: fmt.Sprintf("%s: unknown workspace %d", method, id)}
		}
		return ws, nil
	}
	view := func(ctx context.Context, ws store.Workspace, c store.WorkspaceAgentContext) agentContextView {
		c = c.Normalize()
		gitless := ws.Vcs == store.VcsNone
		return agentContextView{
			WorkspaceID:  ws.ID,
			Context:      c,
			Preview:      workspace.AgentContextSeed(ctx, ws.Path, gitless, c),
			Snapshot:     workspace.AgentSnapshot(ctx, ws.Path, gitless, c),
			MaxNotes:     store.AgentNotesMaxBytes,
			MinByteCap:   store.AgentContextMinByteCap,
			MaxByteCap:   store.AgentContextMaxByteCap,
			PreviewOfDir: ws.Path,
		}
	}
	return map[string]handlerFunc{
		"workspace.agentContext.get": func(ctx context.Context, rc *requestContext, raw json.RawMessage) (any, error) {
			const m = "workspace.agentContext.get"
			if err := refuseAgent(m, rc); err != nil {
				return nil, err
			}
			var p struct {
				WorkspaceID int64                        `json:"workspaceId"`
				Draft       *store.WorkspaceAgentContext `json:"draft"`
			}
			if err := json.Unmarshal(raw, &p); err != nil {
				return nil, fmt.Errorf("%s: invalid params: %w", m, err)
			}
			ws, err := workspaceOf(m, p.WorkspaceID)
			if err != nil {
				return nil, err
			}
			c, err := db.GetWorkspaceAgentContext(ws.ID)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", m, err)
			}
			if p.Draft != nil {
				// A draft is previewed, never stored; an invalid one is refused
				// so the preview never shows what a save would reject.
				d := p.Draft.Normalize()
				if err := store.ValidateWorkspaceAgentContext(d); err != nil {
					return nil, fmt.Errorf("%s: %w", m, err)
				}
				c = d
			}
			return view(ctx, ws, c), nil
		},
		"workspace.agentContext.set": func(ctx context.Context, rc *requestContext, raw json.RawMessage) (any, error) {
			const m = "workspace.agentContext.set"
			if err := refuseAgent(m, rc); err != nil {
				return nil, err
			}
			var p struct {
				WorkspaceID int64                       `json:"workspaceId"`
				Context     store.WorkspaceAgentContext `json:"context"`
			}
			if err := json.Unmarshal(raw, &p); err != nil {
				return nil, fmt.Errorf("%s: invalid params: %w", m, err)
			}
			ws, err := workspaceOf(m, p.WorkspaceID)
			if err != nil {
				return nil, err
			}
			c, err := db.SetWorkspaceAgentContext(ws.ID, p.Context)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", m, err)
			}
			return view(ctx, ws, c), nil
		},
	}
}
