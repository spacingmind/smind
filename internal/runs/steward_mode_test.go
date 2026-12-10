package runs

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/taskrunner"
	"github.com/spacingmind/smind/internal/wsmode"
)

// stewardRun is a started run with the policy engine on (the go-test rule), a
// real wsmode approver over the registry's store and a counting fake judge.
func stewardRun(t *testing.T, mode string, judge wsmode.JudgeFunc) (*Registry, *run, string, *atomic.Int32, int64) {
	t.Helper()
	reg, r, runID, _ := policyRun(t, taskrunner.PermissionSettings{}, goTestAllowPolicy, true)
	task, err := reg.st.GetTask(r.taskID)
	if err != nil || task.WorktreePath == nil {
		t.Fatalf("task worktree: %v", err)
	}
	if mode != "" {
		if err := reg.st.SaveWorkspaceMode(store.WorkspaceMode{WorkspaceID: task.WorkspaceID, Mode: mode}); err != nil {
			t.Fatal(err)
		}
	}
	calls := &atomic.Int32{}
	reg.SetStewardApprover(wsmode.NewApprover(wsmode.Options{
		Store: reg.st,
		Judge: wsmode.JudgeFunc(func(ctx context.Context, in wsmode.JudgeInput) (wsmode.Verdict, error) {
			calls.Add(1)
			return judge(ctx, in)
		}),
	}))
	return reg, r, runID, calls, task.WorkspaceID
}

func allowJudge(context.Context, wsmode.JudgeInput) (wsmode.Verdict, error) {
	return wsmode.Verdict{Allow: true, Reason: "an edit inside the worktree that the brief asks for"}, nil
}

func stewardDecisions(t *testing.T, reg *Registry) map[string]int {
	t.Helper()
	out := map[string]int{}
	for _, row := range policyAudit(t, reg) {
		out[row.Decision]++
	}
	return out
}

func TestStewardMode_InWorktreeAsk_AnsweredBySteward_Audited(t *testing.T) {
	t.Parallel()
	reg, r, _, calls, _ := stewardRun(t, store.ModeSteward, allowJudge)
	wt := ""
	if task, err := reg.st.GetTask(r.taskID); err == nil {
		wt = *task.WorktreePath
	}
	d := runPermissionDecider{reg: reg, r: r}
	got, err := d.DecideDetailed(context.Background(), "run Bash", bashDetail("make build"), allowDenyOptions)
	if err != nil || got != "allow-1" {
		t.Fatalf("DecideDetailed = %q, %v; want the Steward's allow-1", got, err)
	}
	if calls.Load() != 1 || pendingCount(r) != 0 {
		t.Fatalf("judge calls = %d, pending = %d; want 1 and 0", calls.Load(), pendingCount(r))
	}
	reqs, resolved := permEvents(r)
	if len(resolved) != 1 || resolved[0].PermissionResolution != taskrunner.PermissionResolvedBySteward || resolved[0].PermissionRuleID != "steward-allow" {
		t.Fatalf("resolved = %+v", resolved)
	}
	if p := reqs[0].PermissionDetail.Policy; p == nil || p.Action != "allow" || !strings.Contains(p.Why, "brief") {
		t.Fatalf("request policy = %+v", p)
	}
	var found bool
	for _, row := range policyAudit(t, reg) {
		if row.Decision == wsmode.DecisionAllow {
			found = true
			if row.RequestID != reqs[0].PermissionRequestID || !strings.Contains(row.Reasons, "brief") || row.Target != "make build" {
				t.Fatalf("steward audit row = %+v", row)
			}
		}
	}
	if !found {
		t.Fatalf("no steward_allow audit row; decisions = %v", stewardDecisions(t, reg))
	}
	// A write inside the worktree through the edit tool is answered too.
	got, _ = d.DecideDetailed(context.Background(), "run Edit", &taskrunner.PermissionDetail{Kind: "edit", Path: filepath.Join(wt, "x.go")}, allowDenyOptions)
	if got != "allow-1" || calls.Load() != 2 {
		t.Fatalf("edit inside worktree = %q after %d judge calls", got, calls.Load())
	}
}

