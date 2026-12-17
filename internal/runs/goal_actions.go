package runs

import (
	"fmt"
	"log"
	"strings"
	"unicode/utf8"

	"github.com/spacingmind/smind/internal/goal"
	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/taskrunner"
)

// Goal action classes (#1583) and connection grants (#1584). In a run
// recorded for a goal, every MCP tool call resolves to an action class
// (store.ResolveActionClass), all before AutoAccept, the policy engine or a
// human could allow it. A money or legal call is refused, whatever the goal's
// settings. A call to a connection the goal is not granted is refused. A call
// above the goal's granted class for its connection is refused and becomes a
// draft decision in the Inbox. Every other call above read is logged for the
// goal and goes on to the usual permission path, which still decides it.
// smind's own servers are not classed: the orchestration tools are smind's,
// and the browser has its own gate.

// goalActionClassRule is the rule id a refusal carries on the timeline.
const goalActionClassRule = "goal-action-class"

// mcpToolName returns the MCP tool a request names, if it names one: the
// adapter's exact name for an "mcp" detail, or the tool of a "run mcp__..."
// summary. smind's own servers give "".
func mcpToolName(summary string, detail *taskrunner.PermissionDetail) string {
	name := ""
	switch {
	case detail != nil && detail.Kind == "mcp" && detail.PolicyTool != "":
		name = detail.PolicyTool
	default:
		rest, ok := strings.CutPrefix(summary, "run ")
		if !ok {
			return ""
		}
		tool, _, _ := strings.Cut(rest, " ")
		if !strings.HasPrefix(tool, "mcp__") {
			return ""
		}
		name = tool
	}
	switch server, _ := goal.SplitMCPTool(name); server {
	case "smind", "smind-browser":
		return ""
	}
	return name
}

// applyGoalActionClass classes an MCP call of a goal run and checks the
// goal's grant. handled means it was refused: optionID is the reject option
// ("" when the provider offered none). Otherwise the request continues as
// before.
func (d runPermissionDecider) applyGoalActionClass(requestID, summary string, detail *taskrunner.PermissionDetail, options []taskrunner.PermissionOption) (optionID, denyReason string, handled bool) {
	if d.browser {
		return "", "", false
	}
	tool := mcpToolName(summary, detail)
	if tool == "" {
		return "", "", false
	}
	goalID, ok, err := d.reg.st.GoalForRun(d.r.id)
	if err != nil {
		log.Printf("runs: goal action class for run %s: %v", d.r.id, err)
		return "", "", false
	}
	if !ok {
		return "", "", false
	}
	class, _, err := d.reg.st.ResolveActionClass(tool)
	if err != nil {
		// The table cannot be read: treat the call as the highest class.
		log.Printf("runs: goal action class for run %s: %v", d.r.id, err)
		class = goal.ClassLegal
	}
	conn := goal.ConnectionOf(tool)
	row := store.OutboundAction{
		GoalID: goalID, RunID: d.r.id, Seat: d.seatName(), Tool: tool, Class: class,
		Target: conn, Summary: summary, Outcome: store.OutboundAsked,
	}
	refuse := func(outcome store.OutboundOutcome, why string) (string, string, bool) {
		row.Outcome = outcome
		d.logOutbound(row)
		id, _ := firstOptionByKind(options, "reject_once", "reject_always")
		if id == "" {
			return "", "", true
		}
		d.recordPolicyResolved(requestID, summary, withPolicy(detail, taskrunner.PolicyInfo{RuleID: goalActionClassRule, Why: why, Action: "deny"}), options, id, taskrunner.PermissionResolvedByPolicyDeny, goalActionClassRule)
		return id, "goal action class: " + why, true
	}
	if class.RefusedForAgents() {
		return refuse(store.OutboundRefused, fmt.Sprintf("%s is a %s call; agents never make money or legal calls for a goal", tool, class))
	}
	// The goal's grant (#1584) is the permission check: a connection the goal
	// does not list is refused, and a call above its granted class becomes a
	// draft decision in the Inbox instead of running.
	g, err := d.reg.st.GetGoal(goalID)
	if err != nil {
		log.Printf("runs: goal grant for run %s: %v", d.r.id, err)
		return refuse(store.OutboundRefused, fmt.Sprintf("the grants of goal #%d cannot be read, so %s is refused", goalID, tool))
	}
	grant, ok := goal.GrantFor(g.Connections, conn)
	if !ok {
		name := conn
		if name == "" {
			name = "no connection smind can name"
		}
		return refuse(store.OutboundRefused, fmt.Sprintf("%s uses %s, which goal #%d is not granted; only the Human grants connections", tool, name, goalID))
	}
	if class.Above(grant.Class) {
		d.raiseDraftDecision(g, tool, class, grant)
		return refuse(store.OutboundDrafted, fmt.Sprintf("%s is a %s call and goal #%d is granted %s up to %s, so it waits as a draft for the Human in the Inbox; do not retry it", tool, class, goalID, conn, grant.Class))
	}
	if class != goal.ClassRead {
		d.logOutbound(row)
	}
	return "", "", false
}

// raiseDraftDecision asks the Human, in the Inbox, about a call above the
// goal's grant. The question is built from the tool's name and classes only:
// it never carries the agent's own text.
func (d runPermissionDecider) raiseDraftDecision(g goal.Goal, tool string, class goal.ActionClass, grant goal.Grant) {
	q := fmt.Sprintf("An agent of %q asked to run %s, a %s call. The goal is granted %s up to %s. Approve it as a draft, or reject it?", g.Title, tool, class, grant.Connection, grant.Class)
	for len(q) > goal.QuestionMaxBytes {
		_, size := utf8.DecodeLastRuneInString(q)
		q = q[:len(q)-size]
	}
	if _, err := d.reg.st.RaiseGoalDecision(g.ID, goal.NewDecision{Kind: goal.DecisionDraftApproval, Question: q}, "daemon"); err != nil {
		log.Printf("runs: goal %d draft decision: %v", g.ID, err)
	}
}

func (d runPermissionDecider) logOutbound(a store.OutboundAction) {
	if _, err := d.reg.st.RecordOutboundAction(a); err != nil {
		log.Printf("runs: outbound action log for run %s: %v", d.r.id, err)
	}
}

// seatName is the run's agent profile name, "" when it has none.
func (d runPermissionDecider) seatName() string {
	if d.r.profileID == 0 {
		return ""
	}
	p, err := d.reg.st.GetAgentProfile(d.r.profileID)
	if err != nil {
		return ""
	}
	return p.Name
}
