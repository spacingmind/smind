package store

import (
	"errors"
	"testing"

	"github.com/spacingmind/smind/internal/goal"
)

// A held call leaves waiting once: the Human's cancel answers its decision,
// and the daemon's later "ran" finds it cancelled. Holds count toward the
// daily cap until cancelled.
func TestStandingRule_HoldFirstAnswerWins(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	g := activeGoal(t, s, "Answer support")
	rule, err := s.CreateStandingRule(g.ID, goal.NewStandingRule{Connection: "gmail", Class: goal.ClassSendPrivate, DailyCap: 1}, "local")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateStandingRule(g.ID, goal.NewStandingRule{Connection: "stripe", Class: goal.ClassMoney, DailyCap: 1}, "local"); !errors.Is(err, goal.ErrInvalid) {
		t.Fatalf("money rule: err = %v, want ErrInvalid", err)
	}
	if _, ok, _ := s.MatchStandingRule(g.ID, "gmail", goal.ClassPublish); ok {
		t.Fatal("a send_private rule matched a publish call")
	}
	if _, ok, _ := s.MatchStandingRule(g.ID, "gmail", goal.ClassSendPrivate); !ok {
		t.Fatal("the rule did not match its own connection and class")
	}
	h, capped, err := s.HoldRuleAction(rule, "r1", "mcp__gmail__send_email")
	if err != nil || capped || h.State != goal.HoldWaiting || h.DecisionID == nil {
		t.Fatalf("hold = %+v, capped %v, %v", h, capped, err)
	}
	if !h.RunAfter.After(h.CreatedAt) || h.RunAfter.Sub(h.CreatedAt) != goal.DefaultCancelWindow {
		t.Fatalf("hold window = %s, want %s", h.RunAfter.Sub(h.CreatedAt), goal.DefaultCancelWindow)
	}
	if _, capped, _ := s.HoldRuleAction(rule, "r1", "mcp__gmail__send_email"); !capped {
		t.Fatal("a second hold passed a daily cap of 1")
	}
	if _, err := s.RaiseGoalDecision(g.ID, goal.NewDecision{Kind: goal.DecisionCancelWindow, Question: "Run it?"}, "agent"); !errors.Is(err, goal.ErrInvalid) {
		t.Fatalf("raised cancel_window: err = %v, want ErrInvalid", err)
	}
	if _, err := s.AnswerGoalDecision(*h.DecisionID, "cancel", "local"); err != nil {
		t.Fatal(err)
	}
	fin, err := s.FinishRuleHold(h.ID, goal.HoldRan, "daemon")
	if err != nil || fin.State != goal.HoldCancelled || fin.DecidedBy != "local" {
		t.Fatalf("finish after cancel = %+v, %v", fin, err)
	}
	// A cancelled hold frees its place under the cap.
	h2, capped, err := s.HoldRuleAction(rule, "r1", "mcp__gmail__send_email")
	if err != nil || capped {
		t.Fatalf("hold after cancel: capped %v, %v", capped, err)
	}
	if fin, err = s.FinishRuleHold(h2.ID, goal.HoldRan, "daemon"); err != nil || fin.State != goal.HoldRan {
		t.Fatalf("finish = %+v, %v", fin, err)
	}
	if _, err := s.AnswerGoalDecision(*h2.DecisionID, "cancel", "local"); !errors.Is(err, ErrGoalDecisionAnswered) {
		t.Fatalf("cancel after it ran: err = %v, want ErrGoalDecisionAnswered", err)
	}
	rules, err := s.ListStandingRules(g.ID)
	if err != nil || len(rules) != 1 || rules[0].UsedToday != 1 {
		t.Fatalf("rules = %+v, %v", rules, err)
	}
	if ok, err := s.DeleteStandingRule(g.ID, rule.ID); err != nil || !ok {
		t.Fatalf("delete = %v, %v", ok, err)
	}
}