func TestStewardMode_StewardDenyIsAnsweredWithReason(t *testing.T) {
	t.Parallel()
	reg, r, _, _, _ := stewardRun(t, store.ModeSteward, func(context.Context, wsmode.JudgeInput) (wsmode.Verdict, error) {
		return wsmode.Verdict{Allow: false, Reason: "not what the brief asks"}, nil
	})
	got, reason, err := (runPermissionDecider{reg: reg, r: r}).DecideDetailedWithReason(context.Background(), "run Bash", bashDetail("make build"), allowDenyOptions)
	if err != nil || got != "deny-1" || !strings.Contains(reason, "not what the brief asks") {
		t.Fatalf("got %q, %q, %v; want deny-1 with the Steward's reason", got, reason, err)
	}
	if stewardDecisions(t, reg)[wsmode.DecisionDeny] != 1 {
		t.Fatalf("decisions = %v", stewardDecisions(t, reg))
	}
}

func TestStewardMode_OutsideWorktreeAsk_GoesToHuman(t *testing.T) {
	t.Parallel()
	reg, r, runID, calls, _ := stewardRun(t, store.ModeSteward, allowJudge)
	other := t.TempDir()
	for _, cmd := range []string{"cat " + filepath.Join(other, "secret.txt"), "curl https://example.com", "npm install left-pad", "git push origin someone-elses-branch"} {
		d := runPermissionDecider{reg: reg, r: r}
		out, reqID := decideAsync(t, d, bashDetail(cmd))
		if calls.Load() != 0 {
			t.Fatalf("%q reached the Steward", cmd)
		}
		if err := reg.RespondPermission(runID, reqID, "deny-1"); err != nil {
			t.Fatal(err)
		}
		<-out
	}
	if n := stewardDecisions(t, reg)[wsmode.DecisionAllow] + stewardDecisions(t, reg)[wsmode.DecisionDeny]; n != 0 {
		t.Fatalf("steward rows = %d, want 0", n)
	}
}

// TestStewardMode_ScopeSkip_CardCarriesSkipReason (#1349): an ask the scope
// refuses still reaches the Human, and its card carries the skip reason -- the
// same text as the one steward_skip audit row -- so the Inbox and
// `smind task permissions` can say why it came to them.
func TestStewardMode_ScopeSkip_CardCarriesSkipReason(t *testing.T) {
	t.Parallel()
	reg, r, runID, calls, _ := stewardRun(t, store.ModeSteward, allowJudge)
	out, reqID := decideAsync(t, runPermissionDecider{reg: reg, r: r}, bashDetail("curl https://example.com"))
	if calls.Load() != 0 {
		t.Fatalf("judge calls = %d, want 0 for an out-of-scope ask", calls.Load())
	}
	reqs, _ := permEvents(r)
	if len(reqs) != 1 || reqs[0].PermissionDetail == nil || reqs[0].PermissionDetail.Policy == nil {
		t.Fatalf("request events = %+v", reqs)
	}
	pol := reqs[0].PermissionDetail.Policy
	if pol.RuleID != StewardSkipRuleID || pol.Action != "ask" || !strings.Contains(pol.Why, "segment 0 (curl https://example.com)") {
		t.Fatalf("card policy = %+v, want the steward-skip reason", pol)
	}
	var skips int
	for _, row := range policyAudit(t, reg) {
		if row.Decision == wsmode.DecisionSkip {
			skips++
			if row.RequestID != reqID || row.Reasons != pol.Why {
				t.Fatalf("skip row = %+v, card = %+v", row, pol)
			}
		}
	}
	if skips != 1 {
		t.Fatalf("steward_skip rows = %d, want exactly 1", skips)
	}
	if err := reg.RespondPermission(runID, reqID, "deny-1"); err != nil {
		t.Fatal(err)
	}
	<-out
}

