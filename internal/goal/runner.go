package goal

// The goal runner (#1580). The daemon passes over every active goal when a
// child, PR, CI, verdict or connection event wakes it, and on an hourly tick.
// Each pass checks the stop conditions, reads where the goal stands (a Mark),
// wakes the work that is due and records the pass. This file has the rules;
// internal/wsapi runs the loop and internal/store keeps the passes.

// PassTrigger is what woke a pass.
type PassTrigger string

const (
	PassTick  PassTrigger = "tick"  // the hourly fallback tick
	PassEvent PassTrigger = "event" // a child, PR, CI, verdict or connection event
)

// PassOutcome is what a pass found.
type PassOutcome string

const (
	PassProgress   PassOutcome = "progress"    // the goal moved since the last pass
	PassNoProgress PassOutcome = "no_progress" // nothing moved
	PassWaiting    PassOutcome = "waiting"     // an open decision waits on the Human
	PassIdle       PassOutcome = "idle"        // the goal has no work yet (no plan items, no tasks)
	PassBudget     PassOutcome = "budget"      // the goal's budget is reached; no work is woken
	PassDeadline   PassOutcome = "deadline"    // the deadline passed; the goal is now missed
	PassStalled    PassOutcome = "stalled"     // too many passes without progress; the goal is paused
	PassFailures   PassOutcome = "failures"    // runs failed in a row; the goal is paused
)

// DefaultStallPasses is how many hourly passes in a row without progress
// pause a goal when orchestration.goalStallPasses is not set.
const DefaultStallPasses = 3

// FailedRunsStop is how many of a goal's runs in a row must fail for a pass
// to pause it.
const FailedRunsStop = 3

// Mark is where a goal stands at a pass: what the runner compares between
// passes to tell progress.
type Mark struct {
	// PlanItems is how many plan items became issues or tasks.
	PlanItems int `json:"planItems"`
	// LinkedTasks is how many tasks are linked to the goal.
	LinkedTasks int `json:"linkedTasks"`
	// RunsDone is how many of the goal's runs finished done.
	RunsDone int `json:"runsDone"`
	// CriteriaID is the newest criteria result (0 when there is none), with
	// its state and value.
	CriteriaID    int64    `json:"criteriaId,omitempty"`
	CriteriaState string   `json:"criteriaState,omitempty"`
	CriteriaValue *float64 `json:"criteriaValue,omitempty"`
}

// Advanced reports whether m shows progress over prev: an issue or task
// made from the plan, a task linked, a run finished done, or a criteria
// result that passed or whose value changed.
func (m Mark) Advanced(prev Mark) bool {
	if m.PlanItems > prev.PlanItems || m.LinkedTasks > prev.LinkedTasks || m.RunsDone > prev.RunsDone {
		return true
	}
	if m.CriteriaID == 0 || m.CriteriaID == prev.CriteriaID {
		return false
	}
	if m.CriteriaState == CriteriaPass && prev.CriteriaState != CriteriaPass {
		return true
	}
	return !sameValue(m.CriteriaValue, prev.CriteriaValue)
}

// Idle reports a goal with no work yet: no plan items and no linked tasks.
func (m Mark) Idle() bool { return m.PlanItems == 0 && m.LinkedTasks == 0 }

func sameValue(a, b *float64) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

// Paused reports an outcome that pauses or ends the goal.
func (o PassOutcome) Paused() bool { return o == PassStalled || o == PassFailures || o == PassDeadline }

// StallStreak counts the passes without progress at the start of recent,
// newest first, counting only tick passes: an event can wake many passes an
// hour, so only the hourly ones measure a stall. Any other tick outcome ends
// the streak, so a goal that waited on the Human, had no work, hit its
// budget or was paused before starts a new count.
func StallStreak(recent []PassRecord) int {
	n := 0
	for _, p := range recent {
		if p.Trigger != PassTick {
			if p.Outcome == PassNoProgress {
				continue
			}
			return n
		}
		if p.Outcome != PassNoProgress {
			return n
		}
		n++
	}
	return n
}

// PassRecord is the part of a stored pass StallStreak reads.
type PassRecord struct {
	Trigger PassTrigger
	Outcome PassOutcome
}

// Stalled reports whether a pass that found no progress, after streak
// passes without progress before it, reaches the limit of n passes. n <= 0
// turns stall detection off.
func Stalled(streak, n int) bool { return n > 0 && streak+1 >= n }
