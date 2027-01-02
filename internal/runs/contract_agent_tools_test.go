package runs

import (
	"context"
	"testing"

	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/taskrunner"
)

// #1776: with agent tools on, a run with no seat contract gets smind's tools
// next to the person's own servers; a seat's explicit choice still counts.
func TestDrive_AgentToolsReachEveryRun(t *testing.T) {
	t.Parallel()
	_, st := newTestWorkspaceManager(t)
	reg := newTestRegistry(t, st)
	reg.SetSmindHome("/daemon/home")
	profile := func(name string, p store.AgentProfile) int64 {
		p.Name, p.Provider = name, "glm"
		p, err := st.CreateAgentProfile(p)
		if err != nil {
			t.Fatal(err)
		}
		return p.ID
	}
	preset := profile("preset", store.AgentProfile{})
	peer := profile("peer", store.AgentProfile{OrchestrationTools: boolPtr(false)})
	policy := func(r *run) *taskrunner.McpPolicy {
		r.id, r.taskID, r.chatID = "run-42", 7, 9
		return taskrunner.RunContractFrom(reg.withRunContract(context.Background(), r)).Mcp
	}

	if got := policy(&run{}); got != nil {
		t.Fatalf("switched off: Mcp = %+v, want nil", got)
	}
	reg.SetAgentTools(true)
	for name, r := range map[string]*run{"no profile": {}, "preset profile": {profileID: preset}} {
		got := policy(r)
		if got == nil || !got.Orchestration || !got.Additive || got.Env["SMIND_RUN_ID"] != "run-42" {
			t.Errorf("%s: Mcp = %+v, want additive tools with the run's identity", name, got)
		}
	}
	if got := policy(&run{purpose: "title"}); got != nil {
		t.Errorf("system run: Mcp = %+v, want nil", got)
	}
	if got := policy(&run{profileID: peer}); got == nil || got.Additive {
		t.Errorf("seat: Mcp = %+v, want its own managed policy", got)
	}

	reg.SetRunEnvSource(func(int64) (map[string]string, bool) { return nil, true })
	if got := policy(&run{}); got != nil {
		t.Errorf("validator task with no profile: Mcp = %+v, want nil", got)
	}
}
