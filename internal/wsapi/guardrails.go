package wsapi

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"

	"github.com/spacingmind/smind/internal/guardrail"
	"github.com/spacingmind/smind/internal/runs"
	"github.com/spacingmind/smind/internal/store"
)

// Content guardrails (#1155). toolGuard checks what a run-scoped connection
// (an agent's `smind mcp serve` tools) gets back from the daemon, with the
// run's guardrail config: redact rewrites each matched string behind a
// marker, block answers with an error instead of the result. Either leaves a
// hit row and a note in the run's timeline. Tools a provider runs itself
// (its own file reads, shell and web fetches) never pass through here.
//
// The guardrail.* RPCs are the Human's: none is on RunScopedMethods, and the
// writes are on permpolicy.HumanOnlyRPCs, so an agent cannot turn its own
// guardrail off or allow what it was blocked on.

type toolGuard struct {
	db   *store.Store
	runs *runs.Registry
}

// check returns the result to send. With the run's tool-result guardrail off
// it returns result untouched without encoding it.
func (g *toolGuard) check(rc *requestContext, method string, result any) (any, error) {
	if g == nil || g.runs == nil || rc == nil || !rc.runScoped || method == "session.identify" {
		return result, nil
	}
	cfg, taskID, wsID, ok := g.runs.RunGuardrail(rc.ident.runID)
	if !ok || !cfg.ToolResultsOn() {
		return result, nil
	}
	raw, err := json.Marshal(result)
	if err != nil {
		return result, nil
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return result, nil
	}
	if fs, _ := guardrail.CheckValue(v, cfg.Detectors, nil); len(fs) == 0 {
		return result, nil
	}
	excepted, err := g.db.GuardrailExcepted(wsID)
	if err != nil {
		return nil, fmt.Errorf("guardrail: %w", err)
	}
	fs, red := guardrail.CheckValue(v, cfg.Detectors, excepted)
	if len(fs) == 0 {
		return result, nil
	}
	base := store.GuardrailHit{WorkspaceID: wsID, TaskID: taskID, RunID: rc.ident.runID, Direction: store.GuardrailDirectionToolResult, Source: method, Action: store.GuardrailActionRedacted}
	if cfg.ToolResults == guardrail.ModeBlock {
		base.Action = store.GuardrailActionBlocked
	}
	ids, herr := g.db.RecordGuardrailHits(base, fs)
	if herr != nil {
		log.Printf("wsapi: guardrail: %v", herr)
	}
	if cfg.ToolResults == guardrail.ModeBlock {
		blocked := &runs.GuardrailBlockedError{Direction: store.GuardrailDirectionToolResult, Findings: fs, HitIDs: ids}
		g.note(rc.ident.runID, "guardrail blocked the result of "+method+": "+guardrail.Summary(fs)+hitSuffix(ids))
		return nil, blocked
	}
	g.note(rc.ident.runID, runs.GuardrailNote(store.GuardrailDirectionToolResult, method, fs, ids))
	return red, nil
}

func (g *toolGuard) note(runID, text string) {
	if err := g.runs.NoteRunEvent(runID, text); err != nil {
		log.Printf("wsapi: guardrail note: %v", err)
	}
}

func hitSuffix(ids []int64) string {
	if len(ids) == 0 {
		return ""
	}
	s := " (hit"
	for i, id := range ids {
		if i > 0 {
			s += ","
		}
		s += fmt.Sprintf(" %d", id)
	}
	return s + ")"
}

// guardrailHitRows is how many hits guardrail.hits returns at most.
const guardrailHitRows = 200

type guardrailScopeParams struct {
	WorkspaceID int64 `json:"workspaceId"`
	ProfileID   int64 `json:"profileId"`
}

func (p guardrailScopeParams) scope(m string) (string, int64, error) {
	switch {
	case p.WorkspaceID > 0 && p.ProfileID > 0:
		return "", 0, &rpcCodeError{code: codeInvalid, msg: m + ": give workspaceId or profileId, not both"}
	case p.WorkspaceID > 0:
		return store.GuardrailScopeWorkspace, p.WorkspaceID, nil
	case p.ProfileID > 0:
		return store.GuardrailScopeProfile, p.ProfileID, nil
	}
	return "", 0, &rpcCodeError{code: codeInvalid, msg: m + ": workspaceId or profileId is required"}
}

func guardrailErr(m string, err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return &rpcCodeError{code: codeNotFound, msg: m + ": not found"}
	}
	var rc *rpcCodeError
	if errors.As(err, &rc) {
		return err
	}
	return &rpcCodeError{code: codeInvalid, msg: fmt.Sprintf("%s: %v", m, err)}
}

