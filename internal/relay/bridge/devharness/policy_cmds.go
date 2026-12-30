package main

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/spacingmind/smind/internal/store"
)

// seedAudit handles seed-audit <taskId> <n>: appends n fake policy_audit rows
// (a rotating mix of decisions and rule ids, one empty rule id, one 300-char
// target). The stage writes the policy file and config.yaml itself, like
// 75-plugins.mjs does: config.yaml must hold steward.policy.enabled: true and
// $SMIND_HOME/steward/policy.yaml two rules (e.g. git-status allow, deny-force-push
// deny) for policy.get to answer.
func (h *harness) seedAudit(args []string) (map[string]any, error) {
	if err := need(args, 2, "seed-audit <taskId> <n>"); err != nil {
		return nil, err
	}
	taskID, err := strconv.ParseInt(args[0], 10, 64)
	if err != nil {
		return nil, fmt.Errorf("bad taskId %q", args[0])
	}
	n, err := strconv.Atoi(args[1])
	if err != nil || n < 1 || n > 500 {
		return nil, errors.New("seed-audit: n must be 1..500")
	}
	if _, err := h.store.GetTask(taskID); err != nil {
		return nil, err
	}
	type spec struct{ decision, rule, tool, target string }
	specs := []spec{
		{"allow", "git-status", "execute", "git status"},
		{"deny", "deny-force-push", "execute", "git push --force origin main"},
		{"ask", "", "execute", "npm install left-pad"},
		{"ask_human_allow", "", "execute", "make deploy"},
		{"ask_timeout_deny", "", "execute", "rm -rf build"},
		{"allow", "git-status", "execute", "git status --short"},
		{"deny", "deny-force-push", "execute", "git push -f"},
		{"ask", "git-status", "edit", "docs/" + strings.Repeat("very-long-segment/", 16) + "file.md"},
	}
	// A 300-char target on the first row of the second lap would be easy to
	// miss in a short seed, so one of the first rows carries it.
	specs[2].target = strings.Repeat("x", 300)
	base := time.Now().UTC().Add(-time.Duration(n) * time.Minute)
	last := int64(0)
	for i := 0; i < n; i++ {
		s := specs[i%len(specs)]
		id, err := h.store.AppendPolicyAudit(store.PolicyAuditRow{
			CreatedAt: base.Add(time.Duration(i) * time.Minute), TaskID: taskID,
			RunID: "seed-run", RequestID: fmt.Sprintf("seed-req-%d", i), Seat: "coder",
			Tool: s.tool, Target: s.target, Decision: s.decision, RuleID: s.rule,
			PolicySha: "seedpolicysha", Reasons: "seeded by the dev harness", LatencyMs: int64(2 + i%7),
		})
		if err != nil {
			return nil, err
		}
		last = id
	}
	return map[string]any{"taskId": taskID, "rows": n, "lastId": last}, nil
}
