package store

import (
	"path/filepath"
	"testing"
	"time"
)

// newTestTaskForRuns creates a workspace + task so run rows have a real
// task_id to reference (runs.task_id REFERENCES tasks(id), enforced via the
// foreign_keys pragma).
func newTestTaskForRuns(t *testing.T, s *Store) Task {
	t.Helper()
	ws, err := s.CreateWorkspace(Workspace{Path: "/repo", Title: "repo", RoutingPolicy: "hard"})
	if err != nil {
		t.Fatalf("CreateWorkspace() error = %v", err)
	}
	task, err := s.CreateTask(Task{WorkspaceID: ws.ID, Title: "do the thing", Status: "created"})
	if err != nil {
		t.Fatalf("CreateTask() error = %v", err)
	}
	return task
}

// TestStore_Runs_PermissionMode_RoundTrips proves a run's PermissionMode
// and AutoAccept survive CreateRun/GetRun unchanged.
func TestStore_Runs_PermissionMode_RoundTrips(t *testing.T) {
	t.Parallel()

	s := newTestStore(t)
	task := newTestTaskForRuns(t, s)

	created, err := s.CreateRun(Run{
		ID: "run-mode", TaskID: task.ID, Provider: "glm", Prompt: "hi",
		Status: "running", StartedAt: time.Now().UTC(), PermissionMode: "accept_edits", AutoAccept: true,
	})
	if err != nil {
		t.Fatalf("CreateRun() error = %v", err)
	}
	if created.PermissionMode != "accept_edits" || !created.AutoAccept {
		t.Fatalf("CreateRun() = %q/%v, want accept_edits/true", created.PermissionMode, created.AutoAccept)
	}

	got, err := s.GetRun("run-mode")
	if err != nil {
		t.Fatalf("GetRun() error = %v", err)
	}
	if got.PermissionMode != "accept_edits" || !got.AutoAccept {
		t.Fatalf("GetRun() = %q/%v, want accept_edits/true", got.PermissionMode, got.AutoAccept)
	}
}

// TestStore_Runs_UpdateRunPermission proves a mid-run permission switch
// (ADR-0019) persists: after UpdateRunPermission, GetRun returns the
// switched mode/auto_accept, not the values CreateRun wrote.
func TestStore_Runs_UpdateRunPermission(t *testing.T) {
	t.Parallel()

	s := newTestStore(t)
	task := newTestTaskForRuns(t, s)

	if _, err := s.CreateRun(Run{
		ID: "run-switch", TaskID: task.ID, Provider: "glm", Prompt: "hi",
		Status: "running", StartedAt: time.Now().UTC(), PermissionMode: "default", AutoAccept: false,
	}); err != nil {
		t.Fatalf("CreateRun() error = %v", err)
	}
	if err := s.UpdateRunPermission("run-switch", "accept_edits", true); err != nil {
		t.Fatalf("UpdateRunPermission() error = %v", err)
	}
	got, err := s.GetRun("run-switch")
	if err != nil {
		t.Fatalf("GetRun() error = %v", err)
	}
	if got.PermissionMode != "accept_edits" || !got.AutoAccept {
		t.Fatalf("GetRun() = %q/%v, want accept_edits/true after UpdateRunPermission", got.PermissionMode, got.AutoAccept)
	}
}

