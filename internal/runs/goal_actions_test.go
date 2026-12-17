package runs

import (
	"context"
	"strings"
	"testing"

	"github.com/spacingmind/smind/internal/goal"
	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/taskrunner"
)

// goalActionRun is a started run recorded for a fresh goal granted conns.
func goalActionRun(t *testing.T, perm taskrunner.PermissionSettings, conns ...string) (*Registry, *run, int64, *pendingCounter) {
	t.Helper()
	reg, r, runID, n := policyRun(t, perm, "-", false)
	g, err := reg.st.CreateGoal(nil, goal.Fields{Title: "Grow signups", Connections: conns})
	if err != nil {
		t.Fatal(err)
	}
	if err := reg.st.RecordGoalRun(runID, g.ID, r.taskID); err != nil {
		t.Fatal(err)
	}
	return reg, r, g.ID, n
}

func mcpDetail(tool string) *taskrunner.PermissionDetail {
	return &taskrunner.PermissionDetail{Kind: "mcp", PolicyTool: tool}
}

// TestActionClass_MoneyAlwaysRefused: a money call of a goal run is refused,
// even when the run auto-accepts every prompt and the Human's class table
// says nothing, and the refusal is logged for the goal.
func TestActionClass_MoneyAlwaysRefused(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		summary string
		detail  *taskrunner.PermissionDetail
	}{
		"claude name": {"run mcp__stripe__create_payment", nil},
		"acp name":    {"run stripe.create_payment", mcpDetail("stripe.create_payment")},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			// Even a goal granted stripe at its highest grantable class.
			reg, r, goalID, n := goalActionRun(t, taskrunner.PermissionSettings{AutoAccept: true}, "stripe=publish")
			d := runPermissionDecider{reg: reg, r: r}
			got, reason, err := d.DecideDetailedWithReason(context.Background(), tc.summary, tc.detail, allowDenyOptions)
			if err != nil || got != "deny-1" {
				t.Fatalf("Decide = %q, %v; want deny-1", got, err)
			}
			if !strings.Contains(reason, "money") {
				t.Fatalf("reason = %q, want it to name the money class", reason)
			}
			_, resolved := permEvents(r)
			if len(resolved) != 1 || resolved[0].PermissionResolution != taskrunner.PermissionResolvedByPolicyDeny || resolved[0].PermissionRuleID != goalActionClassRule {
				t.Fatalf("resolved = %+v", resolved)
			}
			if pendingCount(r) != 0 || n.pending.Load() != 0 {
				t.Fatalf("a refused money call parked or notified")
			}
			log, err := reg.st.ListOutboundActions(goalID, 0)
			if err != nil || len(log) != 1 || log[0].Class != goal.ClassMoney || log[0].Outcome != store.OutboundRefused {
				t.Fatalf("outbound log = %+v, %v", log, err)
			}
		})
	}
}

// A Human's row cannot lift the refusal for a legal call either: setting a
// tool to legal refuses it, and setting it lower lets it go on to the usual
// path.
func TestActionClass_TableRowDecides(t *testing.T) {
	t.Parallel()
	reg, r, goalID, _ := goalActionRun(t, taskrunner.PermissionSettings{AutoAccept: true}, "acme")
	if _, err := reg.st.SetActionClass("mcp__acme__*", goal.ClassRead, "local"); err != nil {
		t.Fatal(err)
	}
	d := runPermissionDecider{reg: reg, r: r}
	if got, _, err := d.DecideDetailedWithReason(context.Background(), "run mcp__acme__frobnicate", nil, allowDenyOptions); err != nil || got != "allow-1" {
		t.Fatalf("read row: Decide = %q, %v; want auto-accept's allow-1", got, err)
	}
	if log, _ := reg.st.ListOutboundActions(goalID, 0); len(log) != 0 {
		t.Fatalf("a read call was logged: %+v", log)
	}
	if _, err := reg.st.SetActionClass("mcp__acme__frobnicate", goal.ClassLegal, "local"); err != nil {
		t.Fatal(err)
	}
	if got, _, err := d.DecideDetailedWithReason(context.Background(), "run mcp__acme__frobnicate", nil, allowDenyOptions); err != nil || got != "deny-1" {
		t.Fatalf("legal row: Decide = %q, %v; want deny-1", got, err)
	}
}

// TestOutboundLog_RecordsSend: a private send of a goal run is logged with its
// goal, tool, class, target and summary, and still goes on to the usual path
// (here the run's AutoAccept).
func TestOutboundLog_RecordsSend(t *testing.T) {
	t.Parallel()
	reg, r, goalID, _ := goalActionRun(t, taskrunner.PermissionSettings{AutoAccept: true}, "gmail=send_private")
	d := runPermissionDecider{reg: reg, r: r}
	got, _, err := d.DecideDetailedWithReason(context.Background(), "run mcp__gmail__send_email", nil, allowDenyOptions)
	if err != nil || got != "allow-1" {
		t.Fatalf("Decide = %q, %v; want allow-1 from AutoAccept", got, err)
	}
	log, err := reg.st.ListOutboundActions(goalID, 0)
	if err != nil || len(log) != 1 {
		t.Fatalf("outbound log = %+v, %v", log, err)
	}
	a := log[0]
	if a.GoalID != goalID || a.RunID != r.id || a.Tool != "mcp__gmail__send_email" || a.Class != goal.ClassSendPrivate ||
		a.Target != "gmail" || a.Summary != "run mcp__gmail__send_email" || a.Outcome != store.OutboundAsked {
		t.Fatalf("row = %+v", a)
	}
}

