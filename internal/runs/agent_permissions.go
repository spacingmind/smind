package runs

import (
	"fmt"
	"strings"

	"github.com/spacingmind/smind/internal/permpolicy"
)

func (reg *Registry) RespondAgentPermission(runID, requestID, decision, reason, callerRunID string) (bool, error) {
	if callerRunID == "" || runID == callerRunID {
		return false, fmt.Errorf("a different answering run is required")
	}
	var kind string
	switch decision {
	case "allow":
		kind = "allow_once"
	case "deny":
		kind = "reject_once"
	default:
		return false, fmt.Errorf("decision must be allow or deny")
	}
	r, err := reg.get(runID)
	if err != nil {
		return false, err
	}
	r.mu.Lock()
	pp := r.pendingPermissions[requestID]
	r.mu.Unlock()
	if pp == nil {
		return false, ErrNotFound
	}
	d := runPermissionDecider{reg: reg, r: r}
	if pp.humanOnly || d.reservedForHuman(requestID, pp) {
		return false, fmt.Errorf("this request requires a person")
	}
	return reg.respondPermission(runID, requestID, "", strings.TrimSpace(reason), "run:"+callerRunID, kind)
}

func (pp *pendingPermission) agentOption(kind string) (string, error) {
	id, ok := firstOptionByKind(pp.options, kind)
	if !ok || id == "" {
		return "", fmt.Errorf("request does not offer %s", kind)
	}
	for _, o := range pp.options {
		if o.ID == id && o.Kind != kind {
			return "", fmt.Errorf("ambiguous permission option")
		}
	}
	return id, nil
}

// Recheck the workspace rules in case they changed while the request waited.
// Explain includes workspace scopes even when automatic answers are off.
func (d runPermissionDecider) reservedForHuman(id string, pp *pendingPermission) bool {
	if detail := pp.detail; detail != nil && (detail.Policy != nil && detail.Policy.RuleID != "" ||
		strings.EqualFold(detail.PolicyTool, "AskUserQuestion")) {
		return true
	}
	req := d.policyRequest(id, pp.summary, pp.detail)
	if req.WorkspaceID == 0 || req.Doubt != "" || req.Truncated || strings.EqualFold(req.Tool, "AskUserQuestion") {
		return true
	}
	engine := d.reg.getPolicyEngine()
	if engine == nil {
		return true
	}
	check := engine.Explain(req)
	return !check.Status.Valid || check.Decision.Action == permpolicy.ActionDeny ||
		check.Decision.Action == permpolicy.ActionAsk && check.Decision.RuleID != ""
}
