package runs

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/permpolicy"
	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/taskrunner"
)

func TestPolicy_OpenCodeSeat_EquivalentToClaudeSeat(t *testing.T) {
	t.Parallel()
	cmd := "git status " + strings.Repeat(" ", 3000) + "; git log -1"
	for _, seat := range []struct{ name, provider string }{{"lead-oc-iceman", "opencode"}, {"lead-claude", "claude-native"}} {
		t.Run(seat.name, func(t *testing.T) {
			reg, r, d := leadSeatRun(t, seat.name, seat.provider, leadReadOnlyPolicy)
			for _, suffix := range []string{"", "; git stash"} {
				full := cmd + suffix
				detail := taskrunner.BuildPermissionDetail(*taskWorktree(t, reg, r), acpCall(t, "execute", map[string]any{"command": full}))
				if seat.provider == "claude-native" {
					// Native Bash's raw-command boundary; actual adapter equivalence
					// is exercised in TestACP_OpenCode_LongCommand_FullTextReachesPolicy.
					detail = &taskrunner.PermissionDetail{Kind: "execute", PolicyCommand: full}
				}
				want := "allow-1"
				if suffix != "" {
					want = "deny-1"
				}
				ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
				got, err := d.DecideDetailed(ctx, "run Bash", detail, allowDenyOptions)
				cancel()
				if err != nil || got != want {
					t.Fatalf("suffix %q: got %q, %v; want %s", suffix, got, err, want)
				}
			}
			rows := policyAudit(t, reg)
			if len(rows) != 2 {
				t.Fatalf("audit rows = %+v", rows)
			}
			var allowed, denied bool
			for _, row := range rows {
				allowed = allowed || row.Decision == "allow" && row.RuleID == "lead-git-readonly,lead-git-log"
				denied = denied || row.Decision == "deny" && row.RuleID == "no-stash"
			}
			if !allowed || !denied || pendingCount(r) != 0 {
				t.Fatalf("expected rule allow and suffix floor deny without human: %+v", rows)
			}
		})
	}
}

func TestPolicyAudit_TruncatedCommand_ReasonKept(t *testing.T) {
	t.Parallel()
	reg, r, d := leadSeatRun(t, "lead-oc-iceman", "opencode", leadReadOnlyPolicy)
	visible := "git status --short; git log …"
	raw, _ := json.Marshal(map[string]any{"toolCallId": "missing", "kind": "execute", "title": visible})
	detail := taskrunner.BuildPermissionDetail(*taskWorktree(t, reg, r), raw)
	out, reqID := decideAsync(t, d, detail)
	rows := policyAudit(t, reg)
	if err := reg.RespondPermission(r.id, reqID, "deny-1"); err != nil {
		t.Fatal(err)
	}
	if got := <-out; got != "deny-1" {
		t.Fatalf("got %q", got)
	}
	if len(rows) != 1 || rows[0].Decision != string(permpolicy.ActionAsk) || !strings.Contains(rows[0].Reasons, "command truncated by provider") {
		t.Fatalf("audit lost truncation reason: %+v", rows)
	}
	reqs, _ := permEvents(r)
	if len(reqs) != 1 || reqs[0].PermissionDetail == nil || reqs[0].PermissionDetail.Command != visible {
		t.Fatalf("run log lost visible command: %+v", reqs)
	}
}

// A rule a Human writes once: any lead may run these read-only git commands.
const leadReadOnlyPolicy = `version: 1
rules:
  - id: lead-git-readonly
    action: allow
    why: read-only git
    match:
      seats: [lead]
      tool: Bash
      command:
        argv0: git
        subcommand: status
      paths:
        within: ["{worktree}"]
  - id: lead-git-log
    action: allow
    why: read-only git
    match:
      seats: [lead]
      tool: Bash
      command:
        argv0: git
        subcommand: log
      paths:
        within: ["{worktree}"]
  - id: lead-git-diff
    action: allow
    why: read-only git
    match:
      seats: [lead]
      tool: Bash
      command:
        argv0: git
        subcommand: diff
      paths:
        within: ["{worktree}"]
`

const acpCompound = "git status --short; git log -3 --oneline; git diff --stat"

