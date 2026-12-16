package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/spacingmind/smind/internal/goal"
)

// Goals (#1572). The rules (fields, limits, state moves) are internal/goal's;
// this file keeps the rows and the rules that need the tree: a child sits
// under a parent that is not finished, a child is never active or paused
// under a stopped parent, and stopping a goal stops its unfinished
// descendants in the same transaction.

// ErrGoalNotFound is returned for a goal id that does not exist.
var ErrGoalNotFound = errors.New("goal not found")

const goalColumns = `id, parent_id, title, pack, criteria, deadline, budget_usd, autonomy, state, connections, weight, created_at, updated_at`

func scanGoal(r rowScanner) (goal.Goal, error) {
	var (
		g        goal.Goal
		parent   sql.NullInt64
		deadline sql.NullTime
		budget   sql.NullFloat64
		autonomy string
		state    string
		conns    string
		weight   sql.NullInt64
	)
	if err := r.Scan(&g.ID, &parent, &g.Title, &g.Pack, &g.Criteria, &deadline, &budget, &autonomy, &state, &conns, &weight, &g.CreatedAt, &g.UpdatedAt); err != nil {
		return goal.Goal{}, err
	}
	if parent.Valid {
		p := parent.Int64
		g.ParentID = &p
	}
	if deadline.Valid {
		d := deadline.Time.UTC()
		g.Deadline = &d
	}
	if budget.Valid {
		b := budget.Float64
		g.BudgetUSD = &b
	}
	if weight.Valid {
		w := int(weight.Int64)
		g.Weight = &w
	}
	g.Autonomy = goal.Autonomy(autonomy)
	g.State = goal.State(state)
	if conns != "" {
		if err := json.Unmarshal([]byte(conns), &g.Connections); err != nil {
			return goal.Goal{}, fmt.Errorf("goal %d connections: %w", g.ID, err)
		}
	}
	g.CreatedAt = g.CreatedAt.UTC()
	g.UpdatedAt = g.UpdatedAt.UTC()
	return g, nil
}

type goalQuerier interface {
	QueryRow(query string, args ...any) *sql.Row
}

