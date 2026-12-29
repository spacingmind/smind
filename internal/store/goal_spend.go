package store

import (
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/spacingmind/smind/internal/goal"
)

// Goal spend (#1574). The Human links a task to a goal (LinkGoalTask); every
// run started on that task or on any task under it is recorded for the goal
// when it starts (RecordGoalRun). GoalLedger adds up the goal's runs and its
// child goals' runs. Tasks, chats and automation runs all run on a task, so
// one link covers them all.

// ErrGoalTaskNotFound is returned when the task to link does not exist.
var ErrGoalTaskNotFound = errors.New("task not found")

// GoalTaskLink is one task tied to a goal.
type GoalTaskLink struct {
	TaskID    int64     `json:"taskId"`
	GoalID    int64     `json:"goalId"`
	TaskTitle string    `json:"taskTitle"`
	Actor     string    `json:"actor,omitempty"`
	LinkedAt  time.Time `json:"linkedAt"`
}

// LinkGoalTask ties taskID (and the tasks under it) to goalID, replacing any
// earlier link of that task. A finished goal takes no new links. Runs that
// already started keep the goal they were recorded for.
func (s *Store) LinkGoalTask(goalID, taskID int64, actor string) (GoalTaskLink, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return GoalTaskLink{}, err
	}
	defer tx.Rollback()
	g, err := getGoal(tx, goalID)
	if err != nil {
		return GoalTaskLink{}, err
	}
	if g.State.Terminal() {
		return GoalTaskLink{}, fmt.Errorf("%w: goal %d is %s, which is final", goal.ErrInvalid, goalID, g.State)
	}
	var title string
	if err := tx.QueryRow(`SELECT title FROM tasks WHERE id = ?`, taskID).Scan(&title); errors.Is(err, sql.ErrNoRows) {
		return GoalTaskLink{}, fmt.Errorf("%w: %d", ErrGoalTaskNotFound, taskID)
	} else if err != nil {
		return GoalTaskLink{}, err
	}
	now := time.Now().UTC()
	if _, err := tx.Exec(`INSERT INTO goal_task_links (task_id, goal_id, actor, linked_at) VALUES (?, ?, ?, ?)
		ON CONFLICT(task_id) DO UPDATE SET goal_id = excluded.goal_id, actor = excluded.actor, linked_at = excluded.linked_at`,
		taskID, goalID, actor, now); err != nil {
		return GoalTaskLink{}, fmt.Errorf("link goal task: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return GoalTaskLink{}, err
	}
	return GoalTaskLink{TaskID: taskID, GoalID: goalID, TaskTitle: title, Actor: actor, LinkedAt: now}, nil
}

// UnlinkGoalTask removes taskID's own link. It reports whether there was one.
func (s *Store) UnlinkGoalTask(taskID int64) (bool, error) {
	res, err := s.db.Exec(`DELETE FROM goal_task_links WHERE task_id = ?`, taskID)
	if err != nil {
		return false, fmt.Errorf("unlink goal task: %w", err)
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// ListGoalTaskLinks lists the tasks linked to goalID, oldest link first.
func (s *Store) ListGoalTaskLinks(goalID int64) ([]GoalTaskLink, error) {
	rows, err := s.db.Query(`SELECT l.task_id, l.goal_id, COALESCE(t.title, ''), l.actor, l.linked_at
		FROM goal_task_links l LEFT JOIN tasks t ON t.id = l.task_id
		WHERE l.goal_id = ? ORDER BY l.linked_at, l.task_id`, goalID)
	if err != nil {
		return nil, fmt.Errorf("list goal task links: %w", err)
	}
	defer rows.Close()
	out := []GoalTaskLink{}
	for rows.Next() {
		var l GoalTaskLink
		if err := rows.Scan(&l.TaskID, &l.GoalID, &l.TaskTitle, &l.Actor, &l.LinkedAt); err != nil {
			return nil, err
		}
		l.LinkedAt = l.LinkedAt.UTC()
		out = append(out, l)
	}
	return out, rows.Err()
}

// GoalForTask returns the goal of taskID: the link of the task itself or of
// its nearest linked ancestor. ok is false when no task on the way up is
// linked.
func (s *Store) GoalForTask(taskID int64) (goalID int64, ok bool, err error) {
	err = s.db.QueryRow(`WITH RECURSIVE up(id, depth) AS (
			SELECT id, 0 FROM tasks WHERE id = ?
			UNION ALL
			SELECT t.parent_task_id, up.depth + 1 FROM tasks t JOIN up ON t.id = up.id
			WHERE t.parent_task_id IS NOT NULL AND up.depth < 10000
		)
		SELECT l.goal_id FROM up JOIN goal_task_links l ON l.task_id = up.id ORDER BY up.depth LIMIT 1`, taskID).Scan(&goalID)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, fmt.Errorf("goal for task %d: %w", taskID, err)
	}
	return goalID, true, nil
}

// RecordGoalRun records that runID, started on taskID, is spent for goalID.
func (s *Store) RecordGoalRun(runID string, goalID, taskID int64) error {
	if _, err := s.db.Exec(`INSERT INTO goal_runs (run_id, goal_id, task_id, recorded_at) VALUES (?, ?, ?, ?)
		ON CONFLICT(run_id) DO NOTHING`, runID, goalID, taskID, time.Now().UTC()); err != nil {
		return fmt.Errorf("record goal run %q: %w", runID, err)
	}
	return nil
}

// GoalForRun returns the goal runID was recorded for.
func (s *Store) GoalForRun(runID string) (goalID int64, ok bool, err error) {
	err = s.db.QueryRow(`SELECT goal_id FROM goal_runs WHERE run_id = ?`, runID).Scan(&goalID)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, fmt.Errorf("goal for run %q: %w", runID, err)
	}
	return goalID, true, nil
}

