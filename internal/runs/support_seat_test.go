package runs

import (
	"context"
	"strings"
	"testing"

	"github.com/spacingmind/smind/internal/goal"
	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/taskrunner"
)

// TestSupportPack_NeverSendsAtDraftClass: a support goal granted GitHub up to
// draft has a comment from its agent refused and held as a draft for the
// Human, even with every prompt auto-accepted; reading the issue goes on.
func TestSupportPack_NeverSendsAtDraftClass(t *testing.T) {
	t.Parallel()
	reg, r, goalID, _ := goalActionRun(t, taskrunner.PermissionSettings{AutoAccept: true}, "github=draft")
	d := runPermissionDecider{reg: reg, r: r}
	for _, tool := range []string{"mcp__github__add_issue_comment", "mcp__github__create_discussion_comment"} {
		got, reason, err := d.DecideDetailedWithReason(context.Background(), "run "+tool, nil, allowDenyOptions)
		if err != nil || got != "deny-1" || !strings.Contains(reason, "draft") {
			t.Fatalf("%s: Decide = %q (%q), %v; want deny-1 held as a draft", tool, got, reason, err)
		}
	}
	log, _ := reg.st.ListOutboundActions(goalID, 0)
	if len(log) != 2 || log[0].Outcome != store.OutboundDrafted || log[1].Outcome != store.OutboundDrafted {
		t.Fatalf("outbound log = %+v, want both calls drafted", log)
	}
	if got, _, err := d.DecideDetailedWithReason(context.Background(), "run mcp__github__get_issue", nil, allowDenyOptions); err != nil || got != "allow-1" {
		t.Fatalf("reading an issue: Decide = %q, %v; want allow-1", got, err)
	}
}

// The pack's own support:responder profile gets the built-in entry with the
// Support seat env; a user profile of the same name does not.
func TestRunContract_SupportSeatCatalogue(t *testing.T) {
	_, st := newTestWorkspaceManager(t)
	reg := newTestRegistry(t, st)
	owner := goal.SupportPackID
	seat := store.AgentProfile{ID: store.OwnedIDBase + 7, Name: goal.SupportSeat, Provider: "claude-native", Owner: &owner, ReadOnly: true}
	st.SetOverlay(pluginProfileOverlay{profile: seat})
	c := taskrunner.RunContractFrom(reg.withRunContract(context.Background(), &run{id: "r", taskID: 7, profileID: seat.ID}))
	if c.Mcp == nil || !c.Mcp.Orchestration || c.Mcp.Env[goal.EnvSeat] != goal.SupportSeatEnv || c.Mcp.Env["SMIND_RUN_ID"] != "r" {
		t.Fatalf("support seat contract: mcp=%+v", c.Mcp)
	}
	user, err := st.CreateAgentProfile(store.AgentProfile{Name: goal.SupportSeat, Provider: "claude-native"})
	if err != nil {
		t.Fatal(err)
	}
	c = taskrunner.RunContractFrom(reg.withRunContract(context.Background(), &run{id: "r2", taskID: 7, profileID: user.ID}))
	if c.Mcp != nil && c.Mcp.Env[goal.EnvSeat] != "" {
		t.Fatalf("a user profile named like the seat must get no seat env: mcp=%+v", c.Mcp)
	}
}
