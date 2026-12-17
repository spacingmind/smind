package store

import (
	"database/sql"
	"fmt"
	"time"

	"github.com/spacingmind/smind/internal/goal"
)

// Outbound drafts (#1585). SubmitGoalDraft stores a seat's draft for an active
// goal and raises the draft_approval decision it waits on, in one
// transaction. The Human's answer to that decision (AnswerGoalDecision)
// approves or rejects the draft. The daemon never sends a draft.

// GoalDraft is a stored draft.
type GoalDraft struct {
	ID         int64             `json:"id"`
	GoalID     int64             `json:"goalId"`
	DecisionID *int64            `json:"decisionId,omitempty"`
	RunID      string            `json:"runId,omitempty"`
	Channel    goal.DraftChannel `json:"channel"`
	Target     string            `json:"target"`
	Subject    string            `json:"subject"`
	Body       string            `json:"body"`
	State      string            `json:"state"`
	DecidedBy  string            `json:"decidedBy,omitempty"`
	CreatedAt  time.Time         `json:"createdAt"`
	DecidedAt  *time.Time        `json:"decidedAt,omitempty"`
}

// DraftOutcome is what submitting a draft did.
type DraftOutcome struct {
	Draft    GoalDraft    `json:"draft"`
	Decision GoalDecision `json:"decision"`
}

// goalDraftsMax caps one goal's waiting drafts, so a looping seat cannot
// flood the Inbox.
const goalDraftsMax = 20

const goalDraftColumns = `id, goal_id, decision_id, run_id, channel, target, subject, body, state, decided_by, created_at, decided_at`

func scanGoalDraft(r rowScanner) (GoalDraft, error) {
	var (
		d       GoalDraft
		dec     sql.NullInt64
		decided sql.NullTime
	)
	if err := r.Scan(&d.ID, &d.GoalID, &dec, &d.RunID, &d.Channel, &d.Target, &d.Subject, &d.Body, &d.State, &d.DecidedBy, &d.CreatedAt, &decided); err != nil {
		return GoalDraft{}, err
	}
	if dec.Valid {
		v := dec.Int64
		d.DecisionID = &v
	}
	d.CreatedAt = d.CreatedAt.UTC()
	if decided.Valid {
		t := decided.Time.UTC()
		d.DecidedAt = &t
	}
	return d, nil
}

// SubmitGoalDraft checks and stores a draft and raises its draft_approval
// decision. The goal must be active and have fewer than goalDraftsMax drafts
// waiting.
func (s *Store) SubmitGoalDraft(goalID int64, nd goal.NewDraft, runID, raisedBy string) (DraftOutcome, error) {
	nd = nd.Normalize()
	if err := nd.Validate(); err != nil {
		return DraftOutcome{}, err
	}
	tx, err := s.db.Begin()
	if err != nil {
		return DraftOutcome{}, err
	}
	defer tx.Rollback()
	g, err := getGoal(tx, goalID)
	if err != nil {
		return DraftOutcome{}, err
	}
	if g.State != goal.StateActive {
		return DraftOutcome{}, fmt.Errorf("%w: goal %d is %s; drafts are for active goals", goal.ErrInvalid, g.ID, g.State)
	}
	var waiting int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM goal_drafts WHERE goal_id = ? AND state = ?`, g.ID, goal.DraftWaiting).Scan(&waiting); err != nil {
		return DraftOutcome{}, err
	}
	if waiting >= goalDraftsMax {
		return DraftOutcome{}, fmt.Errorf("%w: goal %d already has %d drafts waiting for the Human", goal.ErrInvalid, g.ID, waiting)
	}
	now := time.Now().UTC()
	ins, err := tx.Exec(`INSERT INTO goal_decisions (goal_id, kind, question, raised_by, state, created_at) VALUES (?, ?, ?, ?, ?, ?)`,
		g.ID, string(goal.DecisionDraftApproval), nd.Question(), raisedBy, goal.DecisionOpen, now)
	if err != nil {
		return DraftOutcome{}, fmt.Errorf("raise draft decision: %w", err)
	}
	decID, err := ins.LastInsertId()
	if err != nil {
		return DraftOutcome{}, err
	}
	res, err := tx.Exec(`INSERT INTO goal_drafts (goal_id, decision_id, run_id, channel, target, subject, body, state, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		g.ID, decID, runID, string(nd.Channel), nd.Target, nd.Subject, nd.Body, goal.DraftWaiting, now)
	if err != nil {
		return DraftOutcome{}, fmt.Errorf("submit goal draft: %w", err)
	}
	draftID, err := res.LastInsertId()
	if err != nil {
		return DraftOutcome{}, err
	}
	var out DraftOutcome
	if out.Draft, err = scanGoalDraft(tx.QueryRow(`SELECT `+goalDraftColumns+` FROM goal_drafts WHERE id = ?`, draftID)); err != nil {
		return DraftOutcome{}, err
	}
	if out.Decision, err = getGoalDecision(tx, decID); err != nil {
		return DraftOutcome{}, err
	}
	return out, tx.Commit()
}

// answerGoalDraftTx applies the Human's draft_approval answer to the draft
// that waits on decisionID. A decision no draft waits on (raised by the
// permission path, #1584) changes no draft.
func answerGoalDraftTx(tx *sql.Tx, decisionID int64, option, actor string, now time.Time) error {
	state := goal.DraftRejected
	if option == "approve" {
		state = goal.DraftApproved
	}
	_, err := tx.Exec(`UPDATE goal_drafts SET state = ?, decided_by = ?, decided_at = ? WHERE decision_id = ? AND state = ?`,
		state, actor, now, decisionID, goal.DraftWaiting)
	if err != nil {
		return fmt.Errorf("answer goal draft: %w", err)
	}
	return nil
}

// ListGoalDrafts lists a goal's drafts, newest first, at most limit (0 means
// 20, capped at 200).
func (s *Store) ListGoalDrafts(goalID int64, limit int) ([]GoalDraft, error) {
	if limit <= 0 {
		limit = 20
	}
	if limit > 200 {
		limit = 200
	}
	rows, err := s.db.Query(`SELECT `+goalDraftColumns+` FROM goal_drafts WHERE goal_id = ? ORDER BY id DESC LIMIT ?`, goalID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []GoalDraft{}
	for rows.Next() {
		d, err := scanGoalDraft(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}
