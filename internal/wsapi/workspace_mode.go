package wsapi

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/wsmode"
)

// The workspace mode RPCs (#1334). get is open to any non-agent; set,
// applyPreset and override change who answers permission asks, so they are
// HUMAN-ONLY: no agent, no relay session, only a direct local connection (the
// same gate as workspace.policy.set), and all four names are on
// permpolicy.HumanOnlyRPCs.
//
//	workspace.mode.get          the mode, the presets and the recent Steward decisions
//	workspace.mode.set          supervised | steward (live: read on every ask)
//	workspace.mode.applyPreset  solo | team | managed fills the existing knobs
//	workspace.mode.override     the Human disagrees with a Steward decision
//	workspace.permissions.get   the onboarding state: scopes, floors, generated rules (#1335); optional preview draft
//	workspace.permissions.apply preset, mode and scope answers; only what is named changes (HUMAN-ONLY)
var workspaceModeMethods = []string{"workspace.mode.get", "workspace.mode.set", "workspace.mode.applyPreset", "workspace.mode.override", "workspace.permissions.get", "workspace.permissions.apply"}

type workspaceModeView struct {
	WorkspaceID int64            `json:"workspaceId"`
	Mode        string           `json:"mode"`
	Preset      string           `json:"preset"`
	MergeRule   string           `json:"mergeRule"`
	UpdatedAt   *time.Time       `json:"updatedAt,omitempty"`
	UpdatedBy   string           `json:"updatedBy,omitempty"`
	Presets     []wsmode.Preset  `json:"presets"`
	Decisions   []stewardDecView `json:"decisions"`
}

// stewardDecView is one Steward decision the Human can see and override.
type stewardDecView struct {
	RequestID  string    `json:"requestId"`
	TaskID     int64     `json:"taskId"`
	At         time.Time `json:"at"`
	Decision   string    `json:"decision"` // allow | deny | error
	Tool       string    `json:"tool"`
	Target     string    `json:"target"`
	Reason     string    `json:"reason"`
	Overridden bool      `json:"overridden"`
}

func workspaceModeHumanLocal(method string, rc *requestContext) error {
	switch {
	case rc == nil || rc.runScoped:
		return forbidden(method + " is not available to agents")
	case !rc.local:
		return forbidden(method + " is only available on a direct connection, not over the relay")
	case !rc.atMachine():
		return forbidden(method + " needs a direct local (loopback) connection, not one forwarded by a proxy")
	}
	return nil
}

func decodeModeParams(method string, raw json.RawMessage, v any) error {
	if err := json.Unmarshal(raw, v); err != nil {
		return fmt.Errorf("%s: invalid params: %w", method, err)
	}
	return nil
}

func modeView(db *store.Store, workspaceID int64) (workspaceModeView, error) {
	m, err := db.GetWorkspaceMode(workspaceID)
	if err != nil {
		return workspaceModeView{}, err
	}
	v := workspaceModeView{WorkspaceID: workspaceID, Mode: m.Mode, Preset: m.Preset, MergeRule: m.MergeRule, UpdatedBy: m.UpdatedBy, Presets: wsmode.Presets(), Decisions: []stewardDecView{}}
	if !m.UpdatedAt.IsZero() {
		t := m.UpdatedAt.UTC()
		v.UpdatedAt = &t
	}
	rows, err := db.ListPolicyAudit(store.PolicyAuditFilter{WorkspaceID: workspaceID, Limit: 500})
	if err != nil {
		return v, err
	}
	overridden := map[string]bool{}
	for _, r := range rows {
		if r.Decision == wsmode.DecisionOverride {
			overridden[r.RequestID] = true
		}
	}
	for _, r := range rows {
		if len(v.Decisions) >= 50 {
			break
		}
		switch r.Decision {
		case wsmode.DecisionAllow, wsmode.DecisionDeny, wsmode.DecisionError:
			v.Decisions = append(v.Decisions, stewardDecView{
				RequestID: r.RequestID, TaskID: r.TaskID, At: r.CreatedAt, Decision: strings.TrimPrefix(r.Decision, "steward_"),
				Tool: r.Tool, Target: r.Target, Reason: r.Reasons, Overridden: overridden[r.RequestID],
			})
		}
	}
	return v, nil
}

