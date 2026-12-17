package store

import (
	"testing"

	"github.com/spacingmind/smind/internal/goal"
)

// The Human's table wins over the built-in default: a row for the exact tool
// first, then a row for its whole server.
func TestActionClassTable_ResolvesToolThenServerThenDefault(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	const tool = "mcp__acme__frobnicate"
	if c, src, err := s.ResolveActionClass(tool); err != nil || c != goal.ClassLegal || src != ActionClassFromDefault {
		t.Fatalf("no rows: %q %q %v, want legal from the default", c, src, err)
	}
	if _, err := s.SetActionClass("mcp__acme__*", goal.ClassPublish, "local"); err != nil {
		t.Fatal(err)
	}
	if c, src, err := s.ResolveActionClass(tool); err != nil || c != goal.ClassPublish || src != ActionClassFromServer {
		t.Fatalf("server row: %q %q %v, want publish from the server row", c, src, err)
	}
	if _, err := s.SetActionClass(tool, goal.ClassRead, "local"); err != nil {
		t.Fatal(err)
	}
	if c, src, err := s.ResolveActionClass(tool); err != nil || c != goal.ClassRead || src != ActionClassFromTool {
		t.Fatalf("tool row: %q %q %v, want read from the tool row", c, src, err)
	}
	rows, err := s.ListActionClasses()
	if err != nil || len(rows) != 2 || rows[0].Tool != "mcp__acme__*" || rows[1].Class != goal.ClassRead {
		t.Fatalf("ListActionClasses = %+v, %v", rows, err)
	}
	if ok, err := s.DeleteActionClass(tool); err != nil || !ok {
		t.Fatalf("DeleteActionClass = %v, %v", ok, err)
	}
	if c, _, _ := s.ResolveActionClass(tool); c != goal.ClassPublish {
		t.Fatalf("after delete: %q, want the server row's publish", c)
	}
}

func TestActionClassTable_RefusesBadRows(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	for _, tool := range []string{"", "a b", "mcp__*__x", "*", "mcp__acme__get_*", "mcp__acme*"} {
		if _, err := s.SetActionClass(tool, goal.ClassRead, ""); err == nil {
			t.Errorf("SetActionClass(%q) accepted a bad key", tool)
		}
	}
	if _, err := s.SetActionClass("mcp__acme__x", goal.ActionClass("admin"), ""); err == nil {
		t.Error("SetActionClass accepted a class that is not one")
	}
}

func TestOutboundLog_ListsNewestFirstPerGoal(t *testing.T) {
	t.Parallel()
	e := newGoalSpendEnv(t)
	g1 := e.goal(t, nil, "one", nil)
	g2 := e.goal(t, nil, "two", nil)
	for _, a := range []OutboundAction{
		{GoalID: g1.ID, RunID: "r1", Tool: "mcp__gmail__send_email", Class: goal.ClassSendPrivate, Target: "gmail", Outcome: OutboundAsked},
		{GoalID: g2.ID, RunID: "r2", Tool: "mcp__github__create_issue", Class: goal.ClassPublish, Outcome: OutboundAsked},
		{GoalID: g1.ID, RunID: "r1", Tool: "mcp__stripe__create_payment", Class: goal.ClassMoney, Outcome: OutboundRefused},
	} {
		if _, err := e.s.RecordOutboundAction(a); err != nil {
			t.Fatal(err)
		}
	}
	got, err := e.s.ListOutboundActions(g1.ID, 0)
	if err != nil || len(got) != 2 {
		t.Fatalf("ListOutboundActions = %+v, %v", got, err)
	}
	if got[0].Class != goal.ClassMoney || got[0].Outcome != OutboundRefused || got[1].Tool != "mcp__gmail__send_email" || got[1].Target != "gmail" {
		t.Fatalf("rows = %+v", got)
	}
}
