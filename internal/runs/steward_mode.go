package runs

import (
	"context"

	"github.com/spacingmind/smind/internal/permpolicy"
	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/taskrunner"
)

// StewardApprover answers a permission ask in Steward Mode (#1334). handled is
// false when the Human must answer (Supervised mode, a request outside the task
// worktree, a Human-only scope, a Steward error, the rate cap). When handled,
// allow and reason are the Steward's answer and the implementation has already
// written it to the policy audit.
type StewardApprover interface {
	Approve(ctx context.Context, req permpolicy.Request, summary string, askedByRule bool) (allow bool, reason string, handled bool)
}

// SetStewardApprover installs the Steward approver; nil removes it, and every
// ask then waits for the Human as in Supervised mode. The mode itself is read
// by the approver per ask, so a switch is live.
func (reg *Registry) SetStewardApprover(a StewardApprover) {
	reg.mu.Lock()
	reg.steward = a
	reg.mu.Unlock()
}

func (reg *Registry) getStewardApprover() StewardApprover {
	reg.mu.Lock()
	a := reg.steward
	reg.mu.Unlock()
	return a
}

// applySteward lets the Steward answer a request that the floor, the saved
// grants and the policy left for the Human. The answer is recorded as a request
// and its resolution (resolution "steward"), no pending channel and no
// notification: the Human sees it in the run log, the audit and the Inbox
// digest, and can override it there. A browser gate card and a remote run's
// request never reach the Steward.
func (d runPermissionDecider) applySteward(ctx context.Context, requestID, summary string, detail *taskrunner.PermissionDetail, options []taskrunner.PermissionOption, askedByRule bool) (string, string, bool) {
	ap := d.reg.getStewardApprover()
	if ap == nil || d.browser || d.r.origin == store.ChatQueueSourceRemote {
		return "", "", false
	}
	req := d.reg.getPolicyEngine().Fill(d.policyRequest(requestID, summary, detail))
	allow, reason, handled := ap.Approve(ctx, req, summary, askedByRule)
	if !handled {
		return "", "", false
	}
	kinds, rule, action := []string{"reject_once", "reject_always"}, "steward-deny", "deny"
	if allow {
		kinds, rule, action = []string{"allow_once"}, "steward-allow", "allow"
	}
	id, ok := firstOptionByKind(options, kinds...)
	if !ok {
		return "", "", false // the provider offered no such option: the Human decides
	}
	info := taskrunner.PolicyInfo{RuleID: rule, Why: reason, Action: action}
	d.reg.record(d.r, taskrunner.Event{
		Type: taskrunner.EventTypePermissionRequest, PermissionRequestID: requestID, PermissionSummary: summary,
		PermissionOptions: options, PermissionDetail: withPolicy(detail, info),
	})
	d.reg.record(d.r, taskrunner.Event{
		Type: taskrunner.EventTypePermissionResolved, PermissionRequestID: requestID, PermissionOptionID: id,
		PermissionResolution: taskrunner.PermissionResolvedBySteward, PermissionRuleID: rule,
	})
	if allow {
		return id, "", true
	}
	return id, "the Steward denied this: " + reason, true
}
