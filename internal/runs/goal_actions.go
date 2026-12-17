package runs

import (
	"fmt"
	"log"
	"strings"

	"github.com/spacingmind/smind/internal/goal"
	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/taskrunner"
)

// Goal action classes (#1583). In a run recorded for a goal, every MCP tool
// call resolves to an action class (store.ResolveActionClass). A money or
// legal call is refused before AutoAccept, the policy engine or a human could
// allow it, whatever the goal's settings; every other call above read is
// logged for the goal and goes on to the usual permission path, which still
// decides it. smind's own servers are not classed: the orchestration tools
// are smind's, and the browser has its own gate.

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

// applyGoalActionClass classes an MCP call of a goal run. handled means it
// was refused: optionID is the reject option ("" when the provider offered
// none). Otherwise the request continues as before.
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
	if class == goal.ClassRead {
		return "", "", false
	}
	server, _ := goal.SplitMCPTool(tool)
	row := store.OutboundAction{
		GoalID: goalID, RunID: d.r.id, Seat: d.seatName(), Tool: tool, Class: class,
		Target: server, Summary: summary, Outcome: store.OutboundAsked,
	}
	if !class.RefusedForAgents() {
		d.logOutbound(row)
		return "", "", false
	}
	row.Outcome = store.OutboundRefused
	d.logOutbound(row)
	why := fmt.Sprintf("%s is a %s call; agents never make money or legal calls for a goal", tool, class)
	id, _ := firstOptionByKind(options, "reject_once", "reject_always")
	if id == "" {
		return "", "", true
	}
	d.recordPolicyResolved(requestID, summary, withPolicy(detail, taskrunner.PolicyInfo{RuleID: goalActionClassRule, Why: why, Action: "deny"}), options, id, taskrunner.PermissionResolvedByPolicyDeny, goalActionClassRule)
	return id, "goal action class: " + why, true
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
