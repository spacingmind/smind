package wsapi

// goal_runner.go -- the goal runner loop (#1580). Child (run and task)
// events, PR and CI events, verdicts and connection events wake it; an
// hourly tick is the fallback. Each pass goes over every active goal:
//
//  1. A goal whose workspace line is stopped is skipped (nothing recorded).
//  2. A passed deadline makes the goal missed, with the reason.
//  3. A reached budget stops the work: no work is woken until the Human
//     raises the budget (the run gate already refuses its runs).
//  4. FailedRunsStop runs in a row that failed pause the goal and raise a
//     stalled decision.
//  5. The goal's Mark is compared with the last pass's; N hourly passes in a
//     row without progress pause the goal and raise a stalled decision.
//  6. An approved plan with items left wakes the plan applier, which turns
//     the items into issues and tasks; the capacity nudge then hands that
//     backlog to the existing seats.
//  7. A goal with a Support seat starts it when new GitHub issues or
//     Discussions arrived (goal_support_watch.go).
//  8. Reverts of the goal's merged pull requests are counted for its
//     autonomy evidence, at most every few hours (goal_revert_watch.go).
//
// Tick passes are always recorded; an event pass is recorded only when it
// found progress or stopped the goal, so the record stays readable. Paused,
// draft and finished goals are never passed.

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"strings"
	"sync"
	"time"

	"github.com/spacingmind/smind/internal/crash"
	"github.com/spacingmind/smind/internal/goal"
	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/toolsets"
)

// GoalRunnerInterval is the fallback tick of the goal runner.
const GoalRunnerInterval = time.Hour

// goalRunnerSettle is how long the runner waits after an event before it
// passes, so a burst of events makes one pass.
const goalRunnerSettle = 30 * time.Second

// goalRunnerActor is who the runner raises decisions as.
const goalRunnerActor = "goal runner"

// goalRunnerWakeTopics are the bus topics that wake the runner.
var goalRunnerWakeTopics = map[string]bool{
	TopicRunStatus:         true, // a child run moved
	TopicTaskStatus:        true, // a child task moved
	TopicWatchPR:           true, // a watched PR or its CI changed
	TopicValidationUpdated: true, // a verdict
	TopicConnectivityDown:  true, // a connection dropped
	TopicMcpServerUpdated:  true, // a connection changed
	TopicAccountUpdated:    true,
}

// goalRunner passes over active goals. workspaces, kickPlans, poke, stall
// and now are seams the tests replace.
type goalRunner struct {
	db *store.Store
	// workspaces lists the workspaces of the tasks linked to a goal.
	workspaces func(goalID int64) ([]int64, error)
	// kickPlans wakes the plan applier.
	kickPlans func()
	// poke refreshes the Inbox after a decision is raised.
	poke func()
	// planLeftFn reports an approved plan of the goal with items left.
	planLeftFn func(goalID int64) (bool, error)
	// support starts a goal's Support seat on new items (nil: off).
	support *supportWatch
	// reverts counts reverts of a goal's merged work (nil: off).
	reverts *revertWatch
	// stall is N: hourly passes in a row without progress that pause a
	// goal (0 turns it off).
	stall int
	now   func() time.Time

	mu   sync.Mutex // one pass at a time
	kick chan struct{}
}

func newGoalRunner(db *store.Store, kickPlans, poke func()) *goalRunner {
	return &goalRunner{
		db:         db,
		workspaces: goalTaskWorkspaces(db),
		kickPlans:  kickPlans,
		poke:       poke,
		planLeftFn: plansLeft(db),
		stall:      goal.DefaultStallPasses,
		now:        time.Now,
		kick:       make(chan struct{}, 1),
	}
}

