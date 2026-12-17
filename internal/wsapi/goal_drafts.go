package wsapi

// goal_drafts.go -- the Support seat's draft calls (#1585).
//
//	goal.draft  {goalId, channel, target, subject, body} -> {draft, decision}
//	goal.drafts {id, limit?}                             -> {drafts}
//
// goal.draft is the seat's one write: a run of the support:responder profile,
// recorded for the goal, stores a drafted reply on a GitHub issue or
// Discussion, or a drafted docs page, and the draft_approval decision it
// waits on. Nothing is sent: only the Human's answer approves the draft.
// goal.drafts reads a goal's drafts, newest first; any viewer and any agent
// may read them, so the seat can see which questions came back.

import (
	"context"
	"encoding/json"

	"github.com/spacingmind/smind/internal/goal"
	"github.com/spacingmind/smind/internal/store"
)

// goalGetDrafts is how many drafts goal.get returns; goal.drafts reads more.
const goalGetDrafts = 10

func goalDraftHandlers(db *store.Store, poke func()) map[string]handlerFunc {
	return map[string]handlerFunc{
		"goal.draft": func(_ context.Context, rc *requestContext, raw json.RawMessage) (any, error) {
			const m = "goal.draft"
			var p struct {
				GoalID int64 `json:"goalId"`
				goal.NewDraft
			}
			if err := goalParams(m, raw, &p); err != nil {
				return nil, err
			}
			if err := goalNeedID(m, p.GoalID); err != nil {
				return nil, err
			}
			if err := supportRunFor(db, m, rc, p.GoalID); err != nil {
				return nil, err
			}
			out, err := db.SubmitGoalDraft(p.GoalID, p.NewDraft, rc.ident.runID, "support run "+rc.ident.runID)
			if err != nil {
				return nil, goalErr(m, err)
			}
			if poke != nil {
				poke()
			}
			return out, nil
		},
		"goal.drafts": func(_ context.Context, _ *requestContext, raw json.RawMessage) (any, error) {
			const m = "goal.drafts"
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
			rows, err := db.ListGoalDrafts(p.ID, p.Limit)
			if err != nil {
				return nil, goalErr(m, err)
			}
			return map[string]any{"drafts": rows}, nil
		},
	}
}

// supportRunFor refuses a caller that is not a run of the Support seat's
// profile recorded for goalID. It reads the profile and the goal from the
// run's own rows, never from params.
func supportRunFor(db *store.Store, method string, rc *requestContext, goalID int64) error {
	refused := forbidden(method + " is the Support seat's tool: call it from a run of the " + goal.SupportSeat + " profile on a task linked to the goal")
	if rc == nil || !rc.runScoped || rc.ident.runID == "" {
		return refused
	}
	r, err := db.GetRun(rc.ident.runID)
	if err != nil || r.ProfileID == 0 {
		return refused
	}
	prof, err := db.GetAgentProfile(r.ProfileID)
	if err != nil || !goal.IsSupportSeat(prof.Name, prof.Owner) {
		return refused
	}
	g, ok, err := db.GoalForRun(rc.ident.runID)
	if err != nil || !ok || g != goalID {
		return refused
	}
	return nil
}
