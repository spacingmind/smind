package store

import (
	"path/filepath"
	"testing"
	"time"
)

func Test_migration_adds_runs_side_effects_with_a_safe_default(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "smind.db")
	s, err := Open(path)
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	task := newTestTaskForRuns(t, s)
	chat, err := s.CreateChat(task.ID, "")
	if err != nil {
		t.Fatalf("CreateChat() error = %v", err)
	}
	if _, err := s.db.Exec(`ALTER TABLE runs DROP COLUMN side_effects`); err != nil {
		t.Fatalf("drop side_effects: %v", err)
	}
	if _, err := s.db.Exec(
		`INSERT INTO runs (id, task_id, chat_id, provider, prompt, status, started_at) VALUES ('old-run', ?, ?, 'glm', 'hi', 'done', ?)`,
		task.ID, chat.ID, time.Now().UTC(),
	); err != nil {
		t.Fatalf("seed old run: %v", err)
	}
	if err := s.Close(); err != nil {
		t.Fatalf("Close() error = %v", err)
	}

	for i := 0; i < 2; i++ { // second Open proves idempotence
		s, err := Open(path)
		if err != nil {
			t.Fatalf("Open() #%d error = %v", i+1, err)
		}
		r, err := s.GetRun("old-run")
		if err != nil {
			t.Fatalf("GetRun() #%d error = %v", i+1, err)
		}
		if r.SideEffects != "" {
			t.Fatalf("SideEffects #%d = %q, want empty", i+1, r.SideEffects)
		}
		if err := s.Close(); err != nil {
			t.Fatalf("Close() error = %v", err)
		}
	}
}

func Test_mark_running_runs_interrupted_records_side_effects(t *testing.T) {
	t.Parallel()

	s := newTestStore(t)
	task := newTestTaskForRuns(t, s)
	now := time.Now().UTC()
	for _, r := range []Run{
		{ID: "a", TaskID: task.ID, Provider: "glm", Prompt: "hi", Status: "running", StartedAt: now},
		{ID: "b", TaskID: task.ID, Provider: "glm", Prompt: "hi", Status: "running", StartedAt: now},
		{ID: "done", TaskID: task.ID, Provider: "glm", Prompt: "hi", Status: "done", StartedAt: now},
	} {
		if _, err := s.CreateRun(r); err != nil {
			t.Fatalf("CreateRun(%s) error = %v", r.ID, err)
		}
	}
	n, err := s.MarkRunningRunsInterrupted("interrupted", nil, func(id string) string {
		return map[string]string{"a": SideEffectsSome, "b": SideEffectsNone, "done": SideEffectsSome}[id]
	})
	if err != nil || n != 2 {
		t.Fatalf("MarkRunningRunsInterrupted() = %d, %v; want 2, nil", n, err)
	}
	for id, want := range map[string]struct{ status, fx string }{
		"a":    {"interrupted", SideEffectsSome},
		"b":    {"interrupted", SideEffectsNone},
		"done": {"done", ""},
	} {
		r, err := s.GetRun(id)
		if err != nil {
			t.Fatalf("GetRun(%q) error = %v", id, err)
		}
		if r.Status != want.status || r.SideEffects != want.fx {
			t.Fatalf("run %q = (%q, %q), want (%q, %q)", id, r.Status, r.SideEffects, want.status, want.fx)
		}
	}

	// A nil callback leaves the column empty.
	if _, err := s.CreateRun(Run{ID: "c", TaskID: task.ID, Provider: "glm", Prompt: "hi", Status: "running", StartedAt: now}); err != nil {
		t.Fatalf("CreateRun(c) error = %v", err)
	}
	if _, err := s.MarkRunningRunsInterrupted("interrupted", nil, nil); err != nil {
		t.Fatalf("MarkRunningRunsInterrupted(nil) error = %v", err)
	}
	r, err := s.GetRun("c")
	if err != nil {
		t.Fatalf("GetRun(c) error = %v", err)
	}
	if r.Status != "interrupted" || r.SideEffects != "" {
		t.Fatalf("run c = (%q, %q), want (interrupted, empty)", r.Status, r.SideEffects)
	}
}
