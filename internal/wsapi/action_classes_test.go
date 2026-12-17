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
