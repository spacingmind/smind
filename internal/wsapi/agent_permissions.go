package wsapi

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"

	"github.com/spacingmind/smind/internal/runs"
	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/toolsets"
)

func requireAgentTool(rc *requestContext, set string) error {
	if rc == nil || !rc.runScoped || rc.ident.runID == "" || rc.ident.taskID <= 0 {
		return forbidden("requires an identified run")
	}
	if !toolsets.On(set) {
		return forbidden(set + " is disabled")
	}
	return nil
}

func handleAgentPermissionRespond(reg *runs.Registry, db *store.Store) handlerFunc {
	admission := newSeatAdmission(reg, nil, db)
	return func(_ context.Context, rc *requestContext, raw json.RawMessage) (any, error) {
		if err := requireAgentTool(rc, toolsets.PermissionAnswers); err != nil {
			return nil, err
		}
		var p struct {
			RunID     string `json:"runId"`
			RequestID string `json:"requestId"`
			Decision  string `json:"decision"`
			Reason    string `json:"reason"`
		}
		dec := json.NewDecoder(bytes.NewReader(raw))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&p); err != nil {
			return nil, fmt.Errorf("agentPermission.respond: %w", err)
		}
		target, err := reg.State(p.RunID)
		if err != nil || target.Status != runs.StatusRunning || p.RunID == rc.ident.runID || !admission.isInSubtree(rc.ident.taskID, target.TaskID) {
			return nil, forbidden("permission answers require a descendant task")
		}
		delivered, err := reg.RespondAgentPermission(p.RunID, p.RequestID, p.Decision, p.Reason, rc.ident.runID)
		if err != nil {
			return nil, err
		}
		return struct {
			ReasonDelivered bool `json:"reasonDelivered"`
		}{delivered}, nil
	}
}
