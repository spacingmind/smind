package store

import (
	"fmt"
	"time"

	"github.com/spacingmind/smind/internal/goal"
)

// GoalShareState is what the goal share check (#1590) reads for one goal:
// whether it is active, every active goal's weight, how many of its runs
// are running and what it has spent since a time.
type GoalShareState struct {
	GoalID  int64
	Title   string
	Active  bool
	Weight  int
	Weights map[int64]int // active goals only
	Running int
	// SpentUSD is the counted spend (reported plus estimated) of the runs
	// recorded for the goal itself at or after the time asked for.
	SpentUSD float64
}

// GoalShare reads goalID's share state. Spend is read only when since is
// not the zero time.
func (s *Store) GoalShare(goalID int64, since time.Time) (GoalShareState, error) {
	g, err := getGoal(s.db, goalID)
	if err != nil {
		return GoalShareState{}, err
	}
	st := GoalShareState{GoalID: g.ID, Title: g.Title, Active: g.State == goal.StateActive, Weight: goal.WeightOf(g.Weight), Weights: map[int64]int{}}
	if !st.Active {
		return st, nil
	}
	rows, err := s.db.Query(`SELECT id, weight FROM goals WHERE state = ?`, string(goal.StateActive))
	if err != nil {
		return GoalShareState{}, fmt.Errorf("goal share %d: %w", goalID, err)
	}
	for rows.Next() {
		var (
			id int64
			w  *int
		)
		if err := rows.Scan(&id, &w); err != nil {
			rows.Close()
			return GoalShareState{}, err
		}
		st.Weights[id] = goal.WeightOf(w)
	}
	if err := rows.Close(); err != nil {
		return GoalShareState{}, err
	}
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM goal_runs g JOIN runs r ON r.id = g.run_id
		WHERE g.goal_id = ? AND r.status = 'running'`, goalID).Scan(&st.Running); err != nil {
		return GoalShareState{}, fmt.Errorf("goal share %d: running: %w", goalID, err)
	}
	if !since.IsZero() {
		prices, err := s.GoalPrices()
		if err != nil {
			return GoalShareState{}, err
		}
		sp, err := s.goalOwnSpendSince(goalID, prices, since)
		if err != nil {
			return GoalShareState{}, err
		}
		st.SpentUSD = sp.CountedUSD()
	}
	return st, nil
}
