package store

import (
	"testing"
	"time"
)

// TestQueueDelivery_CrashBetweenStartAndMark_ConvergesOnStartup is #1218's
// crash half: a run that carries a still-queued item (the daemon died between
// starting it and marking it) is reconciled to delivered on startup, once.
func TestQueueDelivery_CrashBetweenStartAndMark_ConvergesOnStartup(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	task := newTestTaskForRuns(t, s)
	chat, err := s.CreateChat(task.ID, "c")
	if err != nil {
		t.Fatal(err)
	}
	item, err := s.EnqueueChatPrompt(chat.ID, "do it", "{}", ChatQueueSourceHuman, 0, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateRun(Run{ID: "run-q", TaskID: task.ID, ChatID: chat.ID, Provider: "glm", Prompt: "do it", Status: "interrupted", StartedAt: time.Now().UTC(), QueueItemID: item.ID}); err != nil {
		t.Fatal(err)
	}
	if id, ok, err := s.RunForQueueItem(item.ID); err != nil || !ok || id != "run-q" {
		t.Fatalf("RunForQueueItem = %q %v %v", id, ok, err)
	}
	n, err := s.ReconcileQueueDelivered()
	if err != nil || n != 1 {
		t.Fatalf("ReconcileQueueDelivered = %d, %v, want 1", n, err)
	}
	got, _ := s.GetChatQueueItem(item.ID)
	if got.Status != ChatQueueStatusDelivered || got.RunID == nil || *got.RunID != "run-q" {
		t.Fatalf("item = %+v, want delivered by run-q", got)
	}
	if n, _ := s.ReconcileQueueDelivered(); n != 0 {
		t.Fatalf("second reconcile = %d, want 0", n)
	}
}
