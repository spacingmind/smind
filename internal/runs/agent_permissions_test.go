package runs

import (
	"testing"

	"github.com/spacingmind/smind/internal/permpolicy"
	"github.com/spacingmind/smind/internal/taskrunner"
)

func TestAgentPermissionDecisionAndAudit(t *testing.T) {
	for _, tt := range []struct{ decision, reason, option, outcome string }{
		{"allow", "", "allow-1", permpolicy.OutcomeAgentAllow},
		{"deny", "try a dry run", "deny-1", permpolicy.OutcomeAgentDeny},
	} {
		t.Run(tt.decision, func(t *testing.T) {
			reg, r, id, _ := policyRun(t, taskrunner.PermissionSettings{}, goTestAllowPolicy, tt.decision == "allow")
			out, req := decideWithReasonAsync(t, runPermissionDecider{reg: reg, r: r}, true)
			delivered, err := reg.RespondAgentPermission(id, req, tt.decision, tt.reason, "parent")
			if err != nil || delivered != (tt.reason != "") {
				t.Fatalf("delivered=%v err=%v", delivered, err)
			}
			if got := <-out; got.optionID != tt.option || got.reason != tt.reason {
				t.Fatalf("provider got %+v", got)
			}
			_, resolved := permEvents(r)
			if len(resolved) != 1 || resolved[0].PermissionActor != "run:parent" || resolved[0].PermissionResolution != taskrunner.PermissionResolvedByAgent {
				t.Fatalf("resolutions %+v", resolved)
			}
			for _, row := range policyAudit(t, reg) {
				if row.RequestID == req && row.Decision == tt.outcome && row.Actor == "run:parent" {
					return
				}
			}
			t.Fatal("missing attributed policy outcome")
		})
	}
}

func TestAgentPermissionHumanOnly(t *testing.T) {
	for _, tt := range []struct {
		name, policy string
		detail       *taskrunner.PermissionDetail
	}{
		{"explicit ask", askNpmPolicy, bashDetail("npm test")},
		{"floor with policy off", "", bashDetail("smind task approve 1")},
		{"question", "", &taskrunner.PermissionDetail{PolicyTool: "AskUserQuestion"}},
		{"floor", "", &taskrunner.PermissionDetail{Policy: &taskrunner.PolicyInfo{RuleID: "no-self-approve", Action: "ask"}}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			reg, r, id, _ := policyRun(t, taskrunner.PermissionSettings{}, tt.policy, tt.policy != "")
			out, req := decideAsync(t, runPermissionDecider{reg: reg, r: r}, tt.detail)
			for _, decision := range []string{"allow", "deny"} {
				if _, err := reg.RespondAgentPermission(id, req, decision, "", "parent"); err == nil {
					t.Fatalf("accepted %s", decision)
				}
			}
			if err := reg.RespondPermission(id, req, "deny-1"); err != nil {
				t.Fatal(err)
			}
			if got := <-out; got != "deny-1" {
				t.Fatal(got)
			}
		})
	}
}

func TestAgentPermissionOnlyOfferedOnceOptions(t *testing.T) {
	for _, kind := range []string{"allow", "reject"} {
		t.Run(kind, func(t *testing.T) {
			pp := pendingPermission{options: []taskrunner.PermissionOption{{ID: "persistent", Kind: kind + "_always"}}}
			if _, err := pp.agentOption(kind + "_once"); err == nil {
				t.Fatal("accepted persistent option")
			}
			pp.options = append(pp.options, taskrunner.PermissionOption{ID: "opaque", Kind: kind + "_once"})
			if id, err := pp.agentOption(kind + "_once"); err != nil || id != "opaque" {
				t.Fatalf("got %q %v", id, err)
			}
			pp.options = append(pp.options, taskrunner.PermissionOption{ID: "opaque", Kind: kind + "_always"})
			if _, err := pp.agentOption(kind + "_once"); err == nil {
				t.Fatal("accepted ambiguous option")
			}
		})
	}
}
