package wsapi

import (
	"slices"
	"testing"

	"github.com/spacingmind/smind/internal/goal"
	"github.com/spacingmind/smind/internal/permpolicy"
)

// TestGrant_HumanOnly (#1584): a goal's connection grants are written with
// goal.create and goal.edit, which are the Human's; an agent cannot grant a
// connection or raise a grant's class.
func TestGrant_HumanOnly(t *testing.T) {
	t.Parallel()
	e := newGoalEnv(t)
	for _, m := range []string{"goal.create", "goal.edit", "goal.import"} {
		if !slices.Contains(permpolicy.HumanOnlyRPCs, m) {
			t.Errorf("%s is not on permpolicy.HumanOnlyRPCs", m)
		}
	}
	g := e.create(t, nil, "Answer support mail")
	grant := map[string]any{"id": g.ID, "edit": map[string]any{"connections": []string{"gmail=send_private", "x=publish"}}}
	if err := e.call(t, e.agent, "goal.edit", grant, nil); err == nil {
		t.Fatal("an agent granted connections")
	}
	if err := e.call(t, e.agent, "goal.create", map[string]any{"goal": map[string]any{"title": "Mine", "connections": []string{"x=publish"}}}, nil); err == nil {
		t.Fatal("an agent created a goal with grants")
	}
	got, err := e.db.GetGoal(g.ID)
	if err != nil || len(got.Connections) != 0 {
		t.Fatalf("after the agent's refused edit: %+v, %v", got.Connections, err)
	}
	var out struct{ Goal goal.Goal }
	if err := e.call(t, e.human, "goal.edit", grant, &out); err != nil {
		t.Fatal(err)
	}
	if gr, ok := goal.GrantFor(out.Goal.Connections, "gmail"); !ok || gr.Class != goal.ClassSendPrivate {
		t.Fatalf("grants after the Human's edit = %v", out.Goal.Connections)
	}
	// Money and legal are never granted, even by the Human.
	bad := map[string]any{"id": g.ID, "edit": map[string]any{"connections": []string{"stripe=money"}}}
	if err := e.call(t, e.human, "goal.edit", bad, nil); err == nil {
		t.Fatal("a money grant was accepted")
	}
}