func guardrailHandlers(db *store.Store) map[string]handlerFunc {
	return map[string]handlerFunc{
		"guardrail.get": func(_ context.Context, _ *requestContext, raw json.RawMessage) (any, error) {
			const m = "guardrail.get"
			var p guardrailScopeParams
			if err := goalParams(m, raw, &p); err != nil {
				return nil, err
			}
			scope, id, err := p.scope(m)
			if err != nil {
				return nil, err
			}
			if scope == store.GuardrailScopeWorkspace {
				_, err = db.GetWorkspace(id)
			} else {
				_, err = db.GetAgentProfile(id)
			}
			if err != nil {
				return nil, guardrailErr(m, err)
			}
			set, err := db.GetGuardrailSetting(scope, id)
			if err != nil {
				return nil, guardrailErr(m, err)
			}
			out := map[string]any{"setting": set, "detectors": guardrail.AllDetectors, "recommended": guardrail.RecommendedDetectors}
			if scope == store.GuardrailScopeWorkspace {
				ex, err := db.ListGuardrailExceptions(id)
				if err != nil {
					return nil, guardrailErr(m, err)
				}
				out["exceptions"] = ex
			}
			return out, nil
		},
		"guardrail.set": func(_ context.Context, rc *requestContext, raw json.RawMessage) (any, error) {
			const m = "guardrail.set"
			if err := refuseAgent(m, rc); err != nil {
				return nil, err
			}
			var p struct {
				guardrailScopeParams
				Prompts     string   `json:"prompts"`
				ToolResults string   `json:"toolResults"`
				Detectors   []string `json:"detectors"`
				Clear       bool     `json:"clear"`
			}
			if err := goalParams(m, raw, &p); err != nil {
				return nil, err
			}
			scope, id, err := p.scope(m)
			if err != nil {
				return nil, err
			}
			if p.Clear {
				if err := db.ClearGuardrailSetting(scope, id); err != nil {
					return nil, guardrailErr(m, err)
				}
				set, err := db.GetGuardrailSetting(scope, id)
				if err != nil {
					return nil, guardrailErr(m, err)
				}
				return map[string]any{"setting": set}, nil
			}
			cfg := guardrail.Config{Prompts: guardrail.Mode(p.Prompts), ToolResults: guardrail.Mode(p.ToolResults), Detectors: p.Detectors}
			set, err := db.SetGuardrailSetting(scope, id, cfg, inboxActor(rc))
			if err != nil {
				return nil, guardrailErr(m, err)
			}
			return map[string]any{"setting": set}, nil
		},
		"guardrail.hits": func(_ context.Context, _ *requestContext, raw json.RawMessage) (any, error) {
			const m = "guardrail.hits"
			var p struct {
				WorkspaceID int64 `json:"workspaceId"`
				Limit       int   `json:"limit"`
			}
			if err := goalParams(m, raw, &p); err != nil {
				return nil, err
			}
			if p.WorkspaceID <= 0 {
				return nil, &rpcCodeError{code: codeInvalid, msg: m + ": workspaceId is required"}
			}
			if p.Limit <= 0 || p.Limit > guardrailHitRows {
				p.Limit = guardrailHitRows
			}
			hits, err := db.ListGuardrailHits(p.WorkspaceID, p.Limit)
			if err != nil {
				return nil, guardrailErr(m, err)
			}
			return map[string]any{"hits": hits}, nil
		},
		"guardrail.allow": func(_ context.Context, rc *requestContext, raw json.RawMessage) (any, error) {
			const m = "guardrail.allow"
			if err := refuseAgent(m, rc); err != nil {
				return nil, err
			}
			var p struct {
				HitID  int64  `json:"hitId"`
				Reason string `json:"reason"`
			}
			if err := goalParams(m, raw, &p); err != nil {
				return nil, err
			}
			if p.HitID <= 0 {
				return nil, &rpcCodeError{code: codeInvalid, msg: m + ": hitId is required"}
			}
			ex, err := db.AllowGuardrailHit(p.HitID, p.Reason, inboxActor(rc))
			if err != nil {
				return nil, guardrailErr(m, err)
			}
			return map[string]any{"exception": ex}, nil
		},
		"guardrail.revoke": func(_ context.Context, rc *requestContext, raw json.RawMessage) (any, error) {
			const m = "guardrail.revoke"
			if err := refuseAgent(m, rc); err != nil {
				return nil, err
			}
			var p struct {
				ExceptionID int64 `json:"exceptionId"`
			}
			if err := goalParams(m, raw, &p); err != nil {
				return nil, err
			}
			if p.ExceptionID <= 0 {
				return nil, &rpcCodeError{code: codeInvalid, msg: m + ": exceptionId is required"}
			}
			ex, err := db.RevokeGuardrailException(p.ExceptionID, inboxActor(rc))
			if err != nil {
				return nil, guardrailErr(m, err)
			}
			return map[string]any{"exception": ex}, nil
		},
	}
}