func TestStore_MarkRunningRunsInterrupted(t *testing.T) {
	t.Parallel()

	s := newTestStore(t)
	task := newTestTaskForRuns(t, s)
	now := time.Now().UTC()

	if _, err := s.CreateRun(Run{ID: "running-1", TaskID: task.ID, Provider: "glm", Prompt: "hi", Status: "running", StartedAt: now}); err != nil {
		t.Fatalf("CreateRun(running-1) error = %v", err)
	}
	if _, err := s.CreateRun(Run{ID: "running-2", TaskID: task.ID, Provider: "glm", Prompt: "hi", Status: "running", StartedAt: now}); err != nil {
		t.Fatalf("CreateRun(running-2) error = %v", err)
	}
	if _, err := s.CreateRun(Run{ID: "done-1", TaskID: task.ID, Provider: "glm", Prompt: "hi", Status: "done", StartedAt: now}); err != nil {
		t.Fatalf("CreateRun(done-1) error = %v", err)
	}

	n, err := s.MarkRunningRunsInterrupted("interrupted", nil, nil)
	if err != nil {
		t.Fatalf("MarkRunningRunsInterrupted() error = %v", err)
	}
	if n != 2 {
		t.Fatalf("MarkRunningRunsInterrupted() = %d, want 2", n)
	}

	for _, id := range []string{"running-1", "running-2"} {
		r, err := s.GetRun(id)
		if err != nil {
			t.Fatalf("GetRun(%q) error = %v", id, err)
		}
		if r.Status != "interrupted" {
			t.Fatalf("GetRun(%q).Status = %q, want %q", id, r.Status, "interrupted")
		}
	}
	doneRun, err := s.GetRun("done-1")
	if err != nil {
		t.Fatalf("GetRun(done-1) error = %v", err)
	}
	if doneRun.Status != "done" {
		t.Fatalf("GetRun(done-1).Status = %q, want unchanged %q", doneRun.Status, "done")
	}

	// Idempotent: nothing left "running" to mark a second time.
	n2, err := s.MarkRunningRunsInterrupted("interrupted", nil, nil)
	if err != nil {
		t.Fatalf("MarkRunningRunsInterrupted() second call error = %v", err)
	}
	if n2 != 0 {
		t.Fatalf("MarkRunningRunsInterrupted() second call = %d, want 0", n2)
	}
}

func TestStore_RunsSurviveReopen(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "smind.db")
	s, err := Open(path)
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	task := newTestTaskForRuns(t, s)
	if _, err := s.CreateRun(Run{ID: "run-1", TaskID: task.ID, Provider: "glm", Prompt: "hi", Status: "running", StartedAt: time.Now().UTC()}); err != nil {
		t.Fatalf("CreateRun() error = %v", err)
	}
	if _, err := s.AppendRunEvent("run-1", 0, `{"type":0,"text":"hello"}`); err != nil {
		t.Fatalf("AppendRunEvent() error = %v", err)
	}
	if err := s.Close(); err != nil {
		t.Fatalf("Close() error = %v", err)
	}

	reopened, err := Open(path)
	if err != nil {
		t.Fatalf("reopen Open() error = %v", err)
	}
	t.Cleanup(func() {
		if err := reopened.Close(); err != nil {
			t.Errorf("Close() error = %v", err)
		}
	})

	got, err := reopened.GetRun("run-1")
	if err != nil {
		t.Fatalf("GetRun() after reopen error = %v", err)
	}
	if got.Status != "running" {
		t.Fatalf("GetRun() after reopen Status = %q, want %q", got.Status, "running")
	}
	events, err := reopened.ListRunEvents("run-1")
	if err != nil {
		t.Fatalf("ListRunEvents() after reopen error = %v", err)
	}
	if len(events) != 1 || events[0].EventData != `{"type":0,"text":"hello"}` {
		t.Fatalf("ListRunEvents() after reopen = %+v", events)
	}
}

func boolPtr(b bool) *bool { return &b }

