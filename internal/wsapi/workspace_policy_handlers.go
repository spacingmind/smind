package wsapi

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/workspace"
)

func handleWorkspacePolicyGet(wm *workspace.Manager) handlerFunc {
	return func(_ context.Context, _ *requestContext, raw json.RawMessage) (any, error) {
		var p struct {
			WorkspaceID int64 `json:"workspaceId"`
		}
		if err := json.Unmarshal(raw, &p); err != nil {
			return nil, fmt.Errorf("workspace.policy.get: invalid params: %w", err)
		}
		pol, err := wm.GetWorkspacePolicy(p.WorkspaceID)
		if err != nil {
			return nil, fmt.Errorf("workspace.policy.get: %w", err)
		}
		return pol.Normalize(), nil
	}
}

func handleWorkspacePolicySet(wm *workspace.Manager) handlerFunc {
	return func(_ context.Context, rc *requestContext, raw json.RawMessage) (any, error) {
		switch {
		case rc == nil || rc.runScoped:
			return nil, forbidden("workspace.policy.set is not available to agents")
		case !rc.local:
			return nil, forbidden("workspace.policy.set is only available on a direct connection, not over the relay")
		case !rc.atMachine():
			return nil, forbidden("workspace.policy.set needs a direct local (loopback) connection, not one forwarded by a proxy")
		}
		var p struct {
			WorkspaceID int64                 `json:"workspaceId"`
			Policy      store.WorkspacePolicy `json:"policy"`
		}
		if err := json.Unmarshal(raw, &p); err != nil {
			return nil, fmt.Errorf("workspace.policy.set: invalid params: %w", err)
		}
		set, err := wm.SetWorkspacePolicy(p.WorkspaceID, p.Policy)
		if err != nil {
			return nil, fmt.Errorf("workspace.policy.set: %w", err)
		}
		return set.Normalize(), nil
	}
}
