package goal

import (
	"errors"
	"strings"
	"testing"
)

// Every kind has options, and each option's effect is fixed.
func TestDecisionOptions_FixedPerKind(t *testing.T) {
	for _, k := range DecisionKinds {
		opts := k.Options()
		if len(opts) < 2 {
			t.Fatalf("%s has %d options, want at least 2", k, len(opts))
		}
		for _, o := range opts {
			if o.ID == "" || o.Label == "" {
				t.Fatalf("%s option %+v lacks an id or label", k, o)
			}
			if _, err := EffectOf(k, o.ID); err != nil {
				t.Fatalf("%s option %s: %v", k, o.ID, err)
			}
		}
	}
	for _, c := range []struct {
		k    DecisionKind
		opt  string
		want Effect
	}{
		{DecisionBudget, "raise", EffectSetBudget},
		{DecisionBudget, "pause", EffectPause},
		{DecisionStalled, "stop", EffectStop},
		{DecisionStalled, "continue", EffectResume},
		{DecisionPlanApproval, "approve", EffectNone},
		{DecisionQuota, "accept", EffectSetBudget},
		{DecisionPriority, "accept", EffectNone},
	} {
		if got, err := EffectOf(c.k, c.opt); err != nil || got != c.want {
			t.Fatalf("EffectOf(%s, %s) = %q, %v; want %q", c.k, c.opt, got, err, c.want)
		}
	}
	if _, err := EffectOf(DecisionPlanApproval, "stop"); !errors.Is(err, ErrInvalid) {
		t.Fatalf("an option of another kind: err = %v, want ErrInvalid", err)
	}
	if DecisionKind("other").Options() != nil {
		t.Fatal("an unknown kind has options")
	}
}

func TestNewDecision_Validate(t *testing.T) {
	five, neg := 5.0, -1.0
	for _, c := range []struct {
		name string
		d    NewDecision
		ok   bool
	}{
		{"plan", NewDecision{Kind: DecisionPlanApproval, Question: " Approve? "}, true},
		{"budget", NewDecision{Kind: DecisionBudget, Question: "Raise?", BudgetUSD: &five}, true},
		{"unknown kind", NewDecision{Kind: "other", Question: "?"}, false},
		{"no question", NewDecision{Kind: DecisionStalled, Question: "  "}, false},
		{"long question", NewDecision{Kind: DecisionStalled, Question: strings.Repeat("a", QuestionMaxBytes+1)}, false},
		{"budget without amount", NewDecision{Kind: DecisionBudget, Question: "Raise?"}, false},
		{"negative budget", NewDecision{Kind: DecisionBudget, Question: "Raise?", BudgetUSD: &neg}, false},
		{"budget on a plan", NewDecision{Kind: DecisionPlanApproval, Question: "Approve?", BudgetUSD: &five}, false},
		{"quota", NewDecision{Kind: DecisionQuota, Question: "Give it $5?", BudgetUSD: &five}, true},
		{"quota without amount", NewDecision{Kind: DecisionQuota, Question: "Give it more?"}, false},
		{"budget on a priority", NewDecision{Kind: DecisionPriority, Question: "First?", BudgetUSD: &five}, false},
	} {
		err := c.d.Validate()
		if (err == nil) != c.ok {
			t.Fatalf("%s: err = %v, ok want %v", c.name, err, c.ok)
		}
		if err != nil && !errors.Is(err, ErrInvalid) {
			t.Fatalf("%s: err = %v, want ErrInvalid", c.name, err)
		}
		if c.ok && c.d.Question != strings.TrimSpace(c.d.Question) {
			t.Fatalf("%s: question not trimmed", c.name)
		}
	}
}