// goalTaskWorkspaces lists the distinct workspaces of a goal's linked tasks.
func goalTaskWorkspaces(db *store.Store) func(goalID int64) ([]int64, error) {
	return func(goalID int64) ([]int64, error) {
		links, err := db.ListGoalTaskLinks(goalID)
		if err != nil {
			return nil, err
		}
		seen := map[int64]bool{}
		var out []int64
		for _, l := range links {
			t, err := db.GetTask(l.TaskID)
			if err != nil {
				continue
			}
			if !seen[t.WorkspaceID] {
				seen[t.WorkspaceID] = true
				out = append(out, t.WorkspaceID)
			}
		}
		return out, nil
	}
}

// Kick asks for a pass soon; it never blocks.
func (r *goalRunner) Kick() {
	if r == nil {
		return
	}
	select {
	case r.kick <- struct{}{}:
	default:
	}
}

// wake is the bus hook: an event on a wake topic kicks the runner. It runs
// on the publisher's goroutine and never blocks.
func (r *goalRunner) wake(e Event) {
	if goalRunnerWakeTopics[e.Topic] {
		r.Kick()
	}
}

// passAll passes over every active goal once and returns how many passes it
// recorded. A call while another pass runs returns at once: the pass in
// progress covers it.
func (r *goalRunner) passAll(ctx context.Context, trigger goal.PassTrigger) int {
	if !r.mu.TryLock() {
		return 0
	}
	defer r.mu.Unlock()
	gs, err := r.db.ListGoals(store.GoalFilter{State: goal.StateActive})
	if err != nil {
		log.Printf("goal runner: list goals: %v", err)
		return 0
	}
	n := 0
	for _, g := range gs {
		if ctx.Err() != nil {
			break
		}
		recorded, err := r.pass(ctx, g, trigger)
		if err != nil {
			log.Printf("goal runner: goal %d: %v", g.ID, err)
			continue
		}
		if recorded {
			n++
		}
	}
	return n
}

// pass is one pass over one active goal. recorded reports whether it stored
// the pass.
func (r *goalRunner) pass(ctx context.Context, g goal.Goal, trigger goal.PassTrigger) (recorded bool, err error) {
	stopped, err := r.lineStopped(g.ID)
	if err != nil || stopped {
		return false, err
	}
	now := r.now()
	mark, err := r.db.GoalMark(g.ID)
	if err != nil {
		return false, err
	}
	p := store.GoalPass{GoalID: g.ID, Trigger: trigger, Mark: mark, At: now}
	recent, err := r.db.ListGoalPasses(g.ID, 50)
	if err != nil {
		return false, err
	}
	switch {
	case g.Deadline != nil && now.After(*g.Deadline):
		if _, _, err := r.db.SetGoalState(g.ID, goal.StateMissed); err != nil {
			return false, err
		}
		p.Outcome = goal.PassDeadline
		p.Reason = fmt.Sprintf("The deadline (%s) passed before the goal was met, so the goal is missed.", g.Deadline.UTC().Format(time.RFC3339))
	default:
		if err := r.measure(g, recent, &p); err != nil {
			return false, err
		}
	}
	if _, err := r.reverts.look(ctx, g); err != nil {
		log.Printf("goal runner: goal %d revert watch: %v", g.ID, err)
	}
	woke := ""
	if p.Outcome != goal.PassBudget && !p.Outcome.Paused() {
		if woke, err = r.support.look(ctx, g); err != nil {
			log.Printf("goal runner: goal %d support watch: %v", g.ID, err)
		}
		if woke != "" {
			p.Next = strings.TrimSpace(p.Next + " " + woke)
		}
	}
	if trigger == goal.PassEvent && !keepEventPass(p.Outcome) && woke == "" {
		return false, nil
	}
	if _, err := r.db.RecordGoalPass(p); err != nil {
		return false, err
	}
	return true, nil
}

// keepEventPass reports an event pass worth recording: one that found
// progress or stopped the goal.
func keepEventPass(o goal.PassOutcome) bool {
	return o == goal.PassProgress || o.Paused()
}

