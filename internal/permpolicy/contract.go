package permpolicy

import (
	"strings"
	"time"

	"github.com/spacingmind/smind/internal/store"
)

// ContractCommandRule is the rule id recorded when a validator runs a command
// its accepted contract names (#1211).
const ContractCommandRule = "validator-contract-command"

// ContractCommandFloor (#1211) decides whether a command a validation
// contract names may run in the validator's own worktree without asking. It is
// the auto-accept floor (nothing that reaches outside the task, nothing that
// cannot be read, no shell eval) plus every git workflow rule of the engine's
// floor (stash, merge and tag, force push, add -A), because the validator
// never does git workflow. A hit means the command needs the Human: at submit
// the contract is refused, at run time the request asks as before.
func ContractCommandFloor(req Request) (FloorHit, bool) {
	if strings.TrimSpace(req.Worktree) == "" {
		return FloorHit{ID: autoAcceptUnjudg, Reason: "the command has no worktree to run in"}, true
	}
	if req.Tool == "" {
		req.Tool = "Bash"
	}
	if h, ok := AutoAcceptFloor(req); ok {
		return h, true
	}
	if h, ok := CheckFloor(req, splitCommand(req.Command, req.pl().windows)); ok {
		return h, true
	}
	return FloorHit{}, false
}

// ContractAuditRow is the policy audit row for a contract command that ran
// without asking: an allow by ContractCommandRule, so no allow goes unrecorded.
func ContractAuditRow(req Request, why string, now time.Time) store.PolicyAuditRow {
	row := FloorAuditRow(req, FloorHit{ID: ContractCommandRule}, now)
	row.Decision = string(ActionAllow)
	row.Reasons = capRunes(redactorFor(req).String(why), auditMaxReasons)
	return row
}
