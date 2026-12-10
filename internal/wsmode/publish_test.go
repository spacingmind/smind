package wsmode

import (
	"context"
	"os/exec"
	"testing"

	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/testutil"
)

// A Lead's publish step reaches the Steward and is answered steward_allow; a
// push of another branch is skipped (steward_skip) for the Human (#1479).
func TestApprover_PublishStepAllowedRiskyNeighbourSkipped(t *testing.T) {
	testutil.Integration(t)
	t.Parallel()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available")
	}
	a, st, req := newApprover(t, store.ModeSteward, JudgeFunc(ScopeJudge), 100)
	run := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = req.Worktree
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
	}
	run("init", "-q")
	run("symbolic-ref", "HEAD", "refs/heads/smind/task-9-x")
	req.TaskBranch, req.BaseBranch = "smind/task-9-x", "develop"

	req.Command = "git push -q -u origin HEAD 2>&1 | tail -2"
	if allow, _, handled := a.Approve(context.Background(), req, "git push", false); !handled || !allow {
		t.Fatalf("publish step: allow=%v handled=%v, want a steward_allow", allow, handled)
	}
	req.RequestID = "r2"
	req.Command = "git push origin smind/task-9-x-v2"
	if _, why, handled := a.Approve(context.Background(), req, "git push", false); handled || why == "" {
		t.Fatalf("a push of another branch must go to the Human with a reason, got handled=%v why=%q", handled, why)
	}
	if rows := skipRows(t, st); len(rows) != 1 {
		t.Fatalf("steward_skip rows = %d, want 1", len(rows))
	}
}
