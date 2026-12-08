package wsapi

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/inbox"
	"github.com/spacingmind/smind/internal/permpolicy"
	"github.com/spacingmind/smind/internal/profiles"
	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/taskrunner"
	"github.com/spacingmind/smind/internal/wsmode"
)

// TestStewardModeApprover_EndToEnd_AllowDenyAuditInboxAndOverride exercises the
// full Steward Mode approver flow (#1338): TaskBrief -> ModelJudge ->
// policy_audit -> Inbox digest -> Human override.
func TestStewardModeApprover_EndToEnd_AllowDenyAuditInboxAndOverride(t *testing.T) {
	t.Parallel()
	db, err := store.Open(filepath.Join(t.TempDir(), "smind.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	wt := t.TempDir()
	ws, err := db.CreateWorkspace(store.Workspace{Path: wt, Title: "repo"})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.SaveWorkspaceMode(store.WorkspaceMode{WorkspaceID: ws.ID, Mode: store.ModeSteward}); err != nil {
		t.Fatal(err)
	}
	task, err := db.CreateTask(store.Task{WorkspaceID: ws.ID, Title: "Tighten auth checks", Status: "active", WorktreePath: &wt})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.CreateRun(store.Run{
		ID: "run-1", TaskID: task.ID, Provider: "claude-native",
		Prompt:    "Scope: only edit files under internal/auth/. Do not modify internal/billing/.",
		Status:    "running",
		StartedAt: time.Now().UTC(),
	}); err != nil {
		t.Fatal(err)
	}

	complete := func(_ context.Context, _ int64, _, user string) (string, error) {
		var payload struct {
			TaskBrief string `json:"taskBrief"`
			Ask       struct {
				Paths []string `json:"paths"`
			} `json:"ask"`
		}
		if err := json.Unmarshal([]byte(user), &payload); err != nil {
			t.Fatalf("unmarshal judge prompt: %v", err)
		}
		if !strings.Contains(payload.TaskBrief, "internal/auth/") {
			t.Fatalf("expected task brief from store, got %q", payload.TaskBrief)
		}
		if len(payload.Ask.Paths) > 0 && strings.HasPrefix(payload.Ask.Paths[0], "internal/auth/") {
			return `{"decision":"allow","reason":"file is inside the brief's internal/auth/ scope"}`, nil
		}
		return `{"decision":"deny","reason":"internal/billing/ is explicitly outside the task brief"}`, nil
	}

	approver := wsmode.NewApprover(wsmode.Options{
		Store: db,
		Judge: wsmode.NewModelJudge(wsmode.ModelJudgeOptions{Complete: complete}),
		Brief: func(taskID int64) string { return wsmode.TaskBrief(db, taskID) },
	})

	// In-worktree edit outside the brief -> DENIED.
	denyReq := permpolicy.Request{
		Tool: "Edit", Paths: []string{filepath.Join(wt, "internal/billing/invoice.go")},
		Worktree: wt, Cwd: wt, WorkspaceID: ws.ID, TaskID: task.ID, RequestID: "req-deny", RunID: "run-1",
	}
	allow, reason, handled := approver.Approve(context.Background(), denyReq, "Edit internal/billing/invoice.go", false)
	if !handled || allow || !strings.Contains(reason, "outside the task brief") {
		t.Fatalf("outside-brief ask = allow %v, reason %q, handled %v", allow, reason, handled)
	}

	// In-worktree edit inside the brief -> ALLOWED.
	allowReq := permpolicy.Request{
		Tool: "Edit", Paths: []string{filepath.Join(wt, "internal/auth/session.go")},
		Worktree: wt, Cwd: wt, WorkspaceID: ws.ID, TaskID: task.ID, RequestID: "req-allow", RunID: "run-1",
	}
	allow, reason, handled = approver.Approve(context.Background(), allowReq, "Edit internal/auth/session.go", false)
	if !handled || !allow || !strings.Contains(reason, "internal/auth/") {
		t.Fatalf("inside-brief ask = allow %v, reason %q, handled %v", allow, reason, handled)
	}

	// Both decisions appear in the Inbox digest with their reasons.
	inboxSvc := &inbox.Service{
		DB: db,
		StewardDecisions: func() []inbox.StewardDecision {
			rows, err := db.ListPolicyAudit(store.PolicyAuditFilter{Limit: 200})
			if err != nil {
				return nil
			}
			overridden := map[string]bool{}
			for _, r := range rows {
				if r.Decision == wsmode.DecisionOverride {
					overridden[r.RequestID] = true
				}
			}
			var out []inbox.StewardDecision
			for _, r := range rows {
				if (r.Decision != wsmode.DecisionAllow && r.Decision != wsmode.DecisionDeny && r.Decision != wsmode.DecisionError) || overridden[r.RequestID] {
					continue
				}
				out = append(out, inbox.StewardDecision{
					RequestID: r.RequestID, TaskID: r.TaskID,
					Decision: strings.TrimPrefix(r.Decision, "steward_"),
					Target:   r.Target, Reason: r.Reasons, At: r.CreatedAt,
				})
			}
			return out
		},
		TaskTitle: func(id int64) string {
			if tk, err := db.GetTask(id); err == nil {
				return tk.Title
			}
			return ""
		},
	}
	items, err := inboxSvc.List(inbox.Filter{Kinds: []string{inbox.KindStewardDecision}})
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 2 {
		t.Fatalf("inbox steward_decision items = %d (%+v), want 2", len(items), items)
	}
	byKey := map[string]inbox.Item{}
	for _, it := range items {
		byKey[it.Key] = it
	}
	if !strings.Contains(byKey["stwd:req-deny"].Summary, "Steward deny:") || !strings.Contains(byKey["stwd:req-deny"].Summary, "outside") {
		t.Fatalf("deny inbox summary = %q", byKey["stwd:req-deny"].Summary)
	}
	if !strings.Contains(byKey["stwd:req-allow"].Summary, "Steward allow:") || !strings.Contains(byKey["stwd:req-allow"].Summary, "internal/auth/") {
		t.Fatalf("allow inbox summary = %q", byKey["stwd:req-allow"].Summary)
	}

	// Human overrides the denied decision -> removed from Inbox digest and next identical ask goes to Human.
	if _, err := wsmode.Override(db, ws.ID, "req-deny", "local", time.Now()); err != nil {
		t.Fatal(err)
	}
	inboxSvc.Invalidate()
	itemsAfter, err := inboxSvc.List(inbox.Filter{Kinds: []string{inbox.KindStewardDecision}})
	if err != nil {
		t.Fatal(err)
	}
	if len(itemsAfter) != 1 || itemsAfter[0].Key != "stwd:req-allow" {
		t.Fatalf("inbox after override = %+v, want only stwd:req-allow", itemsAfter)
	}
	denyReq.RequestID = "req-deny-again"
	if _, _, handled := approver.Approve(context.Background(), denyReq, "Edit internal/billing/invoice.go", false); handled {
		t.Fatal("overridden request was still handled by Steward")
	}
}

func TestStewardModeCompleter_MissingProfileOrModelFailsClosed(t *testing.T) {
	t.Parallel()
	db, err := store.Open(filepath.Join(t.TempDir(), "smind.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	profReg := profiles.New(db)
	runner := taskrunner.New(nil)
	complete := stewardModeCompleter(profReg, runner, t.TempDir())

	// No "steward" profile -> fails closed with an actionable error.
	if _, err := complete(context.Background(), 1, "sys", "user"); err == nil || !strings.Contains(err.Error(), `no "steward" profile`) {
		t.Fatalf("missing profile err = %v", err)
	}

	// "steward" profile without a model -> fails closed.
	if _, err := profReg.Create(store.AgentProfile{Name: "steward", Provider: "claude-native"}); err != nil {
		t.Fatal(err)
	}
	if _, err := complete(context.Background(), 1, "sys", "user"); err == nil || !strings.Contains(err.Error(), "no model configured") {
		t.Fatalf("missing model err = %v", err)
	}
}
