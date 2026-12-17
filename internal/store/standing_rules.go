package store

import (
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/spacingmind/smind/internal/goal"
)

// Standing rules (#1588). The Human sets a rule on a goal; the permission
// path matches a call above the goal's grant against it (MatchStandingRule)
// and holds the call (HoldRuleAction), which raises a cancel_window decision.
// The Human's answer to that decision cancels the call or lets it run now;
// otherwise the permission path lets it run when the window ends
// (FinishRuleHold). Whichever comes first wins: a hold leaves waiting once.

// ErrStandingRuleNotFound is returned for a rule id that does not exist.
var ErrStandingRuleNotFound = errors.New("standing rule not found")

// StandingRule is one stored rule.
type StandingRule struct {
	ID                  int64            `json:"id"`
	GoalID              int64            `json:"goalId"`
	Connection          string           `json:"connection"`
	Class               goal.ActionClass `json:"class"`
	DailyCap            int              `json:"dailyCap"`
	CancelWindowSeconds int              `json:"cancelWindowSeconds"`
	CreatedBy           string           `json:"createdBy,omitempty"`
	CreatedAt           time.Time        `json:"createdAt"`
	// UsedToday counts today's (UTC) held calls that ran or still wait.
	UsedToday int `json:"usedToday"`
}

// CancelWindow is the rule's window as a duration.
func (r StandingRule) CancelWindow() time.Duration {
	return time.Duration(r.CancelWindowSeconds) * time.Second
}

// RuleHold is one call a rule held.
type RuleHold struct {
	ID         int64      `json:"id"`
	GoalID     int64      `json:"goalId"`
	RuleID     int64      `json:"ruleId"`
	DecisionID *int64     `json:"decisionId,omitempty"`
	RunID      string     `json:"runId,omitempty"`
	Tool       string     `json:"tool"`
	State      string     `json:"state"`
	RunAfter   time.Time  `json:"runAfter"`
	DecidedBy  string     `json:"decidedBy,omitempty"`
	CreatedAt  time.Time  `json:"createdAt"`
	DecidedAt  *time.Time `json:"decidedAt,omitempty"`
}

const standingRuleColumns = `id, goal_id, connection, class, daily_cap, cancel_window_s, created_by, created_at`

func scanStandingRule(r rowScanner) (StandingRule, error) {
	var (
		sr    StandingRule
		class string
	)
	if err := r.Scan(&sr.ID, &sr.GoalID, &sr.Connection, &class, &sr.DailyCap, &sr.CancelWindowSeconds, &sr.CreatedBy, &sr.CreatedAt); err != nil {
		return StandingRule{}, err
	}
	sr.Class = goal.ActionClass(class)
	sr.CreatedAt = sr.CreatedAt.UTC()
	return sr, nil
}

const ruleHoldColumns = `id, goal_id, rule_id, decision_id, run_id, tool, state, run_after, decided_by, created_at, decided_at`

func scanRuleHold(r rowScanner) (RuleHold, error) {
	var (
		h       RuleHold
		dec     sql.NullInt64
		decided sql.NullTime
	)
	if err := r.Scan(&h.ID, &h.GoalID, &h.RuleID, &dec, &h.RunID, &h.Tool, &h.State, &h.RunAfter, &h.DecidedBy, &h.CreatedAt, &decided); err != nil {
		return RuleHold{}, err
	}
	if dec.Valid {
		v := dec.Int64
		h.DecisionID = &v
	}
	h.RunAfter = h.RunAfter.UTC()
	h.CreatedAt = h.CreatedAt.UTC()
	if decided.Valid {
		t := decided.Time.UTC()
		h.DecidedAt = &t
	}
	return h, nil
}

// utcDayStart is the start of t's UTC day.
func utcDayStart(t time.Time) time.Time {
	t = t.UTC()
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
}

func ruleUsedToday(q goalQuerier, ruleID int64, now time.Time) (int, error) {
	var n int
	err := q.QueryRow(`SELECT COUNT(*) FROM goal_rule_holds WHERE rule_id = ? AND state IN (?, ?) AND created_at >= ?`,
		ruleID, goal.HoldWaiting, goal.HoldRan, utcDayStart(now)).Scan(&n)
	return n, err
}

