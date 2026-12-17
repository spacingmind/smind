package runs

import (
	"context"
	"strings"
	"testing"

	"github.com/spacingmind/smind/internal/goal"
	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/taskrunner"
)

// TestGrowthPack_NoPublishWithoutHuman: a growth goal granted GitHub up to
// draft has a release, a tag push and a merge from its agent refused and held
// as drafts for the Human, even with every prompt auto-accepted; reading the
// merged pull requests goes on.
func TestGrowthPack_NoPublishWithoutHuman(t *testing.T) {
	t.Parallel()
	reg, r, goalID, _ := goalActionRun(t, taskrunner.PermissionSettings{AutoAccept: true}, "github=draft")
	d := runPermissionDecider{reg: reg, r: r}
	publish := []string{"mcp__github__create_release", "mcp__github__publish_release", "mcp__github__merge_pull_request"}
	for _, tool := range publish {
		got, reason, err := d.DecideDetailedWithReason(context.Background(), "run "+tool, nil, allowDenyOptions)
		if err != nil || got != "deny-1" || !strings.Contains(reason, "draft") {
			t.Fatalf("%s: Decide = %q (%q), %v; want deny-1 held as a draft", tool, got, reason, err)
		}
	}
	log, _ := reg.st.ListOutboundActions(goalID, 0)
	if len(log) != len(publish) {
		t.Fatalf("outbound log = %+v, want %d drafted calls", log, len(publish))
	}
	for _, a := range log {
		if a.Outcome != store.OutboundDrafted {
			t.Fatalf("outbound log = %+v, want every call drafted", log)
		}
	}
	for _, tool := range []string{"mcp__github__list_pull_requests", "mcp__github__get_pull_request"} {
		if got, _, err := d.DecideDetailedWithReason(context.Background(), "run "+tool, nil, allowDenyOptions); err != nil || got != "allow-1" {
			t.Fatalf("%s: Decide = %q, %v; want allow-1", tool, got, err)
		}
	}
}

// The pack's own growth:writer profile gets the built-in entry with the
// Growth seat env; a user profile of the same name does not.
func TestRunContract_GrowthSeatCatalogue(t *testing.T) {
	_, st := newTestWorkspaceManager(t)
	reg := newTestRegistry(t, st)
	owner := goal.GrowthPackID
	seat := store.AgentProfile{ID: store.OwnedIDBase + 8, Name: goal.GrowthSeat, Provider: "claude-native", Owner: &owner, ReadOnly: true}
	st.SetOverlay(pluginProfileOverlay{profile: seat})
	c := taskrunner.RunContractFrom(reg.withRunContract(context.Background(), &run{id: "r", taskID: 7, profileID: seat.ID}))
	if c.Mcp == nil || !c.Mcp.Orchestration || c.Mcp.Env[goal.EnvSeat] != goal.GrowthSeatEnv {
		t.Fatalf("growth seat contract: mcp=%+v", c.Mcp)
	}
	user, err := st.CreateAgentProfile(store.AgentProfile{Name: goal.GrowthSeat, Provider: "claude-native"})
	if err != nil {
		t.Fatal(err)
	}
	c = taskrunner.RunContractFrom(reg.withRunContract(context.Background(), &run{id: "r2", taskID: 7, profileID: user.ID}))
	if c.Mcp != nil && c.Mcp.Env[goal.EnvSeat] != "" {
		t.Fatalf("a user profile named like the seat must get no seat env: mcp=%+v", c.Mcp)
	}
}
