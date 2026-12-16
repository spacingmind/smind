package runs

import (
	"fmt"
	"time"

	"github.com/spacingmind/smind/internal/goal"
)

// Goal shares (#1590). Active goals share the daemon's goal run slots and
// its daily goal spend by their Human-set weights (internal/goal). A run
// for an active goal that agents, automations, the orchestrator or plugins
// start waits while the goal has its share of runs running, or has spent
// its share today. The Human's runs never wait. A paused goal holds no
// share, so the others get its part.

// GoalShareBusyError refuses a run for a goal at its share. Its message is
// model-readable: the run should wait, not be retried in a loop. A queued
// item that meets it stays queued; any run's finish delivers it again.
type GoalShareBusyError struct {
	GoalID   int64
	Running  int
	Slots    int
	SpentUSD float64
	ShareUSD float64
	Spend    bool // the daily spend share was reached, not the run slots
}

func (e *GoalShareBusyError) Error() string {
	if e.Spend {
		return fmt.Sprintf("runs: start: goal #%d reached its share of today's goal spend ($%.2f of $%.2f): wait until tomorrow or until the Human changes the goal weights; other goals keep their share. Do not retry in a loop.",
			e.GoalID, e.SpentUSD, e.ShareUSD)
	}
	return fmt.Sprintf("runs: start: goal #%d has its share of runs running (%d of %d): wait for one to finish (task_wait), then try again; other goals keep their share.",
		e.GoalID, e.Running, e.Slots)
}

// RPCCode is the wire code of a goal share refusal.
func (e *GoalShareBusyError) RPCCode() string { return "goal_share_busy" }

// SetGoalShare sets the run slots and daily USD active goals share. A value
// of 0 or less turns that share off.
func (reg *Registry) SetGoalShare(runSlots int, dailyUSD float64) {
	reg.mu.Lock()
	reg.goalShareRunSlots = max(0, runSlots)
	reg.goalShareDailyUSD = max(0, dailyUSD)
	reg.mu.Unlock()
}

func (reg *Registry) goalShareLimits() (int, float64) {
	reg.mu.Lock()
	defer reg.mu.Unlock()
	return reg.goalShareRunSlots, reg.goalShareDailyUSD
}

// checkGoalShare is the goal share's admission check, called before reg.mu
// is taken (it reads the store). It returns a *GoalShareBusyError when the
// run must wait. A task with no goal, a goal that is not active and shares
// that are off cost no more than the goal budget check already did.
func (reg *Registry) checkGoalShare(origin, purpose string, taskID int64) (*GoalShareBusyError, error) {
	if !goalBudgetApplies(origin, purpose) {
		return nil, nil
	}
	slots, daily := reg.goalShareLimits()
	if slots <= 0 && daily <= 0 {
		return nil, nil
	}
	goalID, ok, err := reg.st.GoalForTask(taskID)
	if err != nil {
		return nil, fmt.Errorf("runs: start: %w", err)
	}
	if !ok {
		return nil, nil
	}
	var since time.Time
	if daily > 0 {
		now := time.Now()
		since = time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	}
	st, err := reg.st.GoalShare(goalID, since)
	if err != nil {
		return nil, fmt.Errorf("runs: start: %w", err)
	}
	if !st.Active {
		return nil, nil
	}
	if n := goal.RunSlots(st.Weights, goalID, slots); n > 0 && st.Running >= n {
		return &GoalShareBusyError{GoalID: goalID, Running: st.Running, Slots: n}, nil
	}
	if share := goal.SpendShare(st.Weights, goalID, daily); share > 0 && st.SpentUSD >= share {
		return &GoalShareBusyError{GoalID: goalID, SpentUSD: st.SpentUSD, ShareUSD: share, Spend: true}, nil
	}
	return nil, nil
}