// A run with no goal, and smind's own servers, are not classed.
func TestActionClass_OnlyGoalRunsAndForeignServers(t *testing.T) {
	t.Parallel()
	reg, r, _, _ := policyRun(t, taskrunner.PermissionSettings{AutoAccept: true}, "-", false)
	d := runPermissionDecider{reg: reg, r: r}
	if got, _, err := d.DecideDetailedWithReason(context.Background(), "run mcp__stripe__create_payment", nil, allowDenyOptions); err != nil || got != "allow-1" {
		t.Fatalf("no goal: Decide = %q, %v; want allow-1", got, err)
	}
	for _, s := range []string{"run mcp__smind__task_new", "run mcp__smind-browser__browser_open", "run Bash ls"} {
		if mcpToolName(s, nil) != "" {
			t.Errorf("mcpToolName(%q) classed a tool it should leave alone", s)
		}
	}
}

// TestGrant_UngrantedConnectionRefused: a goal run's call to a connection the
// goal does not list is refused, even a read, and even with AutoAccept on.
func TestGrant_UngrantedConnectionRefused(t *testing.T) {
	t.Parallel()
	reg, r, goalID, n := goalActionRun(t, taskrunner.PermissionSettings{AutoAccept: true}, "gmail=send_private")
	d := runPermissionDecider{reg: reg, r: r}
	for _, summary := range []string{"run mcp__slack__search_messages", "run mcp__slack__slack_post_message"} {
		got, reason, err := d.DecideDetailedWithReason(context.Background(), summary, nil, allowDenyOptions)
		if err != nil || got != "deny-1" {
			t.Fatalf("%s: Decide = %q, %v; want deny-1", summary, got, err)
		}
		if !strings.Contains(reason, "not granted") {
			t.Fatalf("%s: reason = %q, want it to say the connection is not granted", summary, reason)
		}
	}
	if pendingCount(r) != 0 || n.pending.Load() != 0 {
		t.Fatal("a refused call parked or notified")
	}
	log, _ := reg.st.ListOutboundActions(goalID, 0)
	if len(log) != 2 || log[0].Outcome != store.OutboundRefused || log[0].Target != "slack" {
		t.Fatalf("outbound log = %+v", log)
	}
	// A granted read runs on (here by AutoAccept) and is not logged.
	if got, _, err := d.DecideDetailedWithReason(context.Background(), "run mcp__gmail__search_threads", nil, allowDenyOptions); err != nil || got != "allow-1" {
		t.Fatalf("granted read: Decide = %q, %v; want allow-1", got, err)
	}
}

// TestGrant_AboveClassBecomesDraft: a call above the goal's granted class for
// its connection does not run; it waits as a draft decision in the Inbox.
func TestGrant_AboveClassBecomesDraft(t *testing.T) {
	t.Parallel()
	reg, r, goalID, _ := goalActionRun(t, taskrunner.PermissionSettings{AutoAccept: true}, "gmail=draft")
	d := runPermissionDecider{reg: reg, r: r}
	got, reason, err := d.DecideDetailedWithReason(context.Background(), "run mcp__gmail__send_email", nil, allowDenyOptions)
	if err != nil || got != "deny-1" {
		t.Fatalf("Decide = %q, %v; want deny-1", got, err)
	}
	if !strings.Contains(reason, "draft") {
		t.Fatalf("reason = %q, want it to say the call waits as a draft", reason)
	}
	decs, err := reg.st.ListGoalDecisions(goalID)
	if err != nil || len(decs) != 1 || decs[0].Kind != goal.DecisionDraftApproval || !strings.Contains(decs[0].Question, "mcp__gmail__send_email") {
		t.Fatalf("decisions = %+v, %v; want one draft approval naming the call", decs, err)
	}
	log, _ := reg.st.ListOutboundActions(goalID, 0)
	if len(log) != 1 || log[0].Outcome != store.OutboundDrafted || log[0].Class != goal.ClassSendPrivate {
		t.Fatalf("outbound log = %+v", log)
	}
	// Within the grant, a draft goes on to the usual path.
	if got, _, err := d.DecideDetailedWithReason(context.Background(), "run mcp__gmail__create_draft", nil, allowDenyOptions); err != nil || got != "allow-1" {
		t.Fatalf("draft within the grant: Decide = %q, %v; want allow-1", got, err)
	}
}
