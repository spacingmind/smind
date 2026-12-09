package store

import (
	"testing"
	"time"
)

func TestTaskAudit_AppendAndList(t *testing.T) {
	st := newTestStore(t)
	ws, err := st.CreateWorkspace(Workspace{Path: t.TempDir(), Title: "ws", RoutingPolicy: "round-robin"})
	if err != nil {
		t.Fatalf("CreateWorkspace: %v", err)
	}
	task, err := st.CreateTask(Task{WorkspaceID: ws.ID, Title: "t1", Status: "active"})
	if err != nil {
		t.Fatalf("CreateTask: %v", err)
	}
	pid := int64(42)
	now := time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)
	id, err := st.AppendTaskAudit(TaskAuditRow{
		TaskID:      task.ID,
		Kind:        "profile_auto_pick",
		ProfileID:   &pid,
		ProfileName: "lead-codex",
		Reason:      "auto-picked lead-codex (80% remaining)",
		CreatedAt:   now,
	})
	if err != nil || id <= 0 {
		t.Fatalf("AppendTaskAudit = (%d, %v)", id, err)
	}
	rows, err := st.ListTaskAudit(task.ID)
	if err != nil {
		t.Fatalf("ListTaskAudit: %v", err)
	}
	if len(rows) != 1 {
		t.Fatalf("len(rows) = %d, want 1", len(rows))
	}
	got := rows[0]
	if got.Kind != "profile_auto_pick" || got.ProfileID == nil || *got.ProfileID != 42 || got.ProfileName != "lead-codex" || got.Reason != "auto-picked lead-codex (80% remaining)" {
		t.Fatalf("got row = %+v", got)
	}
}
