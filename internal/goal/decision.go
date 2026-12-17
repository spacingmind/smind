package goal

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"unicode/utf8"
)

// Goal decisions (#1579): a question about a goal that only the Human answers,
// shown in the Inbox as a goal_decision item. Each kind has a fixed set of
// options, so the item never shows an option text that a producer wrote, and
// each option has a fixed effect on the goal. Agents and daemon producers may
// raise a decision; only the Human answers it.

// DecisionKind is what a goal decision is about.
type DecisionKind string

const (
	// DecisionPlanApproval asks the Human to approve a goal's plan.
	DecisionPlanApproval DecisionKind = "plan_approval"
	// DecisionBudget asks the Human to change a goal's budget (it ran out, or
	// is about to).
	DecisionBudget DecisionKind = "budget"
	// DecisionStalled asks the Human what to do with a goal that stopped
	// making progress.
	DecisionStalled DecisionKind = "stalled"
	// DecisionDraftApproval asks the Human to approve an outbound draft made
	// for a goal.
	DecisionDraftApproval DecisionKind = "draft_approval"
	// DecisionRegressed tells the Human that a met goal's criteria fail
	// again (#1576). Only the criteria runner raises it, and it is the one
	// decision a met goal can have.
	DecisionRegressed DecisionKind = "regressed"
	// DecisionPriority is the Chief of Staff's proposal to put a goal ahead
	// of the others (#1589). The answer is recorded: goals have no stored
	// order yet.
	DecisionPriority DecisionKind = "priority"
	// DecisionQuota is the Chief of Staff's proposal of a goal's share of the
	// shared quota, as a budget (#1589). Accepting it sets that budget.
	DecisionQuota DecisionKind = "quota"
	// DecisionCancelWindow tells the Human that a standing rule will run an
	// outbound call when its cancel window ends (#1588). Only the permission
	// path raises it; cancel stops the call, let_run runs it now.
	DecisionCancelWindow DecisionKind = "cancel_window"
)

// DecisionKinds lists every kind.
var DecisionKinds = []DecisionKind{DecisionPlanApproval, DecisionBudget, DecisionStalled, DecisionDraftApproval, DecisionRegressed, DecisionPriority, DecisionQuota, DecisionCancelWindow}

// Decision states.
const (
	DecisionOpen     = "open"
	DecisionAnswered = "answered"
)

// QuestionMaxBytes caps a decision's question.
const QuestionMaxBytes = 500

// Option is one answer the Human can pick.
type Option struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}

// Effect is what picking an option does to the goal.
type Effect string

const (
	EffectNone      Effect = ""          // recorded only
	EffectSetBudget Effect = "setBudget" // the goal's budget becomes the proposed one
	EffectPause     Effect = "pause"     // the goal is paused (an active goal only)
	EffectStop      Effect = "stop"      // the goal is stopped, with its unfinished children
	EffectReopen    Effect = "reopen"    // a met goal becomes active again (regressed only)
	EffectResume    Effect = "resume"    // a paused goal becomes active again (an active goal stays as it is)
)

type optionRule struct {
	Option
	effect Effect
}

// A plan answer also approves or rejects the plan that waits on the decision
// (store.SubmitGoalPlan, #1577); a draft answer approves or rejects the
// draft that waits on the decision (store.SubmitGoalDraft, #1585), and is
// recorded only for a decision no draft waits on.
var decisionOptions = map[DecisionKind][]optionRule{
	DecisionPlanApproval: {
		{Option{"approve", "Approve the plan"}, EffectNone},
		{Option{"reject", "Reject the plan"}, EffectNone},
	},
	DecisionBudget: {
		{Option{"raise", "Raise the budget"}, EffectSetBudget},
		{Option{"keep", "Keep the budget"}, EffectNone},
		{Option{"pause", "Pause the goal"}, EffectPause},
	},
	DecisionStalled: {
		// The goal runner pauses a stalled goal (#1580), so keeping going
		// resumes it.
		{Option{"continue", "Keep going"}, EffectResume},
		{Option{"pause", "Pause the goal"}, EffectPause},
		{Option{"stop", "Stop the goal"}, EffectStop},
	},
	DecisionDraftApproval: {
		{Option{"approve", "Approve the draft"}, EffectNone},
		{Option{"reject", "Reject the draft"}, EffectNone},
	},
	DecisionRegressed: {
		{Option{"reopen", "Reopen the goal"}, EffectReopen},
		{Option{"keep", "Keep it met"}, EffectNone},
	},
	DecisionPriority: {
		{Option{"accept", "Put this goal first"}, EffectNone},
		{Option{"keep", "Keep the current order"}, EffectNone},
	},
	DecisionQuota: {
		{Option{"accept", "Set this budget"}, EffectSetBudget},
		{Option{"keep", "Keep the budget"}, EffectNone},
	},
	DecisionCancelWindow: {
		{Option{"cancel", "Cancel the action"}, EffectNone},
		{Option{"let_run", "Let it run now"}, EffectNone},
	},
}

func (k DecisionKind) valid() bool { return slices.Contains(DecisionKinds, k) }

// ProposesBudget reports whether a decision of kind k carries a proposed
// budget: budget and quota decisions do.
func (k DecisionKind) ProposesBudget() bool { return k == DecisionBudget || k == DecisionQuota }

// Options lists the answers of a kind, in display order. Nil for an unknown
// kind.
func (k DecisionKind) Options() []Option {
	rules := decisionOptions[k]
	if rules == nil {
		return nil
	}
	out := make([]Option, len(rules))
	for i, r := range rules {
		out[i] = r.Option
	}
	return out
}

// EffectOf is what picking option does for a decision of kind k.
func EffectOf(k DecisionKind, option string) (Effect, error) {
	for _, r := range decisionOptions[k] {
		if r.ID == option {
			return r.effect, nil
		}
	}
	return EffectNone, fmt.Errorf("%w: %q is not an answer to a %s decision", ErrInvalid, option, k)
}

// NewDecision is what a producer raises.
type NewDecision struct {
	Kind     DecisionKind `json:"kind"`
	Question string       `json:"question"`
	// BudgetUSD is the proposed budget of a budget or quota decision;
	// required there and refused on every other kind.
	BudgetUSD *float64 `json:"budgetUsd,omitempty"`
}

// Validate checks a new decision.
func (d *NewDecision) Validate() error {
	d.Question = strings.TrimSpace(d.Question)
	if !d.Kind.valid() {
		return fmt.Errorf("%w: unknown decision kind %q", ErrInvalid, d.Kind)
	}
	if d.Question == "" {
		return fmt.Errorf("%w: a decision needs a question", ErrInvalid)
	}
	if len(d.Question) > QuestionMaxBytes || !utf8.ValidString(d.Question) {
		return fmt.Errorf("%w: the question is longer than %d bytes", ErrInvalid, QuestionMaxBytes)
	}
	if d.Kind.ProposesBudget() {
		if d.BudgetUSD == nil || math.IsNaN(*d.BudgetUSD) || math.IsInf(*d.BudgetUSD, 0) || *d.BudgetUSD < 0 {
			return fmt.Errorf("%w: a %s decision needs a proposed budget of 0 or more", ErrInvalid, d.Kind)
		}
	} else if d.BudgetUSD != nil {
		return fmt.Errorf("%w: only a budget or quota decision proposes a budget", ErrInvalid)
	}
	return nil
}
