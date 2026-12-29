package wsapi

import (
	"context"
	"testing"

	"github.com/spacingmind/smind/internal/config"
	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/toolsets"
)

func TestToolsList_ReportsConfigAndIsOpenToAgents(t *testing.T) {
	t.Setenv("SMIND_HOME", t.TempDir())
	if err := config.Set("tools.goals", "true"); err != nil {
		t.Fatal(err)
	}
	if !runScopedSet["tools.list"] {
		t.Error("tools.list is not in RunScopedMethods")
	}
	res, err := handleToolsList()(context.Background(), &requestContext{runScoped: true}, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range res.(map[string]any)["sets"].([]toolSetView) {
		if s.Enabled != (s.ID == "goals") {
			t.Errorf("%s enabled=%v", s.ID, s.Enabled)
		}
		if s.Tools == nil {
			t.Errorf("%s: tools is null", s.ID)
		}
	}
}

// With the seat rules off a managed profile is only a preset: its childPolicy
// refuses nothing, and a child may run a plain provider.
func TestAdmission_SeatRulesOff(t *testing.T) {
	t.Parallel()
	var peer store.AgentProfile
	e := newAdmEnv(t, func(e *admEnv) store.AgentProfile {
		peer = e.peer(t, "peer")
		return e.mkProfile(t, seatProfile("none-seat", "none"))
	})
	e.api.Runs.SetToolSwitch(func(id string) bool { return id != toolsets.SeatRules })
	ws := e.identified(t)
	child := childOfSeat(t, e.identEnv)
	wantOK(t, callWS(t, ws, "run.start", launch(child.ID, peer, nil)), "childPolicy none with the seat rules off")
	wantOK(t, createChild(t, ws, e.identEnv, nil), "creating a child")
}

func TestBuilderGate_OffRunsNothing(t *testing.T) {
	g := &builderGate{off: func() bool { return true }}
	if res, err := g.check(context.Background(), 1, "abc"); res != nil || err != nil {
		t.Fatalf("check = %v, %v; want nothing while the set is off", res, err)
	}
}
