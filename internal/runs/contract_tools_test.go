package runs

import (
	"context"
	"reflect"
	"testing"

	"github.com/spacingmind/smind/internal/goal"
	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/taskrunner"
)

// The profile's MCP tool allowlist reaches the run contract (#1283), a profile
// without one adds nothing, and the validator seat keeps its fixed catalogue.
func TestRunContract_CarriesProfileTools(t *testing.T) {
	t.Parallel()
	c, _ := policyFor(t, store.AgentProfile{Tools: []string{"github__list_*", "docs"}})
	if !reflect.DeepEqual(c.Tools, []string{"github__list_*", "docs"}) {
		t.Fatalf("Tools = %v", c.Tools)
	}
	if c.Mcp != nil {
		t.Fatalf("an allowlist alone must not change the MCP policy: %+v", c.Mcp)
	}
	c, _ = policyFor(t, store.AgentProfile{Instructions: "ROLE"})
	if c.Tools != nil && len(c.Tools) != 0 {
		t.Fatalf("an unset allowlist must stay unset: %v", c.Tools)
	}
}

func TestRunContract_ValidatorIgnoresProfileTools(t *testing.T) {
	_, st := newTestWorkspaceManager(t)
	reg := newTestRegistry(t, st)
	p, err := st.CreateAgentProfile(store.AgentProfile{Name: "validator-x", Provider: "codex-native", Tools: []string{"nothing"}})
	if err != nil {
		t.Fatal(err)
	}
	reg.SetRunEnvSource(func(taskID int64) (map[string]string, bool) {
		return map[string]string{"SMIND_VERDICT_TOKEN": "once"}, true
	})
	c := taskrunner.RunContractFrom(reg.withRunContract(context.Background(), &run{id: "r", taskID: 7, profileID: p.ID}))
	if c.Mcp == nil || !c.Mcp.Orchestration || len(c.Tools) != 0 {
		t.Fatalf("validator must keep its catalogue: mcp=%+v tools=%v", c.Mcp, c.Tools)
	}
}

// A run of the chief-of-staff profile (#1589) gets the built-in entry with
// the seat env, even with orchestration tools off and an allowlist set.
func TestRunContract_ChiefOfStaffSeatCatalogue(t *testing.T) {
	_, st := newTestWorkspaceManager(t)
	reg := newTestRegistry(t, st)
	off := false
	p, err := st.CreateAgentProfile(store.AgentProfile{Name: goal.ChiefOfStaffSeat, Provider: "claude-native", OrchestrationTools: &off, Tools: []string{"nothing"}})
	if err != nil {
		t.Fatal(err)
	}
	c := taskrunner.RunContractFrom(reg.withRunContract(context.Background(), &run{id: "r", taskID: 7, profileID: p.ID}))
	if c.Mcp == nil || !c.Mcp.Orchestration || c.Mcp.Env[goal.EnvSeat] != goal.ChiefOfStaffSeat || c.Mcp.Env["SMIND_RUN_ID"] != "r" || len(c.Tools) != 0 {
		t.Fatalf("chief of staff contract: mcp=%+v tools=%v", c.Mcp, c.Tools)
	}
	other, err := st.CreateAgentProfile(store.AgentProfile{Name: "lead-x", Provider: "claude-native", OrchestrationTools: &off})
	if err != nil {
		t.Fatal(err)
	}
	c = taskrunner.RunContractFrom(reg.withRunContract(context.Background(), &run{id: "r2", taskID: 7, profileID: other.ID}))
	if c.Mcp == nil || c.Mcp.Orchestration || c.Mcp.Env[goal.EnvSeat] != "" {
		t.Fatalf("another profile must get no seat env: mcp=%+v", c.Mcp)
	}
}
