package runs

import (
	"context"
	"fmt"
	"log"
	"strings"
	"time"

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
// draft decision in the Inbox, unless a standing rule of the goal (#1588)
// holds it for a cancel window and then lets it run. Every other call above
// read is logged for the goal and goes on to the usual permission path, which
// still decides it.
// smind's own servers are not classed: the orchestration tools are smind's,
// and the browser has its own gate.

// goalActionClassRule is the rule id a refusal carries on the timeline.
const goalActionClassRule = "goal-action-class"

// goalStandingRuleID is the rule id a call a standing rule held (#1588)
// carries on the timeline.
const goalStandingRuleID = "goal-standing-rule"

// ruleHoldPoll is how often a call a standing rule holds checks its
// cancel_window decision for the Human's answer.
const ruleHoldPoll = time.Second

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
	case "smind", "smind-browser", "smind-fast", "smind-code":
		return ""
	}
	return name
}

// applyGoalActionClass classes an MCP call of a goal run and checks the
// goal's grant. handled means it was decided here: optionID is the reject
// option ("" when the provider offered none), or the allow option of a call a
// standing rule let run (#1588). Otherwise the request continues as before.
func (d runPermissionDecider) applyGoalActionClass(ctx context.Context, requestID, summary string, detail *taskrunner.PermissionDetail, options []taskrunner.PermissionOption) (optionID, denyReason string, handled bool) {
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
		// A standing rule (#1588) for this connection and class holds the
		// call for its cancel window, then lets it run, up to its daily cap.
		if state, allowID, held := d.holdByStandingRule(ctx, g, conn, class, tool, options); held {
			if state == goal.HoldRan {
				row.Outcome = store.OutboundRan
				d.logOutbound(row)
				why := fmt.Sprintf("a standing rule of goal #%d lets %s calls on %s run after a cancel window; the window ended or the Human let it run", goalID, class, conn)
				d.recordPolicyResolved(requestID, summary, withPolicy(detail, taskrunner.PolicyInfo{RuleID: goalStandingRuleID, Why: why, Action: "allow"}), options, allowID, taskrunner.PermissionResolvedByPolicyAllow, goalStandingRuleID)
				return allowID, "", true
			}
			return refuse(store.OutboundCancelled, fmt.Sprintf("%s was held by a standing rule of goal #%d and cancelled in its window; do not retry it", tool, goalID))
		}
		d.raiseDraftDecision(g, tool, class, grant)
		return refuse(store.OutboundDrafted, fmt.Sprintf("%s is a %s call and goal #%d is granted %s up to %s, so it waits as a draft for the Human in the Inbox; do not retry it", tool, class, goalID, conn, grant.Class))
	}
	if class != goal.ClassRead {
		d.logOutbound(row)
	}
	return "", "", false
}

// holdByStandingRule holds a call above the goal's grant under the goal's
// standing rule for its connection and class, if there is one, the provider
// offered an allow option and the rule's daily cap is not reached. It waits
// for the cancel window to end, or for the Human's answer, and returns the
// hold's final state (ran or cancelled) and the allow option. held is false
// when no rule held the call: it then becomes a draft as before.
func (d runPermissionDecider) holdByStandingRule(ctx context.Context, g goal.Goal, conn string, class goal.ActionClass, tool string, options []taskrunner.PermissionOption) (state, allowID string, held bool) {
	rule, ok, err := d.reg.st.MatchStandingRule(g.ID, conn, class)
	if err != nil {
		log.Printf("runs: standing rule for run %s: %v", d.r.id, err)
		return "", "", false
	}
	if !ok {
		return "", "", false
	}
	allowID, ok = firstOptionByKind(options, "allow_once", "allow_always")
	if !ok {
		return "", "", false
	}
	hold, capped, err := d.reg.st.HoldRuleAction(rule, d.r.id, tool)
	if err != nil {
		log.Printf("runs: standing rule hold for run %s: %v", d.r.id, err)
		return "", "", false
	}
	if capped {
		return "", "", false
	}
	return d.waitRuleHold(ctx, hold.ID), allowID, true
}

// waitRuleHold waits until a hold leaves waiting: the Human cancels it or
// lets it run in the Inbox, or its window ends and the daemon lets it run.
// A request that goes away first cancels the hold.
func (d runPermissionDecider) waitRuleHold(ctx context.Context, holdID int64) string {
	for {
		wait := ruleHoldPoll
		h, err := d.reg.st.GetRuleHold(holdID)
		switch {
		case err != nil:
			log.Printf("runs: standing rule hold %d: %v", holdID, err)
		case h.State != goal.HoldWaiting:
			return h.State
		case !time.Now().Before(h.RunAfter):
			fin, err := d.reg.st.FinishRuleHold(holdID, goal.HoldRan, "daemon")
			if err == nil {
				return fin.State
			}
			log.Printf("runs: standing rule hold %d: %v", holdID, err)
		default:
			if until := time.Until(h.RunAfter); until < wait {
				wait = until
			}
		}
		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			timer.Stop()
			if _, err := d.reg.st.FinishRuleHold(holdID, goal.HoldCancelled, "daemon"); err != nil {
				log.Printf("runs: standing rule hold %d: %v", holdID, err)
			}
			return goal.HoldCancelled
		case <-timer.C:
		}
	}
}

// raiseDraftDecision asks the Human, in the Inbox, about a call above the
// goal's grant. The question is built from the tool's name and classes only:
// it never carries the agent's own text.
func (d runPermissionDecider) raiseDraftDecision(g goal.Goal, tool string, class goal.ActionClass, grant goal.Grant) {
	q := goal.TruncateQuestion(fmt.Sprintf("An agent of %q asked to run %s, a %s call. The goal is granted %s up to %s. Approve it as a draft, or reject it?", g.Title, tool, class, grant.Connection, grant.Class))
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
