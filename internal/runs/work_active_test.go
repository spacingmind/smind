package runs

import (
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/store"
)

// TestWorkActive_ReportsRunningAndQueued: the connectivity prober's gate is
// true exactly while a seat works or waits -- a running run, or a queued
// prompt (a held retry included) -- and false on an idle daemon, even after a
// finished run is retained in the registry.
func TestWorkActive_ReportsRunningAndQueued(t *testing.T) {
	t.Run("running", func(t *testing.T) {
		e := newQueuedTestEnv(t, "hang")
		if e.reg.WorkActive() {
			t.Fatal("idle registry reports work active")
		}
		e.startRun(t, "keep running")
		if !e.reg.WorkActive() {
			t.Fatal("a running run must count as active work")
		}
	})

	t.Run("finished", func(t *testing.T) {
		e := newQueuedTestEnv(t, "")
		runID := e.startRun(t, "finish quickly")
		deadline := time.Now().Add(5 * time.Second)
		for {
			_, st, err := e.reg.History(runID)
			if err != nil {
				t.Fatalf("History(%s): %v", runID, err)
			}
			if st.Status != StatusRunning {
				break
			}
			if time.Now().After(deadline) {
				t.Fatalf("run %s did not finish", runID)
			}
			time.Sleep(5 * time.Millisecond)
		}
		if e.reg.WorkActive() {
			t.Fatal("a finished (retained) run must not count as active work")
		}
	})

	t.Run("queued", func(t *testing.T) {
		e := newQueuedTestEnv(t, "")
		chat, err := e.st.CreateChat(e.task.ID, "wa")
		if err != nil {
			t.Fatalf("CreateChat: %v", err)
		}
		if _, err := e.st.EnqueueChatPrompt(chat.ID, "queued", `{"provider":"glm"}`, store.ChatQueueSourceHuman, 0, 0, 0); err != nil {
			t.Fatalf("EnqueueChatPrompt: %v", err)
		}
		if !e.reg.WorkActive() {
			t.Fatal("a queued prompt must count as active work")
		}
	})
}