func workspaceModeHandlers(db *store.Store) map[string]handlerFunc {
	checkWS := func(method string, id int64) error {
		if id <= 0 {
			return fmt.Errorf("%s: workspaceId is required", method)
		}
		if _, err := db.GetWorkspace(id); err != nil {
			return &rpcCodeError{code: codeNotFound, msg: fmt.Sprintf("%s: unknown workspace %d", method, id)}
		}
		return nil
	}
	type idParams struct {
		WorkspaceID int64 `json:"workspaceId"`
	}
	return map[string]handlerFunc{
		"workspace.mode.get": func(_ context.Context, rc *requestContext, raw json.RawMessage) (any, error) {
			const m = "workspace.mode.get"
			if err := refuseAgent(m, rc); err != nil {
				return nil, err
			}
			var p idParams
			if err := decodeModeParams(m, raw, &p); err != nil {
				return nil, err
			}
			if err := checkWS(m, p.WorkspaceID); err != nil {
				return nil, err
			}
			return modeView(db, p.WorkspaceID)
		},
		"workspace.mode.set": func(_ context.Context, rc *requestContext, raw json.RawMessage) (any, error) {
			const m = "workspace.mode.set"
			if err := workspaceModeHumanLocal(m, rc); err != nil {
				return nil, err
			}
			var p struct {
				idParams
				Mode string `json:"mode"`
			}
			if err := decodeModeParams(m, raw, &p); err != nil {
				return nil, err
			}
			if err := checkWS(m, p.WorkspaceID); err != nil {
				return nil, err
			}
			if !wsmode.ValidMode(p.Mode) {
				return nil, fmt.Errorf("%s: mode must be supervised or steward", m)
			}
			cur, err := db.GetWorkspaceMode(p.WorkspaceID)
			if err != nil {
				return nil, err
			}
			cur.Mode, cur.UpdatedBy, cur.UpdatedAt = p.Mode, inboxActor(rc), time.Now().UTC()
			if err := db.SaveWorkspaceMode(cur); err != nil {
				return nil, fmt.Errorf("%s: %w", m, err)
			}
			return modeView(db, p.WorkspaceID)
		},
		"workspace.mode.applyPreset": func(_ context.Context, rc *requestContext, raw json.RawMessage) (any, error) {
			const m = "workspace.mode.applyPreset"
			if err := workspaceModeHumanLocal(m, rc); err != nil {
				return nil, err
			}
			var p struct {
				idParams
				Preset string `json:"preset"`
			}
			if err := decodeModeParams(m, raw, &p); err != nil {
				return nil, err
			}
			if err := checkWS(m, p.WorkspaceID); err != nil {
				return nil, err
			}
			res, err := wsmode.Apply(db, p.WorkspaceID, p.Preset, inboxActor(rc), automationLimits())
			if err != nil {
				return nil, fmt.Errorf("%s: %w", m, err)
			}
			v, err := modeView(db, p.WorkspaceID)
			if err != nil {
				return nil, err
			}
			return struct {
				workspaceModeView
				Applied wsmode.ApplyResult `json:"applied"`
			}{v, res}, nil
		},
		"workspace.permissions.get": func(_ context.Context, rc *requestContext, raw json.RawMessage) (any, error) {
			const m = "workspace.permissions.get"
			if err := refuseAgent(m, rc); err != nil {
				return nil, err
			}
			var p struct {
				idParams
				Preview *wsmode.Answers `json:"preview"`
			}
			if err := decodeModeParams(m, raw, &p); err != nil {
				return nil, err
			}
			if err := checkWS(m, p.WorkspaceID); err != nil {
				return nil, err
			}
			v, err := wsmode.View(db, p.WorkspaceID, p.Preview)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", m, err)
			}
			return v, nil
		},
		"workspace.permissions.apply": func(_ context.Context, rc *requestContext, raw json.RawMessage) (any, error) {
			const m = "workspace.permissions.apply"
			if err := workspaceModeHumanLocal(m, rc); err != nil {
				return nil, err
			}
			var p struct {
				idParams
				wsmode.Answers
			}
			if err := decodeModeParams(m, raw, &p); err != nil {
				return nil, err
			}
			if err := checkWS(m, p.WorkspaceID); err != nil {
				return nil, err
			}
			v, err := wsmode.ApplyOnboarding(db, p.WorkspaceID, p.Answers, inboxActor(rc), automationLimits())
			if err != nil {
				return nil, fmt.Errorf("%s: %w", m, err)
			}
			return v, nil
		},
		"workspace.mode.override": func(_ context.Context, rc *requestContext, raw json.RawMessage) (any, error) {
			const m = "workspace.mode.override"
			if err := workspaceModeHumanLocal(m, rc); err != nil {
				return nil, err
			}
			var p struct {
				idParams
				RequestID string `json:"requestId"`
			}
			if err := decodeModeParams(m, raw, &p); err != nil {
				return nil, err
			}
			if err := checkWS(m, p.WorkspaceID); err != nil {
				return nil, err
			}
			if _, err := wsmode.Override(db, p.WorkspaceID, p.RequestID, inboxActor(rc), time.Now()); err != nil {
				return nil, fmt.Errorf("%s: %w", m, err)
			}
			return modeView(db, p.WorkspaceID)
		},
	}
}
