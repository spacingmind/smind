package runs

import (
	"log"
	"time"

	"github.com/spacingmind/smind/internal/permpolicy"
	"github.com/spacingmind/smind/internal/taskrunner"
)

// autoAcceptFloor is the one gate in front of every auto-accept path (the ACP
// toggle and a provider's synthetic auto-accept mode, whatever the seat): a
// request that reaches outside the task is never auto-approved. It returns the
// floor hit and, on a hit, records it (the run log and policy audit) so the
// request can continue to the policy engine or the human.
//
// With the engine on, the engine's own Evaluate audits the request afterwards
// (a floor hit is a deny there); with the engine off or absent the hit is
// audited here, and the request parks for the human.
func (d runPermissionDecider) autoAcceptFloor(requestID, summary string, detail *taskrunner.PermissionDetail) (permpolicy.FloorHit, bool) {
	engine := d.reg.getPolicyEngine()
	req := engine.Fill(d.policyRequest(requestID, summary, detail))
	hit, ok := permpolicy.AutoAcceptFloor(req)
	if !ok {
		return hit, false
	}
	log.Printf("runs: run %s task %d seat %q: auto-accept floor %s: %s", d.r.id, d.r.taskID, req.Seat, hit.ID, hit.Reason)
	if engine == nil || !engine.Status().Enabled {
		if _, err := d.reg.st.AppendPolicyAudit(permpolicy.FloorAuditRow(req, hit, time.Now())); err != nil {
			log.Printf("runs: auto-accept floor audit append failed: %v", err)
		}
	}
	return hit, true
}

// floorInfo is the policy footprint a floor-asked request carries on its
// permission_request event, so the run log and the card say why it asked.
func floorInfo(hit permpolicy.FloorHit) taskrunner.PolicyInfo {
	return taskrunner.PolicyInfo{RuleID: hit.ID, Why: "auto-accept floor: " + hit.Reason, Action: string(permpolicy.ActionAsk)}
}

// recordPolicyOutcome writes the later human or timeout resolution of an
// escalated ask: through the engine when there is one, else straight to the
// audit, so a floor-asked request (engine off) still gets its outcome row.
func (d runPermissionDecider) recordPolicyOutcome(req permpolicy.Request, outcome string) {
	d.recordPolicyOutcomeBy(req, outcome, "")
}

func (d runPermissionDecider) recordPolicyOutcomeBy(req permpolicy.Request, outcome, actor string) {
	if e := d.reg.getPolicyEngine(); e != nil {
		e.RecordOutcomeBy(req, outcome, actor)
	}
}
