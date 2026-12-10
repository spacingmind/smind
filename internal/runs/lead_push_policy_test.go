package runs

import (
	"context"
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/taskrunner"
)

// leadPushPolicy is the opt-in rule a Human puts in the policy file
// (permpolicy.Template, ADR-0047 §2): a Lead seat pushes its own task branch to
// origin, never forced, from inside its own worktree.
const leadPushPolicy = `version: 1
rules:
  - id: lead-push-own-branch
    action: allow
    why: A Lead pushes its own task branch, never forced
    match:
      seats: [lead, lead-claude-s]
      tool: Bash
      command:
        argv0: git
        subcommand: push
        args:
          allow_only: ["origin", "{taskBranch}"]
          deny_flags: ["-f", "--force", "--force-with-lease", "--delete", "--mirror", "--all", "--tags"]
      paths:
        within: ["{worktree}"]
`

func leadPushRun(t *testing.T, seat string) (*Registry, *run, *pendingCounter, string) {
	t.Helper()
	reg, r, _, n := policyRun(t, taskrunner.PermissionSettings{}, leadPushPolicy, true)
	p, err := reg.st.CreateAgentProfile(store.AgentProfile{Name: seat, Provider: "glm"})
	if err != nil {
		t.Fatal(err)
	}
	r.mu.Lock()
	r.profileID = p.ID
	r.mu.Unlock()
	task, err := reg.st.GetTask(r.taskID)
	if err != nil || task.Branch == nil || *task.Branch == "" {
		t.Fatalf("task branch: %v %v", task.Branch, err)
	}
	reg.SetPermissionTimeout(30 * time.Millisecond)
	reg.SetHoldOnAskTimeout(false)
	return reg, r, n, *task.Branch
}

// TestLeadSeat_GitPushOwnBranch_NoHuman: a Lead seat's push of its own task
// branch - explicit, or through HEAD - is answered by the standing rule: no
// card, no notification.
func TestLeadSeat_GitPushOwnBranch_NoHuman(t *testing.T) {
	t.Parallel()
	for _, seat := range []string{"lead", "lead-claude-s"} {
		reg, r, n, branch := leadPushRun(t, seat)
		d := runPermissionDecider{reg: reg, r: r}
		cmds := []string{"git push origin " + branch, "git push origin HEAD", "git push -u origin HEAD"}
		for _, cmd := range cmds {
			got, err := d.DecideDetailed(context.Background(), "run Bash", bashDetail(cmd), allowDenyOptions)
			if err != nil || got != "allow-1" {
				t.Fatalf("%s: %q = %q, %v; want allow-1", seat, cmd, got, err)
			}
		}
		if pendingCount(r) != 0 || n.pending.Load() != 0 {
			t.Fatalf("%s: pending %d, notifications %d; want none", seat, pendingCount(r), n.pending.Load())
		}
		_, resolved := permEvents(r)
		if len(resolved) != len(cmds) {
			t.Fatalf("%s: resolved = %+v", seat, resolved)
		}
		for _, e := range resolved {
			if e.PermissionRuleID != "lead-push-own-branch" {
				t.Fatalf("%s: resolved = %+v", seat, resolved)
			}
		}
	}
}

// TestLeadSeat_GitPushOtherBranchOrTag_StillAsks: everything beyond the narrow
// rule still goes to a human (ask) or is denied by the floor; nothing auto-allows.
func TestLeadSeat_GitPushOtherBranchOrTag_StillAsks(t *testing.T) {
	t.Parallel()
	reg, r, _, branch := leadPushRun(t, "lead-claude-s")
	d := runPermissionDecider{reg: reg, r: r}
	for _, cmd := range []string{
		"git push origin some-other-branch",
		"git push origin develop",
		"git push origin " + branch + ":develop",
		"git push origin main",
		"git push origin master",
		"git push origin v1.2.3 --tags",
		"git push origin refs/tags/v1",
		"git push --tags",
		"git push --force origin " + branch,
		"git push --force-with-lease origin " + branch,
		"git push origin +" + branch,
		"git push origin --delete " + branch,
		// HEAD forms now resolve to the task branch and are allowed; a bare
		// push has no upstream in this worktree, so it still asks (see the
		// push resolution tests in internal/permpolicy).
		"git push",
		"git push upstream " + branch,
		"cd /tmp && git push origin " + branch,
		"git -C /tmp push origin " + branch,
	} {
		got, err := d.DecideDetailed(context.Background(), "run Bash", bashDetail(cmd), allowDenyOptions)
		if err != nil || got == "allow-1" {
			t.Fatalf("%q = %q, %v; must not be auto-allowed", cmd, got, err)
		}
	}
	_, resolved := permEvents(r)
	for _, e := range resolved {
		if e.PermissionResolution == taskrunner.PermissionResolvedByPolicyAllow {
			t.Fatalf("a rule allowed one of the commands: %+v", e)
		}
	}

	// Another seat with the same command is not covered by a Lead rule.
	reg2, r2, _, branch2 := leadPushRun(t, "peer-sonnet")
	got, err := (runPermissionDecider{reg: reg2, r: r2}).DecideDetailed(context.Background(), "run Bash", bashDetail("git push origin "+branch2), allowDenyOptions)
	if err != nil || got == "allow-1" {
		t.Fatalf("peer seat push = %q, %v; must ask", got, err)
	}
}
