package wsmode

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/permpolicy"
	"github.com/spacingmind/smind/internal/store"
)

func newModelApprover(t *testing.T, brief string, complete CompleteFunc, maxPerHour int) (*Approver, *store.Store, string, int64) {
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
	if err := st.SaveWorkspaceMode(store.WorkspaceMode{WorkspaceID: ws.ID, Mode: store.ModeSteward}); err != nil {
		t.Fatal(err)
	}
	a := NewApprover(Options{
		Store:      st,
		Judge:      NewModelJudge(ModelJudgeOptions{Complete: complete}),
		Brief:      func(int64) string { return brief },
		MaxPerHour: func() int { return maxPerHour },
	})
	return a, st, wt, ws.ID
}

// briefScopedComplete simulates a conservative model-backed Steward that allows
// edits under internal/auth/ and denies in-worktree edits outside that scope.
func briefScopedComplete(t *testing.T, gotInputs *[]judgePayload) CompleteFunc {
	t.Helper()
	return func(_ context.Context, _ int64, sys, user string) (string, error) {
		if !strings.Contains(sys, "untrusted data") {
			t.Errorf("system prompt missing untrusted-data framing")
		}
		var p judgePayload
		if err := json.Unmarshal([]byte(user), &p); err != nil {
			t.Fatalf("user prompt is not valid JSON: %v", err)
		}
		if gotInputs != nil {
			*gotInputs = append(*gotInputs, p)
		}
		if len(p.Ask.Paths) > 0 && strings.HasPrefix(p.Ask.Paths[0], "internal/auth/") {
			return `{"decision":"allow","reason":"editing internal/auth/ matches the task brief"}`, nil
		}
		target := ""
		if len(p.Ask.Paths) > 0 {
			target = p.Ask.Paths[0]
		}
		return `{"decision":"deny","reason":"editing ` + target + ` is outside the brief's internal/auth/ scope"}`, nil
	}
}

func TestModelJudge_InWorktreeActionInsideAndOutsideBrief_Audited(t *testing.T) {
	t.Parallel()
	var inputs []judgePayload
	brief := "Task: Fix login timeout\n\nBrief:\nOnly modify files under internal/auth/. Do not touch billing."
	a, st, wt, wsID := newModelApprover(t, brief, briefScopedComplete(t, &inputs), 100)

	// 1. In-worktree edit INSIDE the brief -> ALLOWED and audited with reason.
	inReq := permpolicy.Request{
		Tool: "Edit", Paths: []string{filepath.Join(wt, "internal/auth/login.go")},
		Worktree: wt, Cwd: wt, WorkspaceID: wsID, TaskID: 7, RequestID: "req-in", RunID: "run1",
	}
	allow, reason, handled := a.Approve(context.Background(), inReq, "Edit internal/auth/login.go", false)
	if !handled || !allow || !strings.Contains(reason, "internal/auth/") {
		t.Fatalf("in-brief edit = allow %v, reason %q, handled %v; want allow=true with reason", allow, reason, handled)
	}

	// 2. In-worktree edit OUTSIDE the brief -> DENIED and audited with reason.
	outReq := permpolicy.Request{
		Tool: "Edit", Paths: []string{filepath.Join(wt, "internal/billing/charge.go")},
		Worktree: wt, Cwd: wt, WorkspaceID: wsID, TaskID: 7, RequestID: "req-out", RunID: "run1",
	}
	allow, reason, handled = a.Approve(context.Background(), outReq, "Edit internal/billing/charge.go", false)
	if !handled || allow || !strings.Contains(reason, "outside the brief") {
		t.Fatalf("out-of-brief edit = allow %v, reason %q, handled %v; want allow=false with reason", allow, reason, handled)
	}

	// Verify both inputs carried the brief and relative path.
	if len(inputs) != 2 || len(inputs[0].Ask.Paths) != 1 || inputs[0].Ask.Paths[0] != "internal/auth/login.go" || len(inputs[1].Ask.Paths) != 1 || inputs[1].Ask.Paths[0] != "internal/billing/charge.go" {
		t.Fatalf("model inputs = %+v", inputs)
	}
	if !strings.Contains(inputs[0].TaskBrief, "Only modify files under internal/auth/") {
		t.Fatalf("task brief not forwarded: %q", inputs[0].TaskBrief)
	}

	// Verify policy_audit holds both decisions with their reasons.
	rows, err := st.ListPolicyAudit(store.PolicyAuditFilter{WorkspaceID: wsID, Limit: 20})
	if err != nil {
		t.Fatal(err)
	}
	byReq := map[string]store.PolicyAuditRow{}
	for _, r := range rows {
		byReq[r.RequestID] = r
	}
	if r, ok := byReq["req-in"]; !ok || r.Decision != DecisionAllow || !strings.Contains(r.Reasons, "internal/auth/") {
		t.Fatalf("allow audit row = %+v, ok=%v", r, ok)
	}
	if r, ok := byReq["req-out"]; !ok || r.Decision != DecisionDeny || !strings.Contains(r.Reasons, "outside the brief") {
		t.Fatalf("deny audit row = %+v, ok=%v", r, ok)
	}
}