// TestUpdateRunProvenance_WritesOnlyNonNil: a start-time capture (base +
// dirty) followed by a terminal capture (head + dirty) keeps the earlier
// base, overwrites dirty, and both GetRun and ListRecentRuns return the
// fields. A nil-field-only call writes nothing, and a missing run id is an
// error.
func TestUpdateRunProvenance_WritesOnlyNonNil(t *testing.T) {
	t.Parallel()

	s := newTestStore(t)
	task := newTestTaskForRuns(t, s)
	if _, err := s.CreateRun(Run{ID: "run-prov", TaskID: task.ID, Provider: "glm", Prompt: "hi", Status: "running", StartedAt: time.Now().UTC()}); err != nil {
		t.Fatalf("CreateRun() error = %v", err)
	}

	got, err := s.GetRun("run-prov")
	if err != nil {
		t.Fatalf("GetRun() error = %v", err)
	}
	if got.BaseSHA != nil || got.HeadSHA != nil || got.Dirty != nil {
		t.Fatalf("CreateRun() provenance = %v/%v/%v, want nil (CreateRun leaves them NULL)", got.BaseSHA, got.HeadSHA, got.Dirty)
	}

	// Start capture: base + dirty only.
	if err := s.UpdateRunProvenance("run-prov", RunProvenance{BaseSHA: strPtr("sha-1"), Dirty: boolPtr(true)}); err != nil {
		t.Fatalf("UpdateRunProvenance() start error = %v", err)
	}
	got, err = s.GetRun("run-prov")
	if err != nil {
		t.Fatalf("GetRun() error = %v", err)
	}
	if got.BaseSHA == nil || *got.BaseSHA != "sha-1" || got.HeadSHA != nil || got.Dirty == nil || !*got.Dirty {
		t.Fatalf("after start capture = %v/%v/%v, want sha-1/nil/true", got.BaseSHA, got.HeadSHA, got.Dirty)
	}

	// Terminal capture: head + dirty only -- base survives, dirty is
	// overwritten (latest successful capture wins, O1 dirty semantics).
	if err := s.UpdateRunProvenance("run-prov", RunProvenance{HeadSHA: strPtr("sha-2"), Dirty: boolPtr(false)}); err != nil {
		t.Fatalf("UpdateRunProvenance() terminal error = %v", err)
	}
	got, err = s.GetRun("run-prov")
	if err != nil {
		t.Fatalf("GetRun() error = %v", err)
	}
	if got.BaseSHA == nil || *got.BaseSHA != "sha-1" || got.HeadSHA == nil || *got.HeadSHA != "sha-2" || got.Dirty == nil || *got.Dirty {
		t.Fatalf("after terminal capture = %v/%v/%v, want sha-1/sha-2/false", got.BaseSHA, got.HeadSHA, got.Dirty)
	}

	// All-nil writes nothing (a failed capture leaves the stored values).
	if err := s.UpdateRunProvenance("run-prov", RunProvenance{}); err != nil {
		t.Fatalf("UpdateRunProvenance() empty error = %v", err)
	}

	list, err := s.ListRecentRuns(10)
	if err != nil {
		t.Fatalf("ListRecentRuns() error = %v", err)
	}
	if len(list) != 1 {
		t.Fatalf("ListRecentRuns() len = %d, want 1", len(list))
	}
	r := list[0]
	if r.BaseSHA == nil || *r.BaseSHA != "sha-1" || r.HeadSHA == nil || *r.HeadSHA != "sha-2" || r.Dirty == nil || *r.Dirty {
		t.Fatalf("ListRecentRuns() provenance = %v/%v/%v, want sha-1/sha-2/false", r.BaseSHA, r.HeadSHA, r.Dirty)
	}

	if err := s.UpdateRunProvenance("no-such-run", RunProvenance{BaseSHA: strPtr("x")}); err == nil {
		t.Fatal("UpdateRunProvenance() on missing run error = nil, want error")
	}
}

func TestStore_MarkRunningRunsInterrupted_RecordsAStopReasonPerChat(t *testing.T) {
	t.Parallel()

	s := newTestStore(t)
	task := newTestTaskForRuns(t, s)
	now := time.Now().UTC()
	chatA, err := s.CreateChat(task.ID, "A")
	if err != nil {
		t.Fatalf("CreateChat(A) error = %v", err)
	}
	chatB, err := s.CreateChat(task.ID, "B")
	if err != nil {
		t.Fatalf("CreateChat(B) error = %v", err)
	}
	for _, r := range []Run{
		{ID: "chat-a", TaskID: task.ID, ChatID: chatA.ID, Provider: "claude-native", Prompt: "hi", Status: "running", StartedAt: now},
		{ID: "chat-b", TaskID: task.ID, ChatID: chatB.ID, Provider: "claude-native", Prompt: "hi", Status: "running", StartedAt: now},
	} {
		if _, err := s.CreateRun(r); err != nil {
			t.Fatalf("CreateRun(%s) error = %v", r.ID, err)
		}
	}

	if _, err := s.MarkRunningRunsInterrupted("interrupted", func(chatID int64) string {
		if chatID == chatA.ID {
			return "resumable"
		}
		return "fresh"
	}, nil); err != nil {
		t.Fatalf("MarkRunningRunsInterrupted() error = %v", err)
	}
	for id, want := range map[string]string{"chat-a": "resumable", "chat-b": "fresh"} {
		r, err := s.GetRun(id)
		if err != nil {
			t.Fatalf("GetRun(%q) error = %v", id, err)
		}
		if r.StopReason != want {
			t.Fatalf("GetRun(%q).StopReason = %q, want %q", id, r.StopReason, want)
		}
	}
}
