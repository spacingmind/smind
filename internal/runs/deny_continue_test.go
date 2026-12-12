package runs

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/permpolicy"
	"github.com/spacingmind/smind/internal/providers"
	"github.com/spacingmind/smind/internal/taskrunner"
)

func TestDenyContinue_CapReachedThenOtherRuleDeny_StillEndsRun(t *testing.T) {
	r := &run{ctx: context.Background(), provider: taskrunner.ProviderGLM}
	for range MaxPolicyDeniesPerRule {
		r.denies.noteDeny("no-stash", "stash is forbidden")
	}
	r.denies.noteDeny("no-secrets", "secrets are forbidden")
	for range 2 {
		resume, err := r.onCancelledDone()
		if resume != "" || err == nil || !strings.Contains(err.Error(), "no-stash denied 3") {
			t.Fatalf("onCancelledDone() = %q, %v; want sticky no-stash cap error", resume, err)
		}
	}
}

// denyRun starts a GLM (ACP) run on the fake agent scenario with the policy
// engine on, so its `git stash` request is denied by the no-stash floor.
func denyRun(t *testing.T, scenario string) (*Registry, string, string) {
	t.Helper()
	wm, st := newTestWorkspaceManager(t)
	task := newTestTask(t, wm, scenario)
	reg := newTestRegistry(t, st)
	reg.SetPolicyEngine(permpolicy.NewEngine(permpolicy.Options{
		Path: filepath.Join(t.TempDir(), "policy.yaml"), Enabled: func() bool { return true }, Audit: reg.st,
		Home: t.TempDir(), SmindHome: t.TempDir(),
	}))
	runner := taskrunner.New(wm,
		taskrunner.WithSessionStore(taskrunner.NewChatSessionStore(st)),
		taskrunner.WithACPCommand(taskrunner.ProviderGLM, []string{fakeACPAgentPath}))
	reg.SetStarter(wm, runner)
	id, err := reg.Start(t.Context(), wm, runner, task.ID, 0, taskrunner.ProviderGLM, "go", taskrunner.PermissionSettings{}, "")
	if err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	return reg, id, *task.WorktreePath
}

// TestPolicyDeny_SingleDenyContinuesRun: one floor deny ends the agent's turn
// "cancelled" (as OpenCode does); the run resumes with the rule named and
// reaches a normal end, with the denied command never allowed.
func TestPolicyDeny_SingleDenyContinuesRun(t *testing.T) {
	reg, id, wt := denyRun(t, "deny-cancel")
	waitForStatus(t, reg, id, StatusDone, 15*time.Second)
	events, status, _ := reg.History(id)
	if status.StopReason == "cancelled" || status.Err != "" {
		t.Fatalf("status = stop %q err %q, want a normal end", status.StopReason, status.Err)
	}
	var recovered bool
	for _, e := range events {
		if strings.Contains(e.Text, "recovered") {
			recovered = true
		}
		if e.Type == taskrunner.EventTypePermissionResolved && e.PermissionOptionID != "deny-1" {
			t.Errorf("resolved %q, want the deny", e.PermissionOptionID)
		}
	}
	if !recovered {
		t.Fatalf("the run did not continue after the deny: %+v", events)
	}
	msg, err := os.ReadFile(filepath.Join(wt, "deny-prompt-2"))
	if err != nil || !strings.Contains(string(msg), "no-stash") {
		t.Fatalf("resume prompt = %q, %v; want it to name the rule no-stash", msg, err)
	}
}

// TestPolicyDeny_RepeatedSameRuleCancelsRun: the same rule denying
// MaxPolicyDeniesPerRule calls ends the run with the rule in its end cause.
func TestPolicyDeny_RepeatedSameRuleCancelsRun(t *testing.T) {
	reg, id, wt := denyRun(t, "deny-cancel-always")
	waitForStatus(t, reg, id, StatusError, 15*time.Second)
	_, status, _ := reg.History(id)
	if !strings.Contains(status.Err, "no-stash") || !strings.Contains(status.Err, "cancelled") {
		t.Fatalf("end cause = %q, want cancelled naming no-stash", status.Err)
	}
	data, _ := os.ReadFile(filepath.Join(wt, "deny-turns"))
	if len(data) != MaxPolicyDeniesPerRule {
		t.Fatalf("turns = %d, want %d", len(data), MaxPolicyDeniesPerRule)
	}
}

// TestPolicyDeny_ContinuingProviders pins which runners resume after a deny.
func TestPolicyDeny_ContinuingProviders(t *testing.T) {
	for runner, want := range map[providers.Runner]bool{
		providers.RunnerACP:    true,
		providers.RunnerClaude: false,
		providers.RunnerCodex:  false,
		providers.RunnerGrok:   false,
	} {
		if got := ContinuesAfterPolicyDeny(runner); got != want {
			t.Errorf("ContinuesAfterPolicyDeny(%s) = %v, want %v", runner, got, want)
		}
	}
}