// measure fills in p for a goal whose deadline has not passed.
func (r *goalRunner) measure(g goal.Goal, recent []store.GoalPass, p *store.GoalPass) error {
	if st, reached, err := r.db.GoalBudgetReached(g.ID); err != nil {
		return err
	} else if reached {
		p.Outcome = goal.PassBudget
		p.Reason = fmt.Sprintf("Goal #%d's budget is reached ($%.2f of $%.2f), so no work is woken until the budget is raised.", st.GoalID, st.CountedUSD, st.BudgetUSD)
		return nil
	}
	failed, err := r.db.GoalFailedRuns(g.ID, lastPauseAt(recent))
	if err != nil {
		return err
	}
	if failed >= goal.FailedRunsStop {
		p.Outcome = goal.PassFailures
		p.Reason = fmt.Sprintf("The goal's last %d runs failed, so the goal is paused.", failed)
		return r.pauseStalled(g, p.Reason)
	}
	var prev goal.Mark
	if len(recent) > 0 {
		prev = recent[0].Mark
	}
	waiting, err := r.waitsOnHuman(g.ID)
	if err != nil {
		return err
	}
	switch {
	case p.Mark.Advanced(prev):
		p.Outcome = goal.PassProgress
	case waiting:
		p.Outcome = goal.PassWaiting
		p.Reason = "An open decision waits on the Human."
	case p.Mark.Idle():
		p.Outcome = goal.PassIdle
		p.Reason = "The goal has no plan items or linked tasks yet."
	default:
		p.Outcome = goal.PassNoProgress
		if p.Trigger == goal.PassTick && goal.Stalled(goal.StallStreak(passRecords(recent)), r.stall) {
			p.Outcome = goal.PassStalled
			p.Reason = fmt.Sprintf("No progress in %d hourly passes in a row, so the goal is paused.", r.stall)
			return r.pauseStalled(g, p.Reason)
		}
	}
	if left, err := r.planLeftFn(g.ID); err != nil {
		return err
	} else if left && r.kickPlans != nil {
		r.kickPlans()
		p.Next = "Apply the approved plan's items left."
	}
	return nil
}

// pauseStalled pauses g and raises one stalled decision with reason.
func (r *goalRunner) pauseStalled(g goal.Goal, reason string) error {
	if _, _, err := r.db.SetGoalState(g.ID, goal.StatePaused); err != nil {
		return err
	}
	open, err := r.openDecision(g.ID, goal.DecisionStalled)
	if err != nil || open {
		return err
	}
	q := fmt.Sprintf("Goal %q stopped making progress. %s Keep going, pause it or stop it?", g.Title, reason)
	if len(q) > goal.QuestionMaxBytes {
		q = fmt.Sprintf("A goal stopped making progress. %s Keep going, pause it or stop it?", reason)
	}
	if _, err := r.db.RaiseGoalDecision(g.ID, goal.NewDecision{Kind: goal.DecisionStalled, Question: q}, goalRunnerActor); err != nil {
		return err
	}
	if r.poke != nil {
		r.poke()
	}
	return nil
}

// lineStopped reports whether any workspace of the goal's tasks has its
// line stopped.
func (r *goalRunner) lineStopped(goalID int64) (bool, error) {
	wss, err := r.workspaces(goalID)
	if err != nil {
		return false, err
	}
	for _, ws := range wss {
		_, stopped, err := r.db.GetLineStop(ws)
		if err != nil {
			return false, err
		}
		if stopped {
			return true, nil
		}
	}
	return false, nil
}

// waitsOnHuman reports an open decision that holds the goal's work: a plan,
// a draft, a budget or a stall to answer.
func (r *goalRunner) waitsOnHuman(goalID int64) (bool, error) {
	decs, err := r.db.ListGoalDecisions(goalID)
	if err != nil {
		return false, err
	}
	for _, d := range decs {
		if d.State != goal.DecisionOpen {
			continue
		}
		switch d.Kind {
		case goal.DecisionPlanApproval, goal.DecisionDraftApproval, goal.DecisionBudget, goal.DecisionStalled:
			return true, nil
		}
	}
	return false, nil
}