func TestStewardMode_FloorStillDenies(t *testing.T) {
	t.Parallel()
	reg, r, _, calls, _ := stewardRun(t, store.ModeSteward, allowJudge)
	for _, cmd := range []string{"git stash", "git push --force origin main"} {
		got, reason, err := (runPermissionDecider{reg: reg, r: r}).DecideDetailedWithReason(context.Background(), "run Bash", bashDetail(cmd), allowDenyOptions)
		if err != nil || got != "deny-1" || !strings.Contains(reason, "floor") {
			t.Fatalf("%q: got %q, %q, %v; want a floor deny", cmd, got, reason, err)
		}
	}
	if calls.Load() != 0 {
		t.Fatal("a floor deny reached the Steward")
	}
	_, resolved := permEvents(r)
	for _, e := range resolved {
		if e.PermissionResolution != taskrunner.PermissionResolvedByPolicyDeny {
			t.Fatalf("resolution = %q, want policy_deny", e.PermissionResolution)
		}
	}
}

func TestSupervised_AskWaitsForHuman(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"", store.ModeSupervised} { // no row = the default
		reg, r, runID, calls, _ := stewardRun(t, mode, allowJudge)
		out, reqID := decideAsync(t, runPermissionDecider{reg: reg, r: r}, bashDetail("make build"))
		if calls.Load() != 0 {
			t.Fatalf("mode %q: the Steward answered in Supervised mode", mode)
		}
		if err := reg.RespondPermission(runID, reqID, "allow-1"); err != nil {
			t.Fatal(err)
		}
		if got := <-out; got != "allow-1" {
			t.Fatalf("Decide = %q", got)
		}
		_, resolved := permEvents(r)
		if len(resolved) != 1 || resolved[0].PermissionResolution != taskrunner.PermissionResolvedByHuman {
			t.Fatalf("resolved = %+v", resolved)
		}
	}
}

func TestSteward_Error_FallsBackToHuman(t *testing.T) {
	t.Parallel()
	reg, r, runID, calls, _ := stewardRun(t, store.ModeSteward, func(context.Context, wsmode.JudgeInput) (wsmode.Verdict, error) {
		return wsmode.Verdict{}, errors.New("seat unavailable")
	})
	out, reqID := decideAsync(t, runPermissionDecider{reg: reg, r: r}, bashDetail("make build"))
	if calls.Load() != 1 {
		t.Fatalf("judge calls = %d, want 1", calls.Load())
	}
	if err := reg.RespondPermission(runID, reqID, "allow-1"); err != nil {
		t.Fatal(err)
	}
	<-out
	dec := stewardDecisions(t, reg)
	if dec[wsmode.DecisionError] != 1 || dec[wsmode.DecisionAllow] != 0 {
		t.Fatalf("decisions = %v, want one steward_error and no steward_allow", dec)
	}
}

func TestWorkspaceMode_SwitchLive_NoRestart(t *testing.T) {
	t.Parallel()
	reg, r, runID, calls, wsID := stewardRun(t, store.ModeSupervised, allowJudge)
	d := runPermissionDecider{reg: reg, r: r}
	// Supervised: waits for the Human.
	out, reqID := decideAsync(t, d, bashDetail("make build"))
	if err := reg.RespondPermission(runID, reqID, "deny-1"); err != nil {
		t.Fatal(err)
	}
	<-out
	// Switch to Steward on the same registry, approver and run: no restart.
	if err := reg.st.SaveWorkspaceMode(store.WorkspaceMode{WorkspaceID: wsID, Mode: store.ModeSteward}); err != nil {
		t.Fatal(err)
	}
	if got, _ := d.DecideDetailed(context.Background(), "run Bash", bashDetail("make test"), allowDenyOptions); got != "allow-1" || calls.Load() != 1 {
		t.Fatalf("after switching to steward: %q, judge calls %d", got, calls.Load())
	}
	// And back.
	if err := reg.st.SaveWorkspaceMode(store.WorkspaceMode{WorkspaceID: wsID, Mode: store.ModeSupervised}); err != nil {
		t.Fatal(err)
	}
	out, reqID = decideAsync(t, d, bashDetail("make lint"))
	if err := reg.RespondPermission(runID, reqID, "deny-1"); err != nil {
		t.Fatal(err)
	}
	<-out
	if calls.Load() != 1 {
		t.Fatalf("judge calls = %d after switching back, want 1", calls.Load())
	}
}