// CreateStandingRule stores a rule on a goal that is not finished. A goal has
// at most one rule per connection and class.
func (s *Store) CreateStandingRule(goalID int64, nr goal.NewStandingRule, actor string) (StandingRule, error) {
	if err := nr.Validate(); err != nil {
		return StandingRule{}, err
	}
	g, err := s.GetGoal(goalID)
	if err != nil {
		return StandingRule{}, err
	}
	if g.State.Terminal() {
		return StandingRule{}, fmt.Errorf("%w: goal %d is %s, which is final", goal.ErrInvalid, goalID, g.State)
	}
	res, err := s.db.Exec(`INSERT INTO goal_standing_rules (goal_id, connection, class, daily_cap, cancel_window_s, created_by, created_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		goalID, nr.Connection, string(nr.Class), nr.DailyCap, nr.CancelWindowSeconds, actor, time.Now().UTC())
	if err != nil {
		if isUniqueViolation(err) {
			return StandingRule{}, fmt.Errorf("%w: goal %d already has a %s rule for %s", goal.ErrInvalid, goalID, nr.Class, nr.Connection)
		}
		return StandingRule{}, fmt.Errorf("create standing rule: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return StandingRule{}, err
	}
	return s.GetStandingRule(id)
}

// GetStandingRule reads one rule, with today's use.
func (s *Store) GetStandingRule(id int64) (StandingRule, error) {
	r, err := scanStandingRule(s.db.QueryRow(`SELECT `+standingRuleColumns+` FROM goal_standing_rules WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return StandingRule{}, fmt.Errorf("%w: %d", ErrStandingRuleNotFound, id)
	}
	if err != nil {
		return StandingRule{}, err
	}
	r.UsedToday, err = ruleUsedToday(s.db, r.ID, time.Now())
	return r, err
}

