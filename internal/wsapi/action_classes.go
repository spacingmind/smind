package wsapi

import (
	"context"
	"encoding/json"

	"github.com/spacingmind/smind/internal/goal"
	"github.com/spacingmind/smind/internal/store"
)

// Action class and outbound log RPCs (#1583).
//
//	actionClass.list    the Human's class table, the classes, and (with
//	                    tool) the class that tool resolves to now
//	actionClass.set     write one row: a tool, or mcp__<server>__* for a
//	                    whole server (HUMAN-ONLY)
//	actionClass.delete  remove one row (HUMAN-ONLY)
//	goal.outbound       a goal's outbound action log, newest first
//	goal.rules          a goal's standing rules and its held calls (#1588)
//	goal.addRule        add a standing rule (HUMAN-ONLY)
//	goal.deleteRule     remove a standing rule (HUMAN-ONLY)
//
// list, goal.outbound and goal.rules are reads; set, delete, goal.addRule and
// goal.deleteRule are on permpolicy.HumanOnlyRPCs and refuse a run-scoped
// caller, so no agent can lower the class of a tool it wants to call or let
// its own calls run without the Human.

// goalGetOutbound is how many outbound log rows goal.get returns;
// goal.outbound reads more.
const goalGetOutbound = 10

// goalRulesHolds is how many held calls goal.rules returns.
const goalRulesHolds = 20

func actionClassHandlers(db *store.Store) map[string]handlerFunc {
	return map[string]handlerFunc{
		"actionClass.list": func(_ context.Context, _ *requestContext, raw json.RawMessage) (any, error) {
			const m = "actionClass.list"
			var p struct {
				Tool string `json:"tool"`
			}
			if err := goalParams(m, raw, &p); err != nil {
				return nil, err
			}
			rows, err := db.ListActionClasses()
			if err != nil {
				return nil, goalErr(m, err)
			}
			out := map[string]any{"rows": rows, "classes": goal.ActionClasses}
			if p.Tool != "" {
				c, src, err := db.ResolveActionClass(p.Tool)
				if err != nil {
					return nil, goalErr(m, err)
				}
				out["resolved"] = map[string]any{"tool": p.Tool, "class": c, "source": src, "refused": c.RefusedForAgents()}
			}
			return out, nil
		},
		"actionClass.set": func(_ context.Context, rc *requestContext, raw json.RawMessage) (any, error) {
			const m = "actionClass.set"
			if err := refuseAgent(m, rc); err != nil {
				return nil, err
			}
			var p struct {
				Tool  string `json:"tool"`
				Class string `json:"class"`
			}
			if err := goalParams(m, raw, &p); err != nil {
				return nil, err
			}
			c, err := goal.ParseActionClass(p.Class)
			if err != nil {
				return nil, &rpcCodeError{code: codeInvalid, msg: m + ": " + err.Error()}
			}
			if err := store.ValidActionTool(p.Tool); err != nil {
				return nil, &rpcCodeError{code: codeInvalid, msg: m + ": " + err.Error()}
			}
			row, err := db.SetActionClass(p.Tool, c, inboxActor(rc))
			if err != nil {
				return nil, goalErr(m, err)
			}
			return map[string]any{"row": row}, nil
		},
		"actionClass.delete": func(_ context.Context, rc *requestContext, raw json.RawMessage) (any, error) {
			const m = "actionClass.delete"
			if err := refuseAgent(m, rc); err != nil {
				return nil, err
			}
			var p struct {
				Tool string `json:"tool"`
			}
			if err := goalParams(m, raw, &p); err != nil {
				return nil, err
			}
			if p.Tool == "" {
				return nil, &rpcCodeError{code: codeInvalid, msg: m + ": tool is required"}
			}
			ok, err := db.DeleteActionClass(p.Tool)
			if err != nil {
				return nil, goalErr(m, err)
			}
			return map[string]any{"deleted": ok}, nil
		},
		"goal.outbound": func(_ context.Context, _ *requestContext, raw json.RawMessage) (any, error) {
			const m = "goal.outbound"
			var p struct {
				ID    int64 `json:"id"`
				Limit int   `json:"limit"`
			}
			if err := goalParams(m, raw, &p); err != nil {
				return nil, err
			}
			if err := goalNeedID(m, p.ID); err != nil {
				return nil, err
			}
			if _, err := db.GetGoal(p.ID); err != nil {
				return nil, goalErr(m, err)
			}
			rows, err := db.ListOutboundActions(p.ID, p.Limit)
			if err != nil {
				return nil, goalErr(m, err)
			}
			return map[string]any{"outbound": rows}, nil
		},
		"goal.rules": func(_ context.Context, _ *requestContext, raw json.RawMessage) (any, error) {
			const m = "goal.rules"
			var p struct {
				ID int64 `json:"id"`
			}
			if err := goalParams(m, raw, &p); err != nil {
				return nil, err
			}
			if err := goalNeedID(m, p.ID); err != nil {
				return nil, err
			}
			if _, err := db.GetGoal(p.ID); err != nil {
				return nil, goalErr(m, err)
			}
			rules, err := db.ListStandingRules(p.ID)
			if err != nil {
				return nil, goalErr(m, err)
			}
			holds, err := db.ListRuleHolds(p.ID, goalRulesHolds)
			if err != nil {
				return nil, goalErr(m, err)
			}
			return map[string]any{"rules": rules, "holds": holds}, nil
		},
		"goal.addRule": func(_ context.Context, rc *requestContext, raw json.RawMessage) (any, error) {
			const m = "goal.addRule"
			if err := refuseAgent(m, rc); err != nil {
				return nil, err
			}
			var p struct {
				ID   int64                `json:"id"`
				Rule goal.NewStandingRule `json:"rule"`
			}
			if err := goalParams(m, raw, &p); err != nil {
				return nil, err
			}
			if err := goalNeedID(m, p.ID); err != nil {
				return nil, err
			}
			rule, err := db.CreateStandingRule(p.ID, p.Rule, inboxActor(rc))
			if err != nil {
				return nil, goalErr(m, err)
			}
			return map[string]any{"rule": rule}, nil
		},
		"goal.deleteRule": func(_ context.Context, rc *requestContext, raw json.RawMessage) (any, error) {
			const m = "goal.deleteRule"
			if err := refuseAgent(m, rc); err != nil {
				return nil, err
			}
			var p struct {
				ID     int64 `json:"id"`
				RuleID int64 `json:"ruleId"`
			}
			if err := goalParams(m, raw, &p); err != nil {
				return nil, err
			}
			if err := goalNeedID(m, p.ID); err != nil {
				return nil, err
			}
			if p.RuleID <= 0 {
				return nil, &rpcCodeError{code: codeInvalid, msg: m + ": ruleId is required"}
			}
			ok, err := db.DeleteStandingRule(p.ID, p.RuleID)
			if err != nil {
				return nil, goalErr(m, err)
			}
			return map[string]any{"deleted": ok}, nil
		},
	}
}
