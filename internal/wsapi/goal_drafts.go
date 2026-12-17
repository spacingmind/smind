package wsapi

// goal_drafts.go -- the draft seats' calls: the Support seat (#1585) and
// the Growth seat (#1586).
//
//	goal.draft  {goalId, channel, target, subject, body} -> {draft, decision}
//	goal.drafts {id, limit?}                             -> {drafts}
//
// goal.draft is a draft seat's one write: a run of the pack's own seat
// profile, recorded for the goal, stores a draft on one of the seat's
// channels and the draft_approval decision it waits on. The Support seat
// drafts replies on GitHub issues and Discussions and docs pages; the Growth
// seat drafts release notes, a weekly changelog and broken-links reports.
// Nothing is sent or published: only the Human's answer approves the draft.
// goal.drafts reads a goal's drafts, newest first; any viewer and any agent
// may read them, so the seat can see which questions came back.

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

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
			seat, err := draftSeatRunFor(db, m, rc, p.GoalID)
			if err != nil {
				return nil, err
			}
			if ch := goal.DraftChannel(strings.TrimSpace(string(p.Channel))); !seat.Allows(ch) {
				return nil, &rpcCodeError{code: codeInvalid, msg: fmt.Sprintf("%s: the %s seat drafts on %v only, got %q", m, seat.Pack, seat.Channels, ch)}
			}
			out, err := db.SubmitGoalDraft(p.GoalID, p.NewDraft, rc.ident.runID, seat.Pack+" run "+rc.ident.runID)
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

// draftSeatRunFor returns the draft seat of a caller that is a run of a
// pack's own seat profile recorded for goalID, and refuses any other caller.
// It reads the profile and the goal from the run's own rows, never from
// params.
func draftSeatRunFor(db *store.Store, method string, rc *requestContext, goalID int64) (goal.DraftSeat, error) {
	refused := forbidden(method + " is a draft seat's tool: call it from a run of the " + goal.SupportSeat + " or " + goal.GrowthSeat + " profile on a task linked to the goal")
	if rc == nil || !rc.runScoped || rc.ident.runID == "" {
		return goal.DraftSeat{}, refused
	}
	r, err := db.GetRun(rc.ident.runID)
	if err != nil || r.ProfileID == 0 {
		return goal.DraftSeat{}, refused
	}
	prof, err := db.GetAgentProfile(r.ProfileID)
	if err != nil {
		return goal.DraftSeat{}, refused
	}
	seat, ok := goal.DraftSeatFor(prof.Name, prof.Owner)
	if !ok {
		return goal.DraftSeat{}, refused
	}
	g, ok, err := db.GoalForRun(rc.ident.runID)
	if err != nil || !ok || g != goalID {
		return goal.DraftSeat{}, refused
	}
	return seat, nil
}
