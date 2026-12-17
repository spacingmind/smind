package runs

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/goal"
	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/taskrunner"
)

// standingRuleRun is a goal run granted gmail up to draft, with a standing
// rule that lets its send_private gmail calls run after window, cap a day.
func standingRuleRun(t *testing.T, window, dailyCap int) (runPermissionDecider, *Registry, *run, int64) {
	t.Helper()
	reg, r, goalID, _ := goalActionRun(t, taskrunner.PermissionSettings{AutoAccept: true}, "gmail=draft")
	if _, err := reg.st.CreateStandingRule(goalID, goal.NewStandingRule{Connection: "gmail", Class: goal.ClassSendPrivate, DailyCap: dailyCap, CancelWindowSeconds: window}, "local"); err != nil {
		t.Fatal(err)
	}
	return runPermissionDecider{reg: reg, r: r}, reg, r, goalID
}

// openCancelWindow waits for the goal's open cancel_window decision. It runs
// on a goroutine, so it reports a miss with t.Errorf.
func openCancelWindow(t *testing.T, st *store.Store, goalID int64) (store.GoalDecision, bool) {
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		decs, err := st.ListGoalDecisions(goalID)
		if err != nil {
			t.Errorf("list decisions: %v", err)
			return store.GoalDecision{}, false
		}
		for _, d := range decs {
			if d.Kind == goal.DecisionCancelWindow && d.State == goal.DecisionOpen {
				return d, true
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Errorf("no open cancel_window decision")
	return store.GoalDecision{}, false
}

// TestStandingRule_CancelWindow: a call a standing rule matches runs when its
// cancel window ends, and the Human's cancel in the window stops it.
func TestStandingRule_CancelWindow(t *testing.T) {
	t.Parallel()
	t.Run("window ends", func(t *testing.T) {
		t.Parallel()
		d, reg, r, goalID := standingRuleRun(t, 1, 5)
		start := time.Now()
		got, reason, err := d.DecideDetailedWithReason(context.Background(), "run mcp__gmail__send_email", nil, allowDenyOptions)
		if err != nil || got != "allow-1" {
			t.Fatalf("Decide = %q (%q), %v; want allow-1", got, reason, err)
		}
		if time.Since(start) < 900*time.Millisecond {
			t.Fatalf("the call ran after %s, before its window ended", time.Since(start))
		}
		_, resolved := permEvents(r)
		if len(resolved) != 1 || resolved[0].PermissionResolution != taskrunner.PermissionResolvedByPolicyAllow || resolved[0].PermissionRuleID != goalStandingRuleID {
			t.Fatalf("resolved = %+v", resolved)
		}
		log, _ := reg.st.ListOutboundActions(goalID, 0)
		if len(log) != 1 || log[0].Outcome != store.OutboundRan {
			t.Fatalf("outbound log = %+v", log)
		}
		decs, _ := reg.st.ListGoalDecisions(goalID)
		if len(decs) != 1 || decs[0].Kind != goal.DecisionCancelWindow || decs[0].State != goal.DecisionAnswered || decs[0].Answer != "let_run" || decs[0].AnsweredBy != "daemon" {
			t.Fatalf("decisions = %+v", decs)
		}
	})
	t.Run("human cancels", func(t *testing.T) {
		t.Parallel()
		d, reg, _, goalID := standingRuleRun(t, 600, 5)
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		go func() {
			dec, ok := openCancelWindow(t, reg.st, goalID)
			if !ok {
				return
			}
			if _, err := reg.st.AnswerGoalDecision(dec.ID, "cancel", "local"); err != nil {
				t.Errorf("cancel: %v", err)
			}
		}()
		got, reason, err := d.DecideDetailedWithReason(ctx, "run mcp__gmail__send_email", nil, allowDenyOptions)
		if err != nil || got != "deny-1" || !strings.Contains(reason, "cancelled") {
			t.Fatalf("Decide = %q (%q), %v; want deny-1, cancelled", got, reason, err)
		}
		log, _ := reg.st.ListOutboundActions(goalID, 0)
		if len(log) != 1 || log[0].Outcome != store.OutboundCancelled {
			t.Fatalf("outbound log = %+v", log)
		}
		holds, _ := reg.st.ListRuleHolds(goalID, 0)
		if len(holds) != 1 || holds[0].State != goal.HoldCancelled || holds[0].DecidedBy != "local" {
			t.Fatalf("holds = %+v", holds)
		}
	})
	t.Run("human lets it run now", func(t *testing.T) {
		t.Parallel()
		d, reg, _, goalID := standingRuleRun(t, 600, 5)
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		go func() {
			dec, ok := openCancelWindow(t, reg.st, goalID)
			if !ok {
				return
			}
			if _, err := reg.st.AnswerGoalDecision(dec.ID, "let_run", "local"); err != nil {
				t.Errorf("let run: %v", err)
			}
		}()
		if got, _, err := d.DecideDetailedWithReason(ctx, "run mcp__gmail__send_email", nil, allowDenyOptions); err != nil || got != "allow-1" {
			t.Fatalf("Decide = %q, %v; want allow-1", got, err)
		}
	})
	t.Run("request goes away", func(t *testing.T) {
		t.Parallel()
		d, reg, _, goalID := standingRuleRun(t, 600, 5)
		ctx, cancel := context.WithCancel(context.Background())
		go func() {
			openCancelWindow(t, reg.st, goalID)
			cancel()
		}()
		if got, _, err := d.DecideDetailedWithReason(ctx, "run mcp__gmail__send_email", nil, allowDenyOptions); err != nil || got != "deny-1" {
			t.Fatalf("Decide = %q, %v; want deny-1", got, err)
		}
		holds, _ := reg.st.ListRuleHolds(goalID, 0)
		if len(holds) != 1 || holds[0].State != goal.HoldCancelled {
			t.Fatalf("holds = %+v", holds)
		}
	})
}

// TestStandingRule_DailyCap: past a rule's daily cap, a matching call becomes
// a draft as before; other classes and connections never match it.
func TestStandingRule_DailyCap(t *testing.T) {
	t.Parallel()
	d, reg, _, goalID := standingRuleRun(t, 1, 1)
	if got, _, err := d.DecideDetailedWithReason(context.Background(), "run mcp__gmail__send_email", nil, allowDenyOptions); err != nil || got != "allow-1" {
		t.Fatalf("first call: Decide = %q, %v; want allow-1", got, err)
	}
	got, reason, err := d.DecideDetailedWithReason(context.Background(), "run mcp__gmail__send_email", nil, allowDenyOptions)
	if err != nil || got != "deny-1" || !strings.Contains(reason, "draft") {
		t.Fatalf("past the cap: Decide = %q (%q), %v; want deny-1 as a draft", got, reason, err)
	}
	log, _ := reg.st.ListOutboundActions(goalID, 0)
	if len(log) != 2 || log[0].Outcome != store.OutboundDrafted || log[1].Outcome != store.OutboundRan {
		t.Fatalf("outbound log = %+v", log)
	}
	rules, err := reg.st.ListStandingRules(goalID)
	if err != nil || len(rules) != 1 || rules[0].UsedToday != 1 {
		t.Fatalf("rules = %+v, %v", rules, err)
	}
}