// GoalPrices returns the price table, by model prefix.
func (s *Store) GoalPrices() ([]goal.Price, error) {
	rows, err := s.db.Query(`SELECT model, input_per_mtok, cached_input_per_mtok, cache_write_per_mtok, output_per_mtok FROM goal_prices ORDER BY model`)
	if err != nil {
		return nil, fmt.Errorf("goal prices: %w", err)
	}
	defer rows.Close()
	out := []goal.Price{}
	for rows.Next() {
		var p goal.Price
		if err := rows.Scan(&p.Model, &p.InputPerMTok, &p.CachedInputPerMTok, &p.CacheWritePerMTok, &p.OutputPerMTok); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// SetGoalPrices replaces the whole price table.
func (s *Store) SetGoalPrices(ps []goal.Price) ([]goal.Price, error) {
	ps, err := goal.ValidatePrices(ps)
	if err != nil {
		return nil, err
	}
	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`DELETE FROM goal_prices`); err != nil {
		return nil, fmt.Errorf("set goal prices: %w", err)
	}
	now := time.Now().UTC()
	for _, p := range ps {
		if _, err := tx.Exec(`INSERT INTO goal_prices (model, input_per_mtok, cached_input_per_mtok, cache_write_per_mtok, output_per_mtok, updated_at) VALUES (?, ?, ?, ?, ?, ?)`,
			p.Model, p.InputPerMTok, p.CachedInputPerMTok, p.CacheWritePerMTok, p.OutputPerMTok, now); err != nil {
			return nil, fmt.Errorf("set goal prices: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return s.GoalPrices()
}

// GoalChildSpend is one child goal's spend, rolled up over its own children.
type GoalChildSpend struct {
	GoalID int64      `json:"goalId"`
	Title  string     `json:"title"`
	State  goal.State `json:"state"`
	Total  goal.Spend `json:"total"`
}

// GoalLedger is a goal's spend: its own runs, the total with every goal
// below it, and each direct child's total.
type GoalLedger struct {
	GoalID    int64            `json:"goalId"`
	BudgetUSD *float64         `json:"budgetUsd,omitempty"`
	Own       goal.Spend       `json:"own"`
	Total     goal.Spend       `json:"total"`
	Children  []GoalChildSpend `json:"children"`
	// UsedPct is Total's counted spend (reported plus estimated) as a
	// percentage of the budget; nil without a budget or with a zero one.
	UsedPct *float64 `json:"usedPct,omitempty"`
	// Level is "under", "warn" or "stop".
	Level string `json:"level"`
}

func levelName(l goal.BudgetLevel) string {
	switch l {
	case goal.BudgetWarn:
		return "warn"
	case goal.BudgetStop:
		return "stop"
	}
	return "under"
}

// goalOwnSpend adds up the runs recorded for goalID.
func (s *Store) goalOwnSpend(goalID int64, prices []goal.Price) (goal.Spend, error) {
	return s.goalOwnSpendSince(goalID, prices, time.Time{})
}

// goalOwnSpendSince adds up the runs recorded for goalID at or after since;
// the zero time counts every run.
func (s *Store) goalOwnSpendSince(goalID int64, prices []goal.Price, since time.Time) (goal.Spend, error) {
	rows, err := s.db.Query(`SELECT r.status = 'running', u.run_id IS NOT NULL, u.cost_usd, COALESCE(u.model, r.model, ''),
			u.input_tokens, u.cached_input_tokens, u.cache_write_tokens, u.output_tokens
		FROM goal_runs g
		JOIN runs r ON r.id = g.run_id
		LEFT JOIN run_usage u ON u.run_id = r.id
		WHERE g.goal_id = ? AND g.recorded_at >= ?`, goalID, since.UTC())
	if err != nil {
		return goal.Spend{}, fmt.Errorf("goal spend %d: %w", goalID, err)
	}
	defer rows.Close()
	var sp goal.Spend
	for rows.Next() {
		var (
			model                   string
			running, hasUsage       bool
			cost                    sql.NullFloat64
			in, cached, write, outT sql.NullInt64
		)
		if err := rows.Scan(&running, &hasUsage, &cost, &model, &in, &cached, &write, &outT); err != nil {
			return goal.Spend{}, err
		}
		sp.Runs++
		if cost.Valid {
			sp.ReportedUSD += cost.Float64
			continue
		}
		if hasUsage {
			if usd, ok := goal.Estimate(prices, model, goal.Tokens{Input: goalTokenCount(in), CachedInput: goalTokenCount(cached), CacheWrite: goalTokenCount(write), Output: goalTokenCount(outT)}); ok {
				sp.EstimatedUSD += usd
				sp.EstimatedRuns++
				continue
			}
		}
		if !running {
			sp.UnpricedRuns++
		}
	}
	return sp, rows.Err()
}

func goalTokenCount(v sql.NullInt64) *int64 {
	if !v.Valid {
		return nil
	}
	n := v.Int64
	return &n
}

// GoalLedger computes goalID's ledger: one query per goal in its subtree.
func (s *Store) GoalLedger(goalID int64) (GoalLedger, error) {
	g, err := getGoal(s.db, goalID)
	if err != nil {
		return GoalLedger{}, err
	}
	prices, err := s.GoalPrices()
	if err != nil {
		return GoalLedger{}, err
	}
	desc, err := goalDescendants(s.db, goalID)
	if err != nil {
		return GoalLedger{}, err
	}
	own, err := s.goalOwnSpend(goalID, prices)
	if err != nil {
		return GoalLedger{}, err
	}
	// Subtree totals, children before parents (desc is parents first).
	totals := map[int64]goal.Spend{goalID: own}
	parent := map[int64]int64{}
	for _, d := range desc {
		sp, err := s.goalOwnSpend(d.ID, prices)
		if err != nil {
			return GoalLedger{}, err
		}
		totals[d.ID] = sp
		if d.ParentID != nil {
			parent[d.ID] = *d.ParentID
		}
	}
	for i := len(desc) - 1; i >= 0; i-- {
		id := desc[i].ID
		p := parent[id]
		t := totals[p]
		t.Add(totals[id])
		totals[p] = t
	}
	l := GoalLedger{GoalID: goalID, BudgetUSD: g.BudgetUSD, Own: own, Total: totals[goalID], Children: []GoalChildSpend{}}
	for _, d := range desc {
		if d.ParentID != nil && *d.ParentID == goalID {
			l.Children = append(l.Children, GoalChildSpend{GoalID: d.ID, Title: d.Title, State: d.State, Total: totals[d.ID]})
		}
	}
	counted := l.Total.CountedUSD()
	if g.BudgetUSD != nil && *g.BudgetUSD > 0 {
		pct := counted / *g.BudgetUSD * 100
		l.UsedPct = &pct
	}
	l.Level = levelName(goal.LevelOf(counted, g.BudgetUSD))
	return l, nil
}

// GoalBudgetState is one budgeted goal's counted spend against its budget.
type GoalBudgetState struct {
	GoalID     int64
	Title      string
	CountedUSD float64
	BudgetUSD  float64
	Level      goal.BudgetLevel
}

// GoalBudgetChain walks from goalID up through its parents and returns, for
// every goal on the way that has a budget, the counted spend of its subtree
// against that budget (goalID first). A child's runs count toward every
// budget above it.
func (s *Store) GoalBudgetChain(goalID int64) ([]GoalBudgetState, error) {
	var out []GoalBudgetState
	id := goalID
	for depth := 0; id != 0 && depth <= goal.MaxDepth+1; depth++ {
		g, err := getGoal(s.db, id)
		if err != nil {
			return nil, err
		}
		if g.BudgetUSD != nil {
			l, err := s.GoalLedger(id)
			if err != nil {
				return nil, err
			}
			c := l.Total.CountedUSD()
			out = append(out, GoalBudgetState{GoalID: g.ID, Title: g.Title, CountedUSD: c, BudgetUSD: *g.BudgetUSD, Level: goal.LevelOf(c, g.BudgetUSD)})
		}
		if g.ParentID == nil {
			break
		}
		id = *g.ParentID
	}
	return out, nil
}

// GoalBudgetReached returns the first goal on goalID's way up whose budget
// its subtree's counted spend has reached (BudgetStopPct). ok is false when
// every budget on the way has room.
func (s *Store) GoalBudgetReached(goalID int64) (GoalBudgetState, bool, error) {
	chain, err := s.GoalBudgetChain(goalID)
	if err != nil {
		return GoalBudgetState{}, false, err
	}
	for _, st := range chain {
		if st.Level == goal.BudgetStop {
			return st, true, nil
		}
	}
	return GoalBudgetState{}, false, nil
}

// NoteGoalBudgetAlert records that goalID crossed level at budget. first is
// true only the first time for that goal, level and budget, so one crossing
// raises one Inbox decision; a new budget arms it again.
func (s *Store) NoteGoalBudgetAlert(goalID int64, level goal.BudgetLevel, budget float64) (first bool, err error) {
	res, err := s.db.Exec(`INSERT INTO goal_budget_alerts (goal_id, level, budget_usd, raised_at) VALUES (?, ?, ?, ?)
		ON CONFLICT(goal_id, level, budget_usd) DO NOTHING`, goalID, int(level), budget, time.Now().UTC())
	if err != nil {
		return false, fmt.Errorf("note goal budget alert: %w", err)
	}
	n, err := res.RowsAffected()
	return n > 0, err
}