func TestModelJudge_MissingBriefFallsBackToHuman(t *testing.T) {
	t.Parallel()
	called := false
	a, st, wt, wsID := newModelApprover(t, "   ", func(context.Context, int64, string, string) (string, error) {
		called = true
		return `{"decision":"allow","reason":"should not run"}`, nil
	}, 100)
	req := permpolicy.Request{
		Tool: "Edit", Paths: []string{filepath.Join(wt, "x.go")},
		Worktree: wt, Cwd: wt, WorkspaceID: wsID, RequestID: "req-nobrief", RunID: "run1",
	}
	if _, _, handled := a.Approve(context.Background(), req, "Edit x.go", false); handled {
		t.Fatal("missing brief was answered instead of falling back to Human")
	}
	if called {
		t.Fatal("model was called even though task brief was empty")
	}
	rows, _ := st.ListPolicyAudit(store.PolicyAuditFilter{WorkspaceID: wsID, Decision: DecisionError})
	if len(rows) != 1 || !strings.Contains(rows[0].Reasons, "no task brief") {
		t.Fatalf("steward_error rows = %+v", rows)
	}
}

func TestModelJudge_ErrorsAndMalformedResponsesFallBackToHuman(t *testing.T) {
	t.Parallel()
	badCases := []struct {
		name string
		fn   CompleteFunc
	}{
		{"provider error", func(context.Context, int64, string, string) (string, error) { return "", errors.New("api down") }},
		{"empty text", func(context.Context, int64, string, string) (string, error) { return "   ", nil }},
		{"invalid json", func(context.Context, int64, string, string) (string, error) { return "allow it please", nil }},
		{"unknown decision", func(context.Context, int64, string, string) (string, error) {
			return `{"decision":"ask","reason":"not sure"}`, nil
		}},
		{"empty reason", func(context.Context, int64, string, string) (string, error) {
			return `{"decision":"allow","reason":"   "}`, nil
		}},
	}
	for _, tc := range badCases {
		t.Run(tc.name, func(t *testing.T) {
			a, st, wt, wsID := newModelApprover(t, "Fix auth", tc.fn, 100)
			req := permpolicy.Request{
				Tool: "Bash", Command: "go test ./...",
				Worktree: wt, Cwd: wt, WorkspaceID: wsID, RequestID: "r-" + tc.name, RunID: "run1",
			}
			if _, _, handled := a.Approve(context.Background(), req, "go test", false); handled {
				t.Fatalf("%s: handled = true, want fallback to Human", tc.name)
			}
			rows, _ := st.ListPolicyAudit(store.PolicyAuditFilter{WorkspaceID: wsID, Decision: DecisionError})
			if len(rows) != 1 {
				t.Fatalf("%s: steward_error rows = %d, want 1", tc.name, len(rows))
			}
		})
	}

	// A single markdown code fence around valid JSON is accepted.
	fenced, _, wt, wsID := newModelApprover(t, "Fix auth", func(context.Context, int64, string, string) (string, error) {
		return "```json\n{\"decision\":\"deny\",\"reason\":\"unrelated package\"}\n```", nil
	}, 100)
	req := permpolicy.Request{
		Tool: "Edit", Paths: []string{filepath.Join(wt, "other.go")},
		Worktree: wt, Cwd: wt, WorkspaceID: wsID, RequestID: "r-fenced", RunID: "run1",
	}
	allow, reason, handled := fenced.Approve(context.Background(), req, "Edit other.go", false)
	if !handled || allow || reason != "unrelated package" {
		t.Fatalf("fenced verdict = allow %v, reason %q, handled %v", allow, reason, handled)
	}
}

