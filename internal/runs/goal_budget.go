package runs

import (
	"fmt"
	"log"

	"github.com/spacingmind/smind/internal/goal"
	"github.com/spacingmind/smind/internal/store"
)

// Goal spend (#1574). A user run on a task linked to a goal is recorded for
// that goal when it starts. Once a goal's counted spend (reported cost plus
// the estimate for runs that reported none) reaches its budget, or a budget
// of a goal above it, new runs for it that agents, automations, the
// orchestrator or plugins start are refused; at 80% and at 100% the Inbox
// gets one budget decision per crossing.

// GoalBudgetExceededError refuses a run for a goal whose budget is reached.
// Its message is model-readable.
type GoalBudgetExceededError struct {
	GoalID     int64
	CountedUSD float64
	BudgetUSD  float64
}

func (e *GoalBudgetExceededError) Error() string {
	return fmt.Sprintf("runs: start: goal #%d reached its budget ($%.2f of $%.2f, reported cost plus estimates): no new runs for this goal are allowed. The Human decides in the Inbox whether to raise it; do not retry.",
		e.GoalID, e.CountedUSD, e.BudgetUSD)
}

// RPCCode is the wire code of a goal budget refusal.
func (e *GoalBudgetExceededError) RPCCode() string { return "budget_exceeded" }

// goalBudgetApplies reports a run the goal budget can refuse: a user run
// started by an agent, an automation, the orchestrator or a plugin. The
// Human's runs, and origins not named here (child events, auto-resume,
// unknown), are not refused, as for the tree budget.
func goalBudgetApplies(origin, purpose string) bool {
	if !userPurpose(purpose) {
		return false
	}
	switch origin {
	case store.ChatQueueSourceAgent, store.ChatQueueSourceAutomation, store.ChatQueueSourceOrchestrator:
		return true
	}
	_, plugin := store.PluginSourceID(origin)
	return plugin
}

func userPurpose(purpose string) bool {
	return purpose == "" || purpose == store.RunPurposeUser
}

// checkGoalBudget is the goal budget's admission check, called before reg.mu
// is taken (it reads the store). A task with no goal costs one query.
func (reg *Registry) checkGoalBudget(origin, purpose string, taskID int64) error {
	if !goalBudgetApplies(origin, purpose) {
		return nil
	}
	goalID, ok, err := reg.st.GoalForTask(taskID)
	if err != nil {
		return fmt.Errorf("runs: start: %w", err)
	}
	if !ok {
		return nil
	}
	st, reached, err := reg.st.GoalBudgetReached(goalID)
	if err != nil {
		return fmt.Errorf("runs: start: %w", err)
	}
	if !reached {
		return nil
	}
	reg.raiseGoalBudgetDecision(st)
	return &GoalBudgetExceededError{GoalID: st.GoalID, CountedUSD: st.CountedUSD, BudgetUSD: st.BudgetUSD}
}

// recordGoalRun records a user run for its task's goal, if it has one.
func (reg *Registry) recordGoalRun(r *run) error {
	if !userPurpose(r.purpose) {
		return nil
	}
	goalID, ok, err := reg.st.GoalForTask(r.taskID)
	if err != nil || !ok {
		return err
	}
	return reg.st.RecordGoalRun(r.id, goalID, r.taskID)
}

// goalSpendAfterRun raises the budget decisions a finished goal run makes
// due: for the run's goal and every budgeted goal above it, one decision
// when its spend first reaches 80% and one when it reaches 100% of the
// current budget. Errors are logged; they never fail the run.
func (reg *Registry) goalSpendAfterRun(r *run) {
	if !userPurpose(r.purpose) {
		return
	}
	goalID, ok, err := reg.st.GoalForRun(r.id)
	if err != nil {
		log.Printf("runs: goal spend for run %s: %v", r.id, err)
		return
	}
	if !ok {
		return
	}
	chain, err := reg.st.GoalBudgetChain(goalID)
	if err != nil {
		log.Printf("runs: goal spend for run %s: %v", r.id, err)
		return
	}
	for _, st := range chain {
		if st.Level != goal.BudgetUnder {
			reg.raiseGoalBudgetDecision(st)
		}
	}
}

// raiseGoalBudgetDecision raises one budget decision for st's goal per
// crossing of its level at its current budget.
func (reg *Registry) raiseGoalBudgetDecision(st store.GoalBudgetState) {
	first, err := reg.st.NoteGoalBudgetAlert(st.GoalID, st.Level, st.BudgetUSD)
	if err != nil {
		log.Printf("runs: goal %d budget alert: %v", st.GoalID, err)
		return
	}
	if !first {
		return
	}
	q, proposed := goal.BudgetQuestion(st.Title, st.CountedUSD, st.BudgetUSD, st.Level)
	if _, err := reg.st.RaiseGoalDecision(st.GoalID, goal.NewDecision{Kind: goal.DecisionBudget, Question: q, BudgetUSD: &proposed}, "daemon"); err != nil {
		log.Printf("runs: goal %d budget decision: %v", st.GoalID, err)
	}
}
