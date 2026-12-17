package wsapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/spacingmind/smind/internal/goal"
	"github.com/spacingmind/smind/internal/store"
)

// The goal RPCs (#1572). Goals are the Human's: every write refuses an agent
// caller and is on permpolicy.HumanOnlyRPCs. Agents read goals through
// goal.list and goal.get (both on RunScopedMethods, used by the goal_read MCP
// tool).
//
//	goal.list    {parentId?, roots?, state?}           -> {goals}
//	goal.get     {id}                                  -> {goal, children}
//	goal.create  {parentId?, goal:{title,...}}          -> {goal}     HUMAN-ONLY
//	goal.edit    {id, edit:{title?,...}}                -> {goal}     HUMAN-ONLY
//	goal.setState {id, state}                           -> {goal, stopped} HUMAN-ONLY
//	goal.export  {id?}                                  -> {yaml, count}
//	goal.import  {yaml, parentId?}                      -> {goals}    HUMAN-ONLY
//	goal.linkTask   {goalId, taskId}                    -> {link}     HUMAN-ONLY
//	goal.unlinkTask {taskId}                            -> {removed}  HUMAN-ONLY
//	goal.prices     {}                                  -> {prices}
//	goal.setPrices  {prices:[{model, inputPerMTok,...}]} -> {prices}   HUMAN-ONLY
//
// goal.setState covers activate, pause, resume (paused -> active), met,
// missed and stop; stopping a goal stops its unfinished descendants too.
// goal.import creates every goal as a draft, whatever the file says.
//
// Spend (#1574): goal.get returns the goal's ledger ("spend") and its linked
// tasks ("links"). A run on a linked task, or on any task under it, is
// recorded for the goal when it starts; goal.setPrices sets the table that
// estimates runs whose provider reported no cost.

// goalGetPasses is how many of the goal runner's newest passes (#1580)
// goal.get returns; goal.passes reads more.
const goalGetPasses = 10

// goalWriteMethods are the human-only goal RPCs.
var goalWriteMethods = []string{"goal.create", "goal.edit", "goal.import", "goal.setState", "goal.linkTask", "goal.unlinkTask", "goal.setPrices"}

func goalErr(method string, err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, store.ErrGoalNotFound), errors.Is(err, store.ErrGoalTaskNotFound):
		return &rpcCodeError{code: codeNotFound, msg: method + ": " + err.Error(), err: err}
	case errors.Is(err, goal.ErrInvalid):
		return &rpcCodeError{code: codeInvalid, msg: method + ": " + err.Error(), err: err}
	}
	return fmt.Errorf("%s: %w", method, err)
}

func goalParams(method string, raw json.RawMessage, v any) error {
	if len(raw) == 0 {
		raw = json.RawMessage("{}")
	}
	if err := json.Unmarshal(raw, v); err != nil {
		return &rpcCodeError{code: codeInvalid, msg: method + ": invalid params: " + err.Error()}
	}
	return nil
}

func goalNeedID(method string, id int64) error {
	if id <= 0 {
		return &rpcCodeError{code: codeInvalid, msg: method + ": id is required"}
	}
	return nil
}

