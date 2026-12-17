package wsapi

import (
	"context"
	"encoding/json"
	"path/filepath"
	"slices"
	"testing"

	"github.com/spacingmind/smind/internal/goal"
	"github.com/spacingmind/smind/internal/permpolicy"
	"github.com/spacingmind/smind/internal/store"
)

func callActionClass(t *testing.T, hs map[string]handlerFunc, method string, rc *requestContext, params map[string]any, out any) error {
	t.Helper()
	raw, _ := json.Marshal(params)
	v, err := hs[method](context.Background(), rc, raw)
	if err != nil {
		return err
	}
	b, _ := json.Marshal(v)
	if out != nil {
		if err := json.Unmarshal(b, out); err != nil {
			t.Fatal(err)
		}
	}
	return nil
}

// #1583: the Human edits the class table; an agent cannot.
func TestActionClass_HumanEditsTableAgentCannot(t *testing.T) {
	t.Parallel()
	db, err := store.Open(filepath.Join(t.TempDir(), "smind.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	hs := actionClassHandlers(db)
	human := &requestContext{local: true}
	agent := &requestContext{local: true, runScoped: true}

	for _, m := range []string{"actionClass.set", "actionClass.delete"} {
		if !slices.Contains(permpolicy.HumanOnlyRPCs, m) {
			t.Errorf("%s is not on permpolicy.HumanOnlyRPCs", m)
		}
		if slices.Contains(RunScopedMethods, m) {
			t.Errorf("%s is run-scoped", m)
		}
	}
	row := map[string]any{"tool": "mcp__stripe__*", "class": "read"}
	if err := callActionClass(t, hs, "actionClass.set", agent, row, nil); err == nil {
		t.Fatal("an agent lowered a class")
	}
	if err := callActionClass(t, hs, "actionClass.delete", agent, map[string]any{"tool": "mcp__stripe__*"}, nil); err == nil {
		t.Fatal("an agent deleted a row")
	}
	if rows, _ := db.ListActionClasses(); len(rows) != 0 {
		t.Fatalf("rows after the agent's refused writes: %+v", rows)
	}

	for _, bad := range []map[string]any{{"tool": "mcp__stripe__*", "class": "admin"}, {"tool": "a b", "class": "read"}} {
		if err := callActionClass(t, hs, "actionClass.set", human, bad, nil); err == nil {
			t.Errorf("actionClass.set(%v) accepted a bad row", bad)
		}
	}
	if err := callActionClass(t, hs, "actionClass.set", human, map[string]any{"tool": "mcp__stripe__*", "class": "publish"}, nil); err != nil {
		t.Fatal(err)
	}
	var list struct {
		Rows     []store.ActionClassRow `json:"rows"`
		Classes  []goal.ActionClass     `json:"classes"`
		Resolved struct {
			Class   goal.ActionClass        `json:"class"`
			Source  store.ActionClassSource `json:"source"`
			Refused bool                    `json:"refused"`
		} `json:"resolved"`
	}
	if err := callActionClass(t, hs, "actionClass.list", agent, map[string]any{"tool": "mcp__stripe__create_payment"}, &list); err != nil {
		t.Fatal(err)
	}
	if len(list.Rows) != 1 || list.Rows[0].Class != goal.ClassPublish || len(list.Classes) != 6 ||
		list.Resolved.Class != goal.ClassPublish || list.Resolved.Source != store.ActionClassFromServer || list.Resolved.Refused {
		t.Fatalf("actionClass.list = %+v", list)
	}
	var del struct {
		Deleted bool `json:"deleted"`
	}
	if err := callActionClass(t, hs, "actionClass.delete", human, map[string]any{"tool": "mcp__stripe__*"}, &del); err != nil || !del.Deleted {
		t.Fatalf("delete = %+v, %v", del, err)
	}
	if err := callActionClass(t, hs, "actionClass.list", human, map[string]any{"tool": "mcp__stripe__create_payment"}, &list); err != nil {
		t.Fatal(err)
	}
	if list.Resolved.Class != goal.ClassMoney || !list.Resolved.Refused || list.Resolved.Source != store.ActionClassFromDefault {
		t.Fatalf("after delete: %+v, want the default money class", list.Resolved)
	}
}

func TestGoalOutbound_ListsAGoalsLog(t *testing.T) {
	t.Parallel()
	db, err := store.Open(filepath.Join(t.TempDir(), "smind.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	g, err := db.CreateGoal(nil, goal.Fields{Title: "Grow signups"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.RecordOutboundAction(store.OutboundAction{GoalID: g.ID, RunID: "r1", Tool: "mcp__gmail__send_email", Class: goal.ClassSendPrivate, Outcome: store.OutboundAsked}); err != nil {
		t.Fatal(err)
	}
	hs := actionClassHandlers(db)
	var out struct {
		Outbound []store.OutboundAction `json:"outbound"`
	}
	if err := callActionClass(t, hs, "goal.outbound", &requestContext{local: true}, map[string]any{"id": g.ID}, &out); err != nil {
		t.Fatal(err)
	}
	if len(out.Outbound) != 1 || out.Outbound[0].Tool != "mcp__gmail__send_email" {
		t.Fatalf("goal.outbound = %+v", out)
	}
	if err := callActionClass(t, hs, "goal.outbound", &requestContext{local: true}, map[string]any{"id": g.ID + 1}, &out); err == nil {
		t.Fatal("goal.outbound served a goal that does not exist")
	}
}

// #1588: the Human adds and removes a goal's standing rules; an agent
// cannot, and a rule for money or legal calls is refused.
func TestStandingRule_HumanOnlyRPCs(t *testing.T) {
	t.Parallel()
	db, err := store.Open(filepath.Join(t.TempDir(), "smind.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	g, err := db.CreateGoal(nil, goal.Fields{Title: "Answer support mail", Connections: []string{"gmail=draft"}})
	if err != nil {
		t.Fatal(err)
	}
	hs := actionClassHandlers(db)
	human := &requestContext{local: true}
	agent := &requestContext{local: true, runScoped: true}
	for _, m := range []string{"goal.addRule", "goal.deleteRule"} {
		if !slices.Contains(permpolicy.HumanOnlyRPCs, m) {
			t.Errorf("%s is not on permpolicy.HumanOnlyRPCs", m)
		}
		if slices.Contains(RunScopedMethods, m) {
			t.Errorf("%s is run-scoped", m)
		}
	}
	rule := map[string]any{"connection": "gmail", "class": "send_private", "dailyCap": 5}
	if err := callActionClass(t, hs, "goal.addRule", agent, map[string]any{"id": g.ID, "rule": rule}, nil); err == nil {
		t.Fatal("an agent added a standing rule")
	}
	for _, class := range []string{"money", "legal"} {
		bad := map[string]any{"connection": "stripe", "class": class, "dailyCap": 5}
		if err := callActionClass(t, hs, "goal.addRule", human, map[string]any{"id": g.ID, "rule": bad}, nil); err == nil {
			t.Errorf("a %s rule was accepted", class)
		}
	}
	var added struct {
		Rule store.StandingRule `json:"rule"`
	}
	if err := callActionClass(t, hs, "goal.addRule", human, map[string]any{"id": g.ID, "rule": rule}, &added); err != nil {
		t.Fatal(err)
	}
	if added.Rule.CancelWindowSeconds != 600 || added.Rule.DailyCap != 5 {
		t.Fatalf("rule = %+v, want the 10 minute default window", added.Rule)
	}
	if err := callActionClass(t, hs, "goal.addRule", human, map[string]any{"id": g.ID, "rule": rule}, nil); err == nil {
		t.Fatal("a second rule for the same connection and class was accepted")
	}
	var list struct {
		Rules []store.StandingRule `json:"rules"`
		Holds []store.RuleHold     `json:"holds"`
	}
	if err := callActionClass(t, hs, "goal.rules", agent, map[string]any{"id": g.ID}, &list); err != nil || len(list.Rules) != 1 || len(list.Holds) != 0 {
		t.Fatalf("goal.rules = %+v, %v", list, err)
	}
	del := map[string]any{"id": g.ID, "ruleId": added.Rule.ID}
	if err := callActionClass(t, hs, "goal.deleteRule", agent, del, nil); err == nil {
		t.Fatal("an agent deleted a standing rule")
	}
	var gone struct {
		Deleted bool `json:"deleted"`
	}
	if err := callActionClass(t, hs, "goal.deleteRule", human, del, &gone); err != nil || !gone.Deleted {
		t.Fatalf("goal.deleteRule = %+v, %v", gone, err)
	}
}
