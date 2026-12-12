package runs

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/permpolicy"
	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/taskrunner"
)

// Exercise the real provider-detail -> policy engine -> Steward path. The
// display text deliberately disagrees with PolicyCommand: only the raw input
// may decide or appear in the policy audit.
func TestStewardPublishEvaluatesRawPolicyCommand(t *testing.T) {
	reg, r, runID, calls, wsID := stewardRun(t, store.ModeSteward, allowJudge)
	if err := reg.st.SetWorkspaceDefaultBase(wsID, "develop"); err != nil {
		t.Fatal(err)
	}
	if err := reg.st.SetTaskBase(r.taskID, "other-base", ""); err != nil {
		t.Fatal(err)
	}
	task, err := reg.st.GetTask(r.taskID)
	if err != nil || task.Branch == nil {
		t.Fatalf("task branch: %v", err)
	}
	d := runPermissionDecider{reg: reg, r: r}
	branch := *task.Branch
	for _, cmd := range []string{
		"git push origin " + branch,
		"git push -u origin HEAD",
		"gh pr create --base develop --head " + branch + " --title x",
		"git ls-tree origin/develop plugin-examples/",
		`for d in plan verify; do echo "== $d"; head -5 .claude/skills/$d/SKILL.md; done`,
	} {
		detail := &taskrunner.PermissionDetail{Kind: "execute", Command: "display only", PolicyCommand: cmd}
		if got, err := d.DecideDetailed(context.Background(), "run Bash", detail, allowDenyOptions); err != nil || got != "allow-1" {
			t.Fatalf("%q: %q, %v", cmd, got, err)
		}
		rows := policyAudit(t, reg)
		reqs, _ := permEvents(r)
		requestID := reqs[len(reqs)-1].PermissionRequestID
		want := permpolicy.Normalize(d.policyRequest(requestID, "run Bash", detail))
		// The engine resolves HEAD to the task branch before matching rules
		// and auditing, while the Steward's audit retains the raw command.
		if cmd == "git push -u origin HEAD" {
			want = "git push origin " + branch
		}
		found := false
		for _, row := range rows {
			if row.RequestID == requestID && row.Decision == "ask" && row.Target == want {
				found = true
			}
		}
		if !found {
			t.Fatalf("raw engine ask missing for %q: %+v", cmd, rows)
		}
	}
	judged := calls.Load()
	// An innocuous display string cannot disguise a floor deny.
	detail := &taskrunner.PermissionDetail{Kind: "execute", Command: "git push origin " + branch, PolicyCommand: "git push --force origin " + branch}
	if got, err := d.DecideDetailed(context.Background(), "run Bash", detail, allowDenyOptions); err != nil || got != "deny-1" || calls.Load() != judged {
		t.Fatalf("force push bypassed floor: %q, %v, calls=%d", got, err, calls.Load())
	}
	denied := false
	for _, row := range policyAudit(t, reg) {
		if row.Decision == "deny" && strings.Contains(row.Target, "git push --force") && row.RuleID == "no-force-push" {
			denied = true
		}
	}
	if !denied {
		t.Fatal("raw force push was not traced to the floor audit")
	}
	// Another branch stays pending, with no Steward judgement; deny it as a
	// Human to drain the decider rather than waiting for its timeout.
	reg.SetPermissionTimeout(time.Hour)
	out, id := decideAsync(t, d, &taskrunner.PermissionDetail{Kind: "execute", Command: "git push origin " + branch, PolicyCommand: "git push origin " + branch + "-v2"})
	if calls.Load() != judged {
		t.Fatal("another branch reached the Steward")
	}
	if err := reg.RespondPermission(runID, id, "deny-1"); err != nil {
		t.Fatal(err)
	}
	if got := <-out; got != "deny-1" {
		t.Fatalf("other branch: %q", got)
	}
}
