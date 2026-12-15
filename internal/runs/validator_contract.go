package runs

import (
	"encoding/json"
	"fmt"
	"log"
	"slices"
	"strings"
	"time"

	"github.com/spacingmind/smind/internal/permpolicy"
	"github.com/spacingmind/smind/internal/taskrunner"
	"github.com/spacingmind/smind/internal/validation"
)

// applyValidatorContract (#1211): a validator may run, in its own worktree and
// without asking, exactly the commands its open validation's contract names
// (tests, commands, mutations through `smind validation mutate`). It runs after
// the policy engine, so a deny or an explicit `ask` rule still wins, and only
// when the contract floor (permpolicy.ContractCommandFloor) finds nothing that
// reaches outside the task. Anything else continues to the grant, Steward or
// Human path as before.
func (d runPermissionDecider) applyValidatorContract(requestID, summary string, detail *taskrunner.PermissionDetail, options []taskrunner.PermissionOption) (string, bool) {
	if detail == nil || detail.Kind != "execute" {
		return "", false
	}
	if detail.Policy != nil && detail.Policy.RuleID != "" && detail.Policy.Action == string(permpolicy.ActionAsk) {
		// An explicit ask rule is the Human's; the contract never overrides it.
		return "", false
	}
	vals, err := d.reg.st.ListValidationsByValidatorTask(d.r.taskID)
	if err != nil || len(vals) == 0 {
		return "", false
	}
	engine := d.reg.getPolicyEngine()
	req := engine.Fill(d.policyRequest(requestID, summary, detail))
	cmd := strings.TrimSpace(req.Command)
	if cmd == "" || req.Truncated || req.Doubt != "" {
		return "", false
	}
	for _, v := range vals {
		if v.VerdictJSON != "" {
			continue
		}
		rec, err := d.reg.st.GetValidationContract(v.ContractID)
		if err != nil {
			continue
		}
		var c validation.Contract
		if err := json.Unmarshal([]byte(rec.BodyJSON), &c); err != nil {
			continue
		}
		if !slices.Contains(validation.ContractCommands(c, v.TaskID), cmd) {
			continue
		}
		if hit, blocked := permpolicy.ContractCommandFloor(req); blocked {
			log.Printf("runs: run %s task %d: contract command left to ask, floor %s: %s", d.r.id, d.r.taskID, hit.ID, hit.Reason)
			return "", false
		}
		id, ok := firstOptionByKind(options, "allow_once")
		if !ok {
			return "", false
		}
		why := fmt.Sprintf("named by validation %d's contract (v%d)", v.ID, rec.Version)
		if _, err := d.reg.st.AppendPolicyAudit(permpolicy.ContractAuditRow(req, why, time.Now())); err != nil {
			// An allow must never go unrecorded: leave it to the Human.
			log.Printf("runs: contract command audit append failed: %v", err)
			return "", false
		}
		info := taskrunner.PolicyInfo{RuleID: permpolicy.ContractCommandRule, Why: why, Action: string(permpolicy.ActionAllow)}
		d.recordPolicyResolved(requestID, summary, withPolicy(detail, info), options, id, taskrunner.PermissionResolvedByPolicyAllow, permpolicy.ContractCommandRule)
		return id, true
	}
	return "", false
}