func (r *goalRunner) openDecision(goalID int64, kind goal.DecisionKind) (bool, error) {
	decs, err := r.db.ListGoalDecisions(goalID)
	if err != nil {
		return false, err
	}
	for _, d := range decs {
		if d.State == goal.DecisionOpen && d.Kind == kind {
			return true, nil
		}
	}
	return false, nil
}

// plansLeft reports an approved plan of the goal with items left to apply.
func plansLeft(db *store.Store) func(goalID int64) (bool, error) {
	return func(goalID int64) (bool, error) {
		plans, err := db.ListPlansToApply()
		if err != nil {
			return false, err
		}
		for _, p := range plans {
			if p.GoalID == goalID {
				return true, nil
			}
		}
		return false, nil
	}
}

// lastPauseAt is when the newest pass that paused the goal ran (zero when
// none did), so runs that failed before a resume are not counted again.
func lastPauseAt(recent []store.GoalPass) time.Time {
	for _, p := range recent {
		if p.Outcome == goal.PassStalled || p.Outcome == goal.PassFailures {
			return p.At
		}
	}
	return time.Time{}
}

func passRecords(ps []store.GoalPass) []goal.PassRecord {
	out := make([]goal.PassRecord, len(ps))
	for i, p := range ps {
		out[i] = goal.PassRecord{Trigger: p.Trigger, Outcome: p.Outcome}
	}
	return out
}

// goalPassHandlers is goal.passes.
//
//	goal.passes {id, limit?} -> {passes}
func goalPassHandlers(db *store.Store) map[string]handlerFunc {
	return map[string]handlerFunc{
		"goal.passes": func(_ context.Context, _ *requestContext, raw json.RawMessage) (any, error) {
			const m = "goal.passes"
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
			ps, err := db.ListGoalPasses(p.ID, p.Limit)
			if err != nil {
				return nil, goalErr(m, err)
			}
			return map[string]any{"passes": ps}, nil
		},
	}
}

// SetGoalStallPasses sets N, the hourly passes in a row without progress
// that pause a goal (orchestration.goalStallPasses); 0 turns it off. Call it
// before StartGoalRunner.
func (a *API) SetGoalStallPasses(n int) {
	if a.goalRunner == nil || n < 0 {
		return
	}
	a.goalRunner.mu.Lock()
	a.goalRunner.stall = n
	a.goalRunner.mu.Unlock()
}

// StartGoalRunner runs the goal runner until StopGoalRunner (API.Close
// calls it): a pass every interval, and one goalRunnerSettle after an event
// wakes it. Safe to call once.
func (a *API) StartGoalRunner(interval time.Duration) {
	if a.goalRunner == nil || interval <= 0 {
		return
	}
	a.goalRunnerMu.Lock()
	defer a.goalRunnerMu.Unlock()
	if a.goalRunnerStop != nil {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	a.goalRunnerStop = func() { cancel(); <-done }
	r := a.goalRunner
	crash.Go("wsapi.goalRunner", func() {
		defer close(done)
		tick := time.NewTicker(interval)
		defer tick.Stop()
		var settle <-chan time.Time
		for {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
				if a.Runs.ToolOn(toolsets.Goals) {
					r.passAll(ctx, goal.PassTick)
				}
			case <-r.kick:
				if settle == nil {
					settle = time.After(goalRunnerSettle)
				}
			case <-settle:
				settle = nil
				if a.Runs.ToolOn(toolsets.Goals) {
					r.passAll(ctx, goal.PassEvent)
				}
			}
		}
	})
}

// StopGoalRunner stops the goal runner.
func (a *API) StopGoalRunner() {
	a.goalRunnerMu.Lock()
	stop := a.goalRunnerStop
	a.goalRunnerStop = nil
	a.goalRunnerMu.Unlock()
	if stop != nil {
		stop()
	}
}
