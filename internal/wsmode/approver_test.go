package wsmode

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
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
	if rows := skipRows(t, st); len(rows) != 1 || !strings.Contains(rows[0].Reasons, "overrode") {
		t.Fatalf("steward_skip rows = %+v, want one naming the override", rows)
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
		if n := len(skipRows(t, st)); n != 0 {
			t.Fatalf("steward_skip rows = %d after a Steward error, want 0 (steward_error names it)", n)
		}
	}
}

// skipRows lists the steward_skip rows of a store, newest first.
func skipRows(t *testing.T, st *store.Store) []store.PolicyAuditRow {
	t.Helper()
	rows, err := st.ListPolicyAudit(store.PolicyAuditFilter{Decision: DecisionSkip})
	if err != nil {
		t.Fatal(err)
	}
	return rows
}

// TestStewardMode_ScopeRefusal_WritesSkipRowWithReason (#1349): an ask the
// Steward's scope refuses reaches the Human with one steward_skip row whose
// reason names the offending segment; the Steward is never called.
func TestStewardMode_ScopeRefusal_WritesSkipRowWithReason(t *testing.T) {
	t.Parallel()
	var calls int
	a, st, req := newApprover(t, store.ModeSteward, JudgeFunc(func(context.Context, JudgeInput) (Verdict, error) {
		calls++
		return Verdict{Allow: true, Reason: "ok"}, nil
	}), 100)
	req.Command = "go test ./... && curl https://example.com"
	allow, reason, handled := a.Approve(context.Background(), req, "go test and curl", false)
	if handled || allow {
		t.Fatalf("a scope refusal was answered: allow=%v handled=%v", allow, handled)
	}
	for _, want := range []string{"segment 1 (curl https://example.com)", "network, host or infra"} {
		if !strings.Contains(reason, want) {
			t.Fatalf("reason = %q, want it to name %q", reason, want)
		}
	}
	if calls != 0 {
		t.Fatalf("judge calls = %d, want 0 for an out-of-scope ask", calls)
	}
	rows := skipRows(t, st)
	if len(rows) != 1 {
		t.Fatalf("steward_skip rows = %d, want exactly 1", len(rows))
	}
	if r := rows[0]; r.RequestID != req.RequestID || r.Reasons != reason || !strings.Contains(r.Target, "curl") {
		t.Fatalf("skip row = %+v; want request %q, reason %q and the target", r, req.RequestID, reason)
	}
}

// TestStewardMode_CapReached_WritesSkipRow (#1349): once the hourly cap is
// reached the next ask reaches the Human with a steward_skip row naming the cap.
func TestStewardMode_CapReached_WritesSkipRow(t *testing.T) {
	t.Parallel()
	a, st, req := newApprover(t, store.ModeSteward, JudgeFunc(ScopeJudge), 1)
	if _, _, handled := a.Approve(context.Background(), req, "go test", false); !handled {
		t.Fatal("the first ask under the cap was not answered")
	}
	req.RequestID = "r2"
	_, reason, handled := a.Approve(context.Background(), req, "go test", false)
	if handled {
		t.Fatal("the ask over the cap was answered")
	}
	if !strings.Contains(reason, "cap") || !strings.Contains(reason, "1") {
		t.Fatalf("reason = %q, want it to name the cap", reason)
	}
	rows := skipRows(t, st)
	if len(rows) != 1 || rows[0].RequestID != "r2" || !strings.Contains(rows[0].Reasons, "cap") {
		t.Fatalf("steward_skip rows = %+v, want one for r2 naming the cap", rows)
	}
}

// TestStewardMode_RuleAsked_WritesSkipRow (#1349): an ask a Human-written rule
// escalates reaches the Human with a steward_skip row saying a rule asked.
func TestStewardMode_RuleAsked_WritesSkipRow(t *testing.T) {
	t.Parallel()
	var calls int
	a, st, req := newApprover(t, store.ModeSteward, JudgeFunc(func(context.Context, JudgeInput) (Verdict, error) {
		calls++
		return Verdict{Allow: true, Reason: "ok"}, nil
	}), 100)
	_, reason, handled := a.Approve(context.Background(), req, "go test", true)
	if handled {
		t.Fatal("an ask a rule escalated was answered by the Steward")
	}
	if !strings.Contains(reason, "rule") {
		t.Fatalf("reason = %q, want it to name the rule", reason)
	}
	if calls != 0 {
		t.Fatalf("judge calls = %d, want 0", calls)
	}
	rows := skipRows(t, st)
	if len(rows) != 1 || rows[0].RequestID != req.RequestID || !strings.Contains(rows[0].Reasons, "rule") {
		t.Fatalf("steward_skip rows = %+v, want one naming the rule", rows)
	}
}

// TestSupervised_NoSkipRow (#1349): in Supervised mode the Steward is not
// consulted and no steward_skip row is written.
func TestSupervised_NoSkipRow(t *testing.T) {
	t.Parallel()
	a, st, req := newApprover(t, store.ModeSupervised, JudgeFunc(ScopeJudge), 100)
	if _, _, handled := a.Approve(context.Background(), req, "go test", false); handled {
		t.Fatal("the Steward answered in Supervised mode")
	}
	rows, err := st.ListPolicyAudit(store.PolicyAuditFilter{})
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 0 {
		t.Fatalf("audit rows = %+v, want none in Supervised mode", rows)
	}
}