func getGoal(q goalQuerier, id int64) (goal.Goal, error) {
	g, err := scanGoal(q.QueryRow(`SELECT `+goalColumns+` FROM goals WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return goal.Goal{}, fmt.Errorf("%w: %d", ErrGoalNotFound, id)
	}
	return g, err
}

// GetGoal returns one goal.
func (s *Store) GetGoal(id int64) (goal.Goal, error) { return getGoal(s.db, id) }

// GoalFilter narrows ListGoals. Zero values mean no filter; RootsOnly lists
// goals with no parent, and ParentID lists the direct children of one goal.
type GoalFilter struct {
	ParentID  *int64
	RootsOnly bool
	State     goal.State
}

// ListGoals returns goals in id order.
func (s *Store) ListGoals(f GoalFilter) ([]goal.Goal, error) {
	var (
		where []string
		args  []any
	)
	switch {
	case f.ParentID != nil:
		where, args = append(where, "parent_id = ?"), append(args, *f.ParentID)
	case f.RootsOnly:
		where = append(where, "parent_id IS NULL")
	}
	if f.State != "" {
		where, args = append(where, "state = ?"), append(args, string(f.State))
	}
	q := `SELECT ` + goalColumns + ` FROM goals`
	if len(where) > 0 {
		q += ` WHERE ` + strings.Join(where, " AND ")
	}
	rows, err := s.db.Query(q+` ORDER BY id`, args...)
	if err != nil {
		return nil, fmt.Errorf("list goals: %w", err)
	}
	defer rows.Close()
	var out []goal.Goal
	for rows.Next() {
		g, err := scanGoal(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, g)
	}
	return out, rows.Err()
}

// GoalDescendants returns every goal below id, parents before children.
func (s *Store) GoalDescendants(id int64) ([]goal.Goal, error) {
	return goalDescendants(s.db, id)
}

type goalLister interface {
	Query(query string, args ...any) (*sql.Rows, error)
}

func goalDescendants(q goalLister, id int64) ([]goal.Goal, error) {
	rows, err := q.Query(`WITH RECURSIVE sub(id, depth) AS (
			SELECT id, 1 FROM goals WHERE parent_id = ?
			UNION ALL
			SELECT g.id, sub.depth + 1 FROM goals g JOIN sub ON g.parent_id = sub.id WHERE sub.depth < ?
		)
		SELECT `+prefixColumns("g", goalColumns)+` FROM goals g JOIN sub ON sub.id = g.id ORDER BY sub.depth, g.id`, id, goal.MaxDepth+1)
	if err != nil {
		return nil, fmt.Errorf("goal descendants: %w", err)
	}
	defer rows.Close()
	var out []goal.Goal
	for rows.Next() {
		g, err := scanGoal(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, g)
	}
	return out, rows.Err()
}

func prefixColumns(alias, cols string) string {
	parts := strings.Split(cols, ", ")
	for i, p := range parts {
		parts[i] = alias + "." + p
	}
	return strings.Join(parts, ", ")
}

// goalDepth counts the goals above id (a root is 0).
func goalDepth(q goalQuerier, id int64) (int, error) {
	depth := 0
	for cur := id; ; depth++ {
		var parent sql.NullInt64
		if err := q.QueryRow(`SELECT parent_id FROM goals WHERE id = ?`, cur).Scan(&parent); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return 0, fmt.Errorf("%w: %d", ErrGoalNotFound, cur)
			}
			return 0, err
		}
		if !parent.Valid || depth > goal.MaxDepth {
			return depth, nil
		}
		cur = parent.Int64
	}
}

type goalExecer interface {
	goalQuerier
	Exec(query string, args ...any) (sql.Result, error)
}

func insertGoal(x goalExecer, parentID *int64, f goal.Fields, now time.Time) (int64, error) {
	f = f.Normalize()
	if err := f.Validate(); err != nil {
		return 0, err
	}
	if parentID != nil {
		parent, err := getGoal(x, *parentID)
		if err != nil {
			return 0, err
		}
		if parent.State.Terminal() {
			return 0, fmt.Errorf("%w: parent goal %d is %s, so it takes no new goals", goal.ErrInvalid, parent.ID, parent.State)
		}
		depth, err := goalDepth(x, parent.ID)
		if err != nil {
			return 0, err
		}
		if depth+1 > goal.MaxDepth {
			return 0, fmt.Errorf("%w: goals nest at most %d levels deep", goal.ErrInvalid, goal.MaxDepth)
		}
	}
	conns, err := json.Marshal(goalNonNil(f.Connections))
	if err != nil {
		return 0, err
	}
	res, err := x.Exec(`INSERT INTO goals (parent_id, title, pack, criteria, deadline, budget_usd, autonomy, state, connections, weight, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		goalNullInt(parentID), f.Title, f.Pack, f.Criteria, goalNullTime(f.Deadline), goalNullFloat(f.BudgetUSD), string(f.Autonomy), string(goal.StateDraft), string(conns), goalNullWeight(f.Weight), now, now)
	if err != nil {
		return 0, fmt.Errorf("create goal: %w", err)
	}
	return res.LastInsertId()
}

func goalNonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

func goalNullInt(p *int64) any {
	if p == nil {
		return nil
	}
	return *p
}

func goalNullTime(p *time.Time) any {
	if p == nil {
		return nil
	}
	return p.UTC()
}

func goalNullWeight(p *int) any {
	if p == nil {
		return nil
	}
	return *p
}

func goalNullFloat(p *float64) any {
	if p == nil {
		return nil
	}
	return *p
}

// CreateGoal stores a new goal as a draft.
func (s *Store) CreateGoal(parentID *int64, f goal.Fields) (goal.Goal, error) {
	id, err := insertGoal(s.db, parentID, f, time.Now().UTC())
	if err != nil {
		return goal.Goal{}, err
	}
	return s.GetGoal(id)
}

// ImportGoals creates the parsed goals in one transaction, all as drafts.
// A goal at the top of the file goes under parentID (nil for a root).
func (s *Store) ImportGoals(parentID *int64, parsed []goal.Parsed) ([]goal.Goal, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	now := time.Now().UTC()
	ids := make([]int64, len(parsed))
	for i, p := range parsed {
		parent := parentID
		if p.Parent >= 0 {
			if p.Parent >= i {
				return nil, fmt.Errorf("%w: goal %d comes before its parent", goal.ErrInvalid, i)
			}
			parent = &ids[p.Parent]
		}
		id, err := insertGoal(tx, parent, p.Fields, now)
		if err != nil {
			return nil, fmt.Errorf("goal %d (%q): %w", i+1, p.Fields.Title, err)
		}
		ids[i] = id
	}
	out := make([]goal.Goal, 0, len(ids))
	for _, id := range ids {
		g, err := getGoal(tx, id)
		if err != nil {
			return nil, err
		}
		out = append(out, g)
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return out, nil
}

// EditGoal changes a goal's fields. A finished goal (met, missed, stopped)
// is kept as it ended and refuses edits.
func (s *Store) EditGoal(id int64, e goal.Edit) (goal.Goal, error) { return s.EditGoalAs(id, e, "") }

// EditGoalAs is EditGoal with the actor recorded on an autonomy change.
func (s *Store) EditGoalAs(id int64, e goal.Edit, actor string) (goal.Goal, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return goal.Goal{}, err
	}
	defer tx.Rollback()
	g, err := editGoalTx(tx, id, e, actor)
	if err != nil {
		return goal.Goal{}, err
	}
	return g, tx.Commit()
}

// editGoalTx is EditGoal inside the caller's transaction. A change of the
// autonomy level is recorded with actor in the same transaction (#1587).
func editGoalTx(tx *sql.Tx, id int64, e goal.Edit, actor string) (goal.Goal, error) {
	if e.Empty() {
		return goal.Goal{}, fmt.Errorf("%w: name at least one field to change", goal.ErrInvalid)
	}
	g, err := getGoal(tx, id)
	if err != nil {
		return goal.Goal{}, err
	}
	if g.State.Terminal() {
		return goal.Goal{}, fmt.Errorf("%w: goal %d is %s, which is final", goal.ErrInvalid, id, g.State)
	}
	f, err := e.Apply(g.Fields)
	if err != nil {
		return goal.Goal{}, err
	}
	conns, err := json.Marshal(goalNonNil(f.Connections))
	if err != nil {
		return goal.Goal{}, err
	}
	if _, err := tx.Exec(`UPDATE goals SET title = ?, pack = ?, criteria = ?, deadline = ?, budget_usd = ?, autonomy = ?, connections = ?, weight = ?, updated_at = ? WHERE id = ?`,
		f.Title, f.Pack, f.Criteria, goalNullTime(f.Deadline), goalNullFloat(f.BudgetUSD), string(f.Autonomy), string(conns), goalNullWeight(f.Weight), time.Now().UTC(), id); err != nil {
		return goal.Goal{}, fmt.Errorf("edit goal: %w", err)
	}
	if f.Autonomy != g.Autonomy {
		if _, err := tx.Exec(`INSERT INTO goal_autonomy_changes (goal_id, from_level, to_level, actor, changed_at) VALUES (?, ?, ?, ?, ?)`,
			id, string(g.Autonomy), string(f.Autonomy), actor, time.Now().UTC()); err != nil {
			return goal.Goal{}, fmt.Errorf("record autonomy change: %w", err)
		}
	}
	return getGoal(tx, id)
}

// SetGoalState moves a goal to a new state. A goal under a stopped parent
// cannot become active or paused. Stopping a goal also stops every
// descendant that is not already finished; the stopped descendants come
// back after the goal itself.
func (s *Store) SetGoalState(id int64, to goal.State) (goal.Goal, []goal.Goal, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return goal.Goal{}, nil, err
	}
	defer tx.Rollback()
	g, stopped, err := setGoalStateTx(tx, id, to)
	if err != nil {
		return goal.Goal{}, nil, err
	}
	return g, stopped, tx.Commit()
}

// setGoalStateTx is SetGoalState inside the caller's transaction.
func setGoalStateTx(tx *sql.Tx, id int64, to goal.State) (goal.Goal, []goal.Goal, error) {
	g, err := getGoal(tx, id)
	if err != nil {
		return goal.Goal{}, nil, err
	}
	if err := goal.CheckTransition(g.State, to); err != nil {
		return goal.Goal{}, nil, err
	}
	if (to == goal.StateActive || to == goal.StatePaused) && g.ParentID != nil {
		parent, err := getGoal(tx, *g.ParentID)
		if err != nil {
			return goal.Goal{}, nil, err
		}
		if parent.State == goal.StateStopped {
			return goal.Goal{}, nil, fmt.Errorf("%w: parent goal %d is stopped, so goal %d cannot be %s", goal.ErrInvalid, parent.ID, id, to)
		}
	}
	now := time.Now().UTC()
	if _, err := tx.Exec(`UPDATE goals SET state = ?, updated_at = ? WHERE id = ?`, string(to), now, id); err != nil {
		return goal.Goal{}, nil, fmt.Errorf("set goal state: %w", err)
	}
	var stopped []goal.Goal
	if to == goal.StateStopped {
		desc, err := goalDescendants(tx, id)
		if err != nil {
			return goal.Goal{}, nil, err
		}
		for _, d := range desc {
			if d.State.Terminal() {
				continue
			}
			if _, err := tx.Exec(`UPDATE goals SET state = ?, updated_at = ? WHERE id = ?`, string(goal.StateStopped), now, d.ID); err != nil {
				return goal.Goal{}, nil, fmt.Errorf("stop goal %d: %w", d.ID, err)
			}
			d.State, d.UpdatedAt = goal.StateStopped, now
			stopped = append(stopped, d)
		}
	}
	g, err = getGoal(tx, id)
	if err != nil {
		return goal.Goal{}, nil, err
	}
	return g, stopped, nil
}

// GoalAutonomyChange is one recorded change of a goal's autonomy level.
type GoalAutonomyChange struct {
	ID        int64         `json:"id"`
	GoalID    int64         `json:"goalId"`
	From      goal.Autonomy `json:"from"`
	To        goal.Autonomy `json:"to"`
	Actor     string        `json:"actor,omitempty"`
	ChangedAt time.Time     `json:"changedAt"`
}

// ListGoalAutonomyChanges lists the autonomy changes of one goal, newest
// first.
func (s *Store) ListGoalAutonomyChanges(goalID int64) ([]GoalAutonomyChange, error) {
	rows, err := s.db.Query(`SELECT id, goal_id, from_level, to_level, actor, changed_at FROM goal_autonomy_changes WHERE goal_id = ? ORDER BY id DESC`, goalID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []GoalAutonomyChange{}
	for rows.Next() {
		var (
			c        GoalAutonomyChange
			from, to string
		)
		if err := rows.Scan(&c.ID, &c.GoalID, &from, &to, &c.Actor, &c.ChangedAt); err != nil {
			return nil, err
		}
		c.From, c.To, c.ChangedAt = goal.Autonomy(from), goal.Autonomy(to), c.ChangedAt.UTC()
		out = append(out, c)
	}
	return out, rows.Err()
}
