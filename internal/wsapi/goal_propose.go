package wsapi

// goal_propose.go -- the Chief of Staff seat's two goal calls (#1589).
//
//	goal.digests {days?}                                   -> {digests}
//	goal.propose {goalId, kind, question, budgetUsd?}      -> {decision}
//
// goal.digests reads the stored daily digests (#1582), newest last; any
// viewer and any agent may read them. goal.propose is the seat's one write:
// a run of the chief-of-staff profile raises a priority or quota decision on
// a goal, which waits in the Inbox for the Human. A quota decision carries a
// proposed budget, and only the Human's answer sets it. Every other goal write
// stays Human-only, so the seat cannot create, activate or edit a goal,
// change a budget or grant anything.

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"time"

	"github.com/spacingmind/smind/internal/goal"
	"github.com/spacingmind/smind/internal/store"
)

// goalDigestDaysMax caps goal.digests' window: digests are kept for 7 days.
const goalDigestDaysMax = 7

func goalSeatHandlers(db *store.Store, poke func()) map[string]handlerFunc {
	return map[string]handlerFunc{
		"goal.digests": func(_ context.Context, _ *requestContext, raw json.RawMessage) (any, error) {
			const m = "goal.digests"
			var p struct {
				Days int `json:"days"`
			}
			if err := goalParams(m, raw, &p); err != nil {
				return nil, err
			}
			if p.Days <= 0 || p.Days > goalDigestDaysMax {
				p.Days = goalDigestDaysMax
			}
			rows, err := db.ListGoalDigestsSince(time.Now().AddDate(0, 0, -p.Days))
			if err != nil {
				return nil, goalErr(m, err)
			}
			if rows == nil {
				rows = []store.GoalDigest{}
			}
			return map[string]any{"digests": rows}, nil
		},
		"goal.propose": func(_ context.Context, rc *requestContext, raw json.RawMessage) (any, error) {
			const m = "goal.propose"
			var p struct {
				GoalID    int64             `json:"goalId"`
				Kind      goal.DecisionKind `json:"kind"`
				Question  string            `json:"question"`
				BudgetUSD *float64          `json:"budgetUsd"`
			}
			if err := goalParams(m, raw, &p); err != nil {
				return nil, err
			}
			if err := goalNeedID(m, p.GoalID); err != nil {
				return nil, err
			}
			if err := chiefOfStaffRun(db, m, rc); err != nil {
				return nil, err
			}
			if !slices.Contains(goal.ProposalKinds, p.Kind) {
				return nil, &rpcCodeError{code: codeInvalid, msg: fmt.Sprintf("%s: kind must be priority or quota, got %q", m, p.Kind)}
			}
			d, err := db.RaiseGoalDecision(p.GoalID, goal.NewDecision{Kind: p.Kind, Question: p.Question, BudgetUSD: p.BudgetUSD}, "chief of staff run "+rc.ident.runID)
			if err != nil {
				return nil, goalErr(m, err)
			}
			if poke != nil {
				poke()
			}
			return map[string]any{"decision": d}, nil
		},
	}
}

// chiefOfStaffRun refuses a caller that is not a run of the chief-of-staff
// profile. It reads the profile from the run's own row, never from params.
func chiefOfStaffRun(db *store.Store, method string, rc *requestContext) error {
	refused := forbidden(method + " is the Chief of Staff seat's tool: call it from a run of the " + goal.ChiefOfStaffSeat + " profile")
	if rc == nil || !rc.runScoped || rc.ident.runID == "" {
		return refused
	}
	r, err := db.GetRun(rc.ident.runID)
	if err != nil || r.ProfileID == 0 {
		return refused
	}
	prof, err := db.GetAgentProfile(r.ProfileID)
	if err != nil || prof.Name != goal.ChiefOfStaffSeat {
		return refused
	}
	return nil
}
