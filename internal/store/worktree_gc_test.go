package store

import (
	"errors"
	"testing"
	"time"
)

func TestTaskKeep_SetClearCascade(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	ws, _ := s.CreateWorkspace(Workspace{Path: "/r", Title: "r", RoutingPolicy: "hard"})
	task, err := s.CreateTask(Task{WorkspaceID: ws.ID, Title: "sup", Status: "created"})
	if err != nil {
		t.Fatal(err)
	}
	if kept, _ := s.TaskKept(task.ID); kept {
		t.Fatal("new task must not be kept")
	}
	if err := s.SetTaskKeep(task.ID, true); err != nil {
		t.Fatal(err)
	}
	if err := s.SetTaskKeep(task.ID, true); err != nil {
		t.Fatalf("setting twice: %v", err)
	}
	if kept, _ := s.TaskKept(task.ID); !kept {
		t.Fatal("keep marker not stored")
	}
	if err := s.SetTaskKeep(task.ID, false); err != nil {
		t.Fatal(err)
	}
	if kept, _ := s.TaskKept(task.ID); kept {
		t.Fatal("keep marker not cleared")
	}
	if err := s.SetTaskKeep(9999, true); err == nil {
		t.Fatal("keep on a missing task must fail")
	}
}

func TestWorktreeGCAudit_RoundTripAndPrune(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	old := time.Now().Add(-100 * 24 * time.Hour)
	if err := s.InsertWorktreeGCAudit(WorktreeGCAudit{TaskID: 1, Decision: GCSkipped, Reason: "old", CreatedAt: old}); err != nil {
		t.Fatal(err)
	}
	if err := s.InsertWorktreeGCAudit(WorktreeGCAudit{TaskID: 2, Decision: GCArchived, Reason: "new", DryRun: true, CreatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	rows, err := s.ListWorktreeGCAudit(10)
	if err != nil || len(rows) != 2 || rows[0].TaskID != 2 || !rows[0].DryRun {
		t.Fatalf("rows = %+v, err = %v", rows, err)
	}
	n, err := s.PruneWorktreeGCAudit(time.Now().Add(-90 * 24 * time.Hour))
	if err != nil || n != 1 {
		t.Fatalf("pruned %d, err %v", n, err)
	}
}

func TestArchiveTaskUnlessKept(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	ws, _ := s.CreateWorkspace(Workspace{Path: "/r", Title: "r", RoutingPolicy: "hard"})
	kept, _ := s.CreateTask(Task{WorkspaceID: ws.ID, Title: "kept", Status: "created"})
	free, _ := s.CreateTask(Task{WorkspaceID: ws.ID, Title: "free", Status: "created"})
	if err := s.SetTaskKeep(kept.ID, true); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ArchiveTaskUnlessKept(kept.ID); !errors.Is(err, ErrTaskKept) {
		t.Fatalf("kept err = %v, want ErrTaskKept", err)
	}
	if got, _ := s.GetTask(kept.ID); got.ArchivedAt != nil {
		t.Fatal("kept task archived")
	}
	if changed, err := s.ArchiveTaskUnlessKept(free.ID); err != nil || !changed {
		t.Fatalf("free: changed=%v err=%v", changed, err)
	}
	if changed, err := s.ArchiveTaskUnlessKept(free.ID); err != nil || changed {
		t.Fatalf("second archive: changed=%v err=%v", changed, err)
	}
}