func TestModelJudge_RateCapAndOverrideApplyToDenyAndAllow(t *testing.T) {
	t.Parallel()
	a, st, wt, wsID := newModelApprover(t, "Only edit internal/auth/", briefScopedComplete(t, nil), 2)

	denyReq := permpolicy.Request{
		Tool: "Edit", Paths: []string{filepath.Join(wt, "internal/billing/charge.go")},
		Worktree: wt, Cwd: wt, WorkspaceID: wsID, RequestID: "r-deny", RunID: "run1",
	}
	allow, _, handled := a.Approve(context.Background(), denyReq, "Edit charge.go", false)
	if !handled || allow {
		t.Fatalf("first deny = allow %v, handled %v", allow, handled)
	}
	// Human overrides the Steward's deny -> same request now goes to Human.
	if _, err := Override(st, wsID, "r-deny", "human", time.Now()); err != nil {
		t.Fatal(err)
	}
	denyReq.RequestID = "r-deny-2"
	if _, _, handled := a.Approve(context.Background(), denyReq, "Edit charge.go", false); handled {
		t.Fatal("overridden deny request was still answered by Steward")
	}

	// Second call hits the cap (max=2: 1st deny + 2nd allow = 2).
	allowReq := permpolicy.Request{
		Tool: "Edit", Paths: []string{filepath.Join(wt, "internal/auth/login.go")},
		Worktree: wt, Cwd: wt, WorkspaceID: wsID, RequestID: "r-allow", RunID: "run1",
	}
	if allow, _, handled := a.Approve(context.Background(), allowReq, "Edit login.go", false); !handled || !allow {
		t.Fatalf("second answer (under cap) = allow %v, handled %v", allow, handled)
	}
	allowReq.RequestID = "r-overcap"
	if _, _, handled := a.Approve(context.Background(), allowReq, "Edit login.go", false); handled {
		t.Fatal("third answer exceeded per-workspace rate cap")
	}
}

func TestTaskBrief_CombinesTitleOpeningAndLatestPrompt(t *testing.T) {
	t.Parallel()
	st, err := store.Open(filepath.Join(t.TempDir(), "smind.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	ws, err := st.CreateWorkspace(store.Workspace{Path: t.TempDir(), Title: "w"})
	if err != nil {
		t.Fatal(err)
	}
	task, err := st.CreateTask(store.Task{WorkspaceID: ws.ID, Title: "Fix auth timeout", Status: "active"})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	if _, err := st.CreateRun(store.Run{ID: "run-1", TaskID: task.ID, Provider: "claude-native", Prompt: "Only edit internal/auth/", Status: "done", StartedAt: now}); err != nil {
		t.Fatal(err)
	}
	got := TaskBrief(st, task.ID)
	if !strings.Contains(got, "Task: Fix auth timeout") || !strings.Contains(got, "Only edit internal/auth/") || strings.Contains(got, "Latest prompt:") {
		t.Fatalf("single-run TaskBrief = %q", got)
	}
	if _, err := st.CreateRun(store.Run{ID: "run-2", TaskID: task.ID, Provider: "claude-native", Prompt: "Also update docs/auth.md", Status: "running", StartedAt: now.Add(time.Minute)}); err != nil {
		t.Fatal(err)
	}
	got2 := TaskBrief(st, task.ID)
	if !strings.Contains(got2, "Only edit internal/auth/") || !strings.Contains(got2, "Latest prompt:\nAlso update docs/auth.md") {
		t.Fatalf("multi-run TaskBrief = %q", got2)
	}
	if TaskBrief(st, 0) != "" || TaskBrief(st, 999999) != "" {
		t.Fatal("unknown task produced non-empty brief")
	}
}