func goalHandlers(db *store.Store) map[string]handlerFunc {
	return map[string]handlerFunc{
		"goal.list": func(_ context.Context, _ *requestContext, raw json.RawMessage) (any, error) {
			const m = "goal.list"
			var p struct {
				ParentID *int64     `json:"parentId"`
				Roots    bool       `json:"roots"`
				State    goal.State `json:"state"`
			}
			if err := goalParams(m, raw, &p); err != nil {
				return nil, err
			}
			gs, err := db.ListGoals(store.GoalFilter{ParentID: p.ParentID, RootsOnly: p.Roots, State: p.State})
			if err != nil {
				return nil, goalErr(m, err)
			}
			return map[string]any{"goals": nonNilGoals(gs)}, nil
		},
		"goal.get": func(_ context.Context, _ *requestContext, raw json.RawMessage) (any, error) {
			const m = "goal.get"
			var p struct {
				ID int64 `json:"id"`
			}
			if err := goalParams(m, raw, &p); err != nil {
				return nil, err
			}
			if err := goalNeedID(m, p.ID); err != nil {
				return nil, err
			}
			g, err := db.GetGoal(p.ID)
			if err != nil {
				return nil, goalErr(m, err)
			}
			kids, err := db.ListGoals(store.GoalFilter{ParentID: &g.ID})
			if err != nil {
				return nil, goalErr(m, err)
			}
			decs, err := db.ListGoalDecisions(g.ID)
			if err != nil {
				return nil, goalErr(m, err)
			}
			if decs == nil {
				decs = []store.GoalDecision{}
			}
			changes, err := db.ListGoalAutonomyChanges(g.ID)
			if err != nil {
				return nil, goalErr(m, err)
			}
			spend, err := db.GoalLedger(g.ID)
			if err != nil {
				return nil, goalErr(m, err)
			}
			links, err := db.ListGoalTaskLinks(g.ID)
			if err != nil {
				return nil, goalErr(m, err)
			}
			plans, err := db.ListGoalPlans(g.ID)
			if err != nil {
				return nil, goalErr(m, err)
			}
			planItems, err := db.ListGoalPlanItems(g.ID)
			if err != nil {
				return nil, goalErr(m, err)
			}
			passes, err := db.ListGoalPasses(g.ID, goalGetPasses)
			if err != nil {
				return nil, goalErr(m, err)
			}
			outbound, err := db.ListOutboundActions(g.ID, goalGetOutbound)
			if err != nil {
				return nil, goalErr(m, err)
			}
			drafts, err := db.ListGoalDrafts(g.ID, goalGetDrafts)
			if err != nil {
				return nil, goalErr(m, err)
			}
			return map[string]any{"goal": g, "children": nonNilGoals(kids), "decisions": decs, "autonomyChanges": changes, "spend": spend, "links": links, "plans": plans, "planItems": planItems, "passes": passes, "outbound": outbound, "drafts": drafts}, nil
		},
		"goal.create": func(_ context.Context, rc *requestContext, raw json.RawMessage) (any, error) {
			const m = "goal.create"
			if err := refuseAgent(m, rc); err != nil {
				return nil, err
			}
			var p struct {
				ParentID *int64      `json:"parentId"`
				Goal     goal.Fields `json:"goal"`
			}
			if err := goalParams(m, raw, &p); err != nil {
				return nil, err
			}
			g, err := db.CreateGoal(p.ParentID, p.Goal)
			if err != nil {
				return nil, goalErr(m, err)
			}
			return map[string]any{"goal": g}, nil
		},
		"goal.edit": func(_ context.Context, rc *requestContext, raw json.RawMessage) (any, error) {
			const m = "goal.edit"
			if err := refuseAgent(m, rc); err != nil {
				return nil, err
			}
			var p struct {
				ID   int64     `json:"id"`
				Edit goal.Edit `json:"edit"`
			}
			if err := goalParams(m, raw, &p); err != nil {
				return nil, err
			}
			if err := goalNeedID(m, p.ID); err != nil {
				return nil, err
			}
			g, err := db.EditGoalAs(p.ID, p.Edit, inboxActor(rc))
			if err != nil {
				return nil, goalErr(m, err)
			}
			return map[string]any{"goal": g}, nil
		},
		"goal.setState": func(_ context.Context, rc *requestContext, raw json.RawMessage) (any, error) {
			const m = "goal.setState"
			if err := refuseAgent(m, rc); err != nil {
				return nil, err
			}
			var p struct {
				ID    int64      `json:"id"`
				State goal.State `json:"state"`
			}
			if err := goalParams(m, raw, &p); err != nil {
				return nil, err
			}
			if err := goalNeedID(m, p.ID); err != nil {
				return nil, err
			}
			g, stopped, err := db.SetGoalState(p.ID, p.State)
			if err != nil {
				return nil, goalErr(m, err)
			}
			return map[string]any{"goal": g, "stopped": nonNilGoals(stopped)}, nil
		},
		"goal.export": func(_ context.Context, rc *requestContext, raw json.RawMessage) (any, error) {
			const m = "goal.export"
			if err := refuseAgent(m, rc); err != nil {
				return nil, err
			}
			var p struct {
				ID int64 `json:"id"`
			}
			if err := goalParams(m, raw, &p); err != nil {
				return nil, err
			}
			var (
				all   []goal.Goal
				roots []int64
			)
			if p.ID > 0 {
				g, err := db.GetGoal(p.ID)
				if err != nil {
					return nil, goalErr(m, err)
				}
				desc, err := db.GoalDescendants(p.ID)
				if err != nil {
					return nil, goalErr(m, err)
				}
				all, roots = append([]goal.Goal{g}, desc...), []int64{g.ID}
			} else {
				var err error
				if all, err = db.ListGoals(store.GoalFilter{}); err != nil {
					return nil, goalErr(m, err)
				}
				for _, g := range all {
					if g.ParentID == nil {
						roots = append(roots, g.ID)
					}
				}
			}
			out, err := goal.Marshal(goal.Tree(all, roots))
			if err != nil {
				return nil, goalErr(m, err)
			}
			return map[string]any{"yaml": string(out), "count": len(all)}, nil
		},
		"goal.import": func(_ context.Context, rc *requestContext, raw json.RawMessage) (any, error) {
			const m = "goal.import"
			if err := refuseAgent(m, rc); err != nil {
				return nil, err
			}
			var p struct {
				YAML     string `json:"yaml"`
				ParentID *int64 `json:"parentId"`
			}
			if err := goalParams(m, raw, &p); err != nil {
				return nil, err
			}
			parsed, err := goal.Parse([]byte(p.YAML))
			if err != nil {
				return nil, goalErr(m, err)
			}
			gs, err := db.ImportGoals(p.ParentID, parsed)
			if err != nil {
				return nil, goalErr(m, err)
			}
			return map[string]any{"goals": nonNilGoals(gs)}, nil
		},
		"goal.linkTask": func(_ context.Context, rc *requestContext, raw json.RawMessage) (any, error) {
			const m = "goal.linkTask"
			if err := refuseAgent(m, rc); err != nil {
				return nil, err
			}
			var p struct {
				GoalID int64 `json:"goalId"`
				TaskID int64 `json:"taskId"`
			}
			if err := goalParams(m, raw, &p); err != nil {
				return nil, err
			}
			if p.GoalID <= 0 || p.TaskID <= 0 {
				return nil, &rpcCodeError{code: codeInvalid, msg: m + ": goalId and taskId are required"}
			}
			l, err := db.LinkGoalTask(p.GoalID, p.TaskID, inboxActor(rc))
			if err != nil {
				return nil, goalErr(m, err)
			}
			return map[string]any{"link": l}, nil
		},
		"goal.unlinkTask": func(_ context.Context, rc *requestContext, raw json.RawMessage) (any, error) {
			const m = "goal.unlinkTask"
			if err := refuseAgent(m, rc); err != nil {
				return nil, err
			}
			var p struct {
				TaskID int64 `json:"taskId"`
			}
			if err := goalParams(m, raw, &p); err != nil {
				return nil, err
			}
			if p.TaskID <= 0 {
				return nil, &rpcCodeError{code: codeInvalid, msg: m + ": taskId is required"}
			}
			removed, err := db.UnlinkGoalTask(p.TaskID)
			if err != nil {
				return nil, goalErr(m, err)
			}
			return map[string]any{"removed": removed}, nil
		},
		"goal.prices": func(_ context.Context, _ *requestContext, _ json.RawMessage) (any, error) {
			ps, err := db.GoalPrices()
			if err != nil {
				return nil, goalErr("goal.prices", err)
			}
			if ps == nil {
				ps = []goal.Price{}
			}
			return map[string]any{"prices": ps}, nil
		},
		"goal.setPrices": func(_ context.Context, rc *requestContext, raw json.RawMessage) (any, error) {
			const m = "goal.setPrices"
			if err := refuseAgent(m, rc); err != nil {
				return nil, err
			}
			var p struct {
				Prices []goal.Price `json:"prices"`
			}
			if err := goalParams(m, raw, &p); err != nil {
				return nil, err
			}
			ps, err := db.SetGoalPrices(p.Prices)
			if err != nil {
				return nil, goalErr(m, err)
			}
			return map[string]any{"prices": ps}, nil
		},
	}
}

func nonNilGoals(gs []goal.Goal) []goal.Goal {
	if gs == nil {
		return []goal.Goal{}
	}
	return gs
}
