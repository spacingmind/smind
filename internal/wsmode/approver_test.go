package wsmode

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/permpolicy"
	"github.com/spacingmind/smind/internal/store"
)

func newApprover(t *testing.T, mode string, j Judge, max int) (*Approver, *store.Store, permpolicy.Request) {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "smind.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	wt := t.TempDir()
	ws, err := st.CreateWorkspace(store.Workspace{Path: wt, Title: "w"})
	if err != nil {
		t.Fatal(err)
	}
	if err := st.SaveWorkspaceMode(store.WorkspaceMode{WorkspaceID: ws.ID, Mode: mode}); err != nil {
		t.Fatal(err)
	}
	a := NewApprover(Options{Store: st, Judge: j, MaxPerHour: func() int { return max }})
	req := permpolicy.Request{Tool: "Bash", Command: "go test ./...", Worktree: wt, Cwd: wt, WorkspaceID: ws.ID, RequestID: "r1", RunID: "run1"}
	return a, st, req
}

func TestApprover_RateCapSendsToHuman(t *testing.T) {
	t.Parallel()
	a, _, req := newApprover(t, store.ModeSteward, JudgeFunc(ScopeJudge), 2)
	for i := 0; i < 2; i++ {
		if _, _, handled := a.Approve(context.Background(), req, "go test", false); !handled {
			t.Fatalf("answer %d was refused under the cap", i)
		}
	}
	if _, _, handled := a.Approve(context.Background(), req, "go test", false); handled {
		t.Fatal("the third answer in the hour was given: the per-workspace cap did not apply")
	}
	// The cap is per workspace: another workspace is unaffected, and an hour later it resets.
	a.o.Now = func() time.Time { return time.Now().Add(61 * time.Minute) }
	if _, _, handled := a.Approve(context.Background(), req, "go test", false); !handled {
		t.Fatal("the cap did not reset after an hour")
	}
}

func TestApprover_OverrideMakesTheSameRequestAskTheHuman(t *testing.T) {
	t.Parallel()
	a, st, req := newApprover(t, store.ModeSteward, JudgeFunc(ScopeJudge), 100)
	if allow, _, handled := a.Approve(context.Background(), req, "go test", false); !handled || !allow {
		t.Fatalf("first answer = %v, %v", allow, handled)
	}
	if _, err := Override(st, req.WorkspaceID, "r1", "local", time.Now()); err != nil {
		t.Fatal(err)
	}
	req.RequestID = "r2"
	if _, _, handled := a.Approve(context.Background(), req, "go test", false); handled {
		t.Fatal("the Steward answered a request the Human had overridden")
	}
	other := req
	other.Command = "go vet ./..."
	if _, _, handled := a.Approve(context.Background(), other, "go vet", false); !handled {
		t.Fatal("an override of one request stopped the Steward on a different one")
	}
	if _, err := Override(st, req.WorkspaceID, "nope", "local", time.Now()); err == nil {
		t.Fatal("overriding an unknown request succeeded")
	}
}

func TestApprover_HumanFirstCases(t *testing.T) {
	t.Parallel()
	var calls int
	j := JudgeFunc(func(context.Context, JudgeInput) (Verdict, error) {
		calls++
		return Verdict{Allow: true, Reason: "ok"}, nil
	})
	a, _, req := newApprover(t, store.ModeSteward, j, 100)
	if _, _, h := a.Approve(context.Background(), req, "x", true); h {
		t.Fatal("a request a rule asked about went to the Steward")
	}
	empty := req
	empty.Command, empty.Tool = "", "mcp:x.y"
	if _, _, h := a.Approve(context.Background(), empty, "x", false); h {
		t.Fatal("an MCP tool went to the Steward")
	}
	if calls != 0 {
		t.Fatalf("judge called %d times for Human-first requests", calls)
	}
	// An error or an empty reason is never an answer.
	for _, bad := range []JudgeFunc{
		func(context.Context, JudgeInput) (Verdict, error) { return Verdict{}, errors.New("down") },
		func(context.Context, JudgeInput) (Verdict, error) { return Verdict{Allow: true}, nil },
	} {
		b, st, r := newApprover(t, store.ModeSteward, bad, 100)
		if _, _, h := b.Approve(context.Background(), r, "x", false); h {
			t.Fatal("a failed Steward answered")
		}
		rows, _ := st.ListPolicyAudit(store.PolicyAuditFilter{Decision: DecisionError})
		if len(rows) != 1 {
			t.Fatalf("steward_error rows = %d, want 1", len(rows))
		}
	}
}