func acpCall(t *testing.T, kind string, raw map[string]any) json.RawMessage {
	t.Helper()
	m := map[string]any{"toolCallId": "tc-1", "title": "run", "rawInput": raw}
	if kind != "" {
		m["kind"] = kind
	}
	b, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func leadSeatRun(t *testing.T, name, provider, policy string) (*Registry, *run, runPermissionDecider) {
	t.Helper()
	reg, r, _, _ := policyRun(t, taskrunner.PermissionSettings{}, policy, true)
	p, err := reg.st.CreateAgentProfile(store.AgentProfile{Name: name, Provider: provider})
	if err != nil {
		t.Fatal(err)
	}
	r.profileID = p.ID
	return reg, r, runPermissionDecider{reg: reg, r: r}
}

// The real flow: ACP tool call JSON -> detail -> decider -> engine -> audit.
// An agy and an OpenCode lead (profile names that are not "lead") run the
// compound command, a role rule allows it, and the audit row has a TARGET.
func TestPolicyAudit_ShowsTargetForACPShell(t *testing.T) {
	t.Parallel()
	cases := []struct {
		seat, provider string
		raw            map[string]any
	}{
		{"lead-agy-sonnet", "antigravity", map[string]any{"CommandLine": acpCompound}},
		{"lead-oc-iceman", "opencode", map[string]any{"command": acpCompound, "description": "state"}},
	}
	for _, tc := range cases {
		t.Run(tc.seat, func(t *testing.T) {
			t.Parallel()
			reg, r, d := leadSeatRun(t, tc.seat, tc.provider, leadReadOnlyPolicy)
			detail := taskrunner.BuildPermissionDetail(*taskWorktree(t, reg, r), acpCall(t, "execute", tc.raw))
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			got, err := d.DecideDetailed(ctx, "run Bash", detail, allowDenyOptions)
			if err != nil || got != "allow-1" {
				t.Fatalf("decision = %q, %v; want the role rule's allow-1", got, err)
			}
			var found bool
			for _, row := range policyAudit(t, reg) {
				if row.Seat != tc.seat {
					continue
				}
				found = true
				if row.Decision != "allow" || row.RuleID == "" {
					t.Errorf("row = %+v, want an allow by a rule", row)
				}
				for _, want := range []string{"git status", "git log", "git diff"} {
					if !strings.Contains(row.Target, want) {
						t.Errorf("Target = %q, want it to contain %q", row.Target, want)
					}
				}
			}
			if !found {
				t.Fatalf("no audit row for seat %q: %+v", tc.seat, policyAudit(t, reg))
			}
		})
	}
}

// Fail closed: no command extracted means ask, and the audit row says why.
func TestACP_PermissionRequest_NoCommand_AsksWithReason(t *testing.T) {
	t.Parallel()
	// A policy that would allow anything git must not rescue an empty request.
	reg, r, d := leadSeatRun(t, "lead-agy", "antigravity", leadReadOnlyPolicy)
	detail := taskrunner.BuildPermissionDetail(*taskWorktree(t, reg, r), acpCall(t, "execute", map[string]any{"Cwd": "/x"}))
	out, _ := decideAsync(t, d, detail)
	rows := policyAudit(t, reg)
	if len(rows) != 1 || rows[0].Decision != "ask" || !strings.Contains(rows[0].Reasons, "no command in the tool call") {
		t.Fatalf("audit rows = %+v, want one ask with the reason", rows)
	}
	if pendingCount(r) != 1 {
		t.Fatalf("pending = %d, want the request parked for the human", pendingCount(r))
	}
	reqID := ""
	r.mu.Lock()
	for id := range r.pendingPermissions {
		reqID = id
	}
	r.mu.Unlock()
	if err := reg.RespondPermission(r.id, reqID, "deny-1"); err != nil {
		t.Fatal(err)
	}
	if got := <-out; got != "deny-1" {
		t.Fatalf("decision = %q, want the human's deny-1", got)
	}
}

// A compound command is judged segment by segment: an extracted command never
// bypasses the floor.
func TestACP_ExtractedCommand_FloorStillDenies(t *testing.T) {
	t.Parallel()
	reg, r, d := leadSeatRun(t, "lead-agy", "antigravity", leadReadOnlyPolicy)
	detail := taskrunner.BuildPermissionDetail(*taskWorktree(t, reg, r),
		acpCall(t, "execute", map[string]any{"CommandLine": "git status; git stash"}))
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	got, err := d.DecideDetailed(ctx, "run Bash", detail, allowDenyOptions)
	if err != nil || got != "deny-1" {
		t.Fatalf("decision = %q, %v; want the floor's deny-1", got, err)
	}
}

func taskWorktree(t *testing.T, reg *Registry, r *run) *string {
	t.Helper()
	task, err := reg.st.GetTask(r.taskID)
	if err != nil || task.WorktreePath == nil {
		t.Fatalf("task worktree: %v", err)
	}
	return task.WorktreePath
}