// ListStandingRules lists a goal's rules, oldest first, with today's use.
func (s *Store) ListStandingRules(goalID int64) ([]StandingRule, error) {
	rows, err := s.db.Query(`SELECT `+standingRuleColumns+` FROM goal_standing_rules WHERE goal_id = ? ORDER BY id`, goalID)
	if err != nil {
		return nil, err
	}
	out := []StandingRule{}
	for rows.Next() {
		r, err := scanStandingRule(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		out = append(out, r)
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	now := time.Now()
	for i := range out {
		if out[i].UsedToday, err = ruleUsedToday(s.db, out[i].ID, now); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// DeleteStandingRule removes one rule of a goal. Calls it already holds keep
// their window.
func (s *Store) DeleteStandingRule(goalID, id int64) (bool, error) {
	res, err := s.db.Exec(`DELETE FROM goal_standing_rules WHERE id = ? AND goal_id = ?`, id, goalID)
	if err != nil {
		return false, fmt.Errorf("delete standing rule: %w", err)
	}
	n, err := res.RowsAffected()
	return n == 1, err
}

// MatchStandingRule finds the goal's rule for exactly this connection and
// class. Money and legal calls never match.
func (s *Store) MatchStandingRule(goalID int64, connection string, class goal.ActionClass) (StandingRule, bool, error) {
	if connection == "" || class.RefusedForAgents() {
		return StandingRule{}, false, nil
	}
	r, err := scanStandingRule(s.db.QueryRow(`SELECT `+standingRuleColumns+` FROM goal_standing_rules WHERE goal_id = ? AND connection = ? AND class = ?`,
		goalID, connection, string(class)))
	if errors.Is(err, sql.ErrNoRows) {
		return StandingRule{}, false, nil
	}
	if err != nil {
		return StandingRule{}, false, err
	}
	return r, true, nil
}

// HoldRuleAction holds one call under a rule: it raises the call's
// cancel_window decision and stores the hold, in one transaction. capped
// reports that the rule's daily cap is reached; then nothing is stored and
// the call becomes a draft as before.
func (s *Store) HoldRuleAction(rule StandingRule, runID, tool string) (hold RuleHold, capped bool, err error) {
	tx, err := s.db.Begin()
	if err != nil {
		return RuleHold{}, false, err
	}
	defer tx.Rollback()
	g, err := getGoal(tx, rule.GoalID)
	if err != nil {
		return RuleHold{}, false, err
	}
	if g.State.Terminal() {
		return RuleHold{}, false, fmt.Errorf("%w: goal %d is %s, which is final", goal.ErrInvalid, g.ID, g.State)
	}
	now := time.Now().UTC()
	used, err := ruleUsedToday(tx, rule.ID, now)
	if err != nil {
		return RuleHold{}, false, err
	}
	if used >= rule.DailyCap {
		return RuleHold{}, true, nil
	}
	runAfter := now.Add(rule.CancelWindow())
	ins, err := tx.Exec(`INSERT INTO goal_decisions (goal_id, kind, question, raised_by, state, created_at) VALUES (?, ?, ?, ?, ?, ?)`,
		g.ID, string(goal.DecisionCancelWindow), goal.CancelWindowQuestion(g.Title, tool, rule.Class, runAfter), "daemon", goal.DecisionOpen, now)
	if err != nil {
		return RuleHold{}, false, fmt.Errorf("raise cancel window decision: %w", err)
	}
	decID, err := ins.LastInsertId()
	if err != nil {
		return RuleHold{}, false, err
	}
	res, err := tx.Exec(`INSERT INTO goal_rule_holds (goal_id, rule_id, decision_id, run_id, tool, state, run_after, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		g.ID, rule.ID, decID, runID, tool, goal.HoldWaiting, runAfter, now)
	if err != nil {
		return RuleHold{}, false, fmt.Errorf("hold rule action: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return RuleHold{}, false, err
	}
	if hold, err = getRuleHold(tx, id); err != nil {
		return RuleHold{}, false, err
	}
	return hold, false, tx.Commit()
}

func getRuleHold(q goalQuerier, id int64) (RuleHold, error) {
	h, err := scanRuleHold(q.QueryRow(`SELECT `+ruleHoldColumns+` FROM goal_rule_holds WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return RuleHold{}, fmt.Errorf("%w: rule hold %d", goal.ErrInvalid, id)
	}
	return h, err
}

// GetRuleHold reads one hold.
func (s *Store) GetRuleHold(id int64) (RuleHold, error) { return getRuleHold(s.db, id) }

// FinishRuleHold ends a waiting hold as ran or cancelled and answers its
// decision (let_run or cancel) as actor, in one transaction. A hold that has
// already left waiting is returned as it is: the first answer wins.
func (s *Store) FinishRuleHold(id int64, state, actor string) (RuleHold, error) {
	option := "let_run"
	switch state {
	case goal.HoldRan:
	case goal.HoldCancelled:
		option = "cancel"
	default:
		return RuleHold{}, fmt.Errorf("%w: rule hold state %q", goal.ErrInvalid, state)
	}
	tx, err := s.db.Begin()
	if err != nil {
		return RuleHold{}, err
	}
	defer tx.Rollback()
	now := time.Now().UTC()
	res, err := tx.Exec(`UPDATE goal_rule_holds SET state = ?, decided_by = ?, decided_at = ? WHERE id = ? AND state = ?`,
		state, actor, now, id, goal.HoldWaiting)
	if err != nil {
		return RuleHold{}, fmt.Errorf("finish rule hold: %w", err)
	}
	h, err := getRuleHold(tx, id)
	if err != nil {
		return RuleHold{}, err
	}
	if n, _ := res.RowsAffected(); n == 1 && h.DecisionID != nil {
		if _, err := tx.Exec(`UPDATE goal_decisions SET state = ?, answer = ?, answered_by = ?, answered_at = ? WHERE id = ? AND state = ?`,
			goal.DecisionAnswered, option, actor, now, *h.DecisionID, goal.DecisionOpen); err != nil {
			return RuleHold{}, fmt.Errorf("answer cancel window decision: %w", err)
		}
	}
	return h, tx.Commit()
}

// answerRuleHoldTx applies the Human's cancel_window answer to the hold that
// waits on decisionID: cancel cancels the call, let_run runs it now.
func answerRuleHoldTx(tx *sql.Tx, decisionID int64, option, actor string, now time.Time) error {
	state := goal.HoldCancelled
	if option == "let_run" {
		state = goal.HoldRan
	}
	_, err := tx.Exec(`UPDATE goal_rule_holds SET state = ?, decided_by = ?, decided_at = ? WHERE decision_id = ? AND state = ?`,
		state, actor, now, decisionID, goal.HoldWaiting)
	if err != nil {
		return fmt.Errorf("answer rule hold: %w", err)
	}
	return nil
}

// ListRuleHolds lists a goal's held calls, newest first, at most limit (0
// means 20, capped at 200).
func (s *Store) ListRuleHolds(goalID int64, limit int) ([]RuleHold, error) {
	if limit <= 0 {
		limit = 20
	}
	if limit > 200 {
		limit = 200
	}
	rows, err := s.db.Query(`SELECT `+ruleHoldColumns+` FROM goal_rule_holds WHERE goal_id = ? ORDER BY id DESC LIMIT ?`, goalID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []RuleHold{}
	for rows.Next() {
		h, err := scanRuleHold(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, h)
	}
	return out, rows.Err()
}
