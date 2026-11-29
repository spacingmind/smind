package runs

import (
	"context"
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/taskrunner"
)

// seedInterrupted seeds a "running" run with evs on e's default chat and
// restarts the registry (New reconciles it to interrupted); the restarted
// registry has the starter wired. Returns it with the chat id.
func (e *queuedTestEnv) seedInterrupted(t *testing.T, runID string, evs ...taskrunner.Event) (*Registry, int64) {
	t.Helper()
	chat, err := e.wm.DefaultChat(e.task.ID)
	if err != nil {
		t.Fatalf("DefaultChat: %v", err)
	}
	if _, err := e.st.CreateRun(store.Run{ID: runID, TaskID: e.task.ID, ChatID: chat.ID, Provider: "glm", Prompt: "work", Status: "running", StartedAt: time.Now().UTC().Add(-time.Minute)}); err != nil {
		t.Fatalf("CreateRun: %v", err)
	}
	for i, row := range eventRows(t, evs...) {
		if _, err := e.st.AppendRunEvent(runID, int64(i), row.EventData); err != nil {
			t.Fatalf("AppendRunEvent: %v", err)
		}
	}
	reg2 := newTestRegistry(t, e.st) // the restart
	reg2.SetStarter(e.wm, e.runner)
	return reg2, chat.ID
}

func (e *queuedTestEnv) runCount(t *testing.T, chatID int64) int {
	t.Helper()
	rows, err := e.st.ListRecentRuns(50)
	if err != nil {
		t.Fatalf("ListRecentRuns: %v", err)
	}
	n := 0
	for _, r := range rows {
		if r.ChatID == chatID {
			n++
		}
	}
	return n
}

func (e *queuedTestEnv) assertStillQueued(t *testing.T, id int64) {
	t.Helper()
	got, err := e.st.GetChatQueueItem(id)
	if err != nil {
		t.Fatalf("GetChatQueueItem: %v", err)
	}
	if got.Status != store.ChatQueueStatusQueued {
		t.Fatalf("item %d status = %q, want queued", id, got.Status)
	}
}

var shellCall = toolEv("1", "Bash", "success", `{"command":"rm -rf x"}`)

func Test_queued_item_is_not_delivered_after_a_side_effect_interrupt(t *testing.T) {
	t.Parallel()
	e := newQueuedTestEnv(t, "")
	item, chatID := e.enqueueHeld(t, "next", nil)
	reg2, _ := e.seedInterrupted(t, "r-int", shellCall)

	reg2.DeliverQueued()
	e.assertStillQueued(t, item.ID)
	if n := e.runCount(t, chatID); n != 1 {
		t.Fatalf("runs on chat = %d, want 1 (only the interrupted one)", n)
	}
}

func Test_queued_item_is_still_delivered_after_a_pure_read_interrupt(t *testing.T) {
	t.Parallel()
	e := newQueuedTestEnv(t, "")
	item, _ := e.enqueueHeld(t, "next", nil)
	reg2, _ := e.seedInterrupted(t, "r-int", toolEv("1", "Read", "success", ""))

	reg2.DeliverQueued()
	got := pollItem(t, e.st, item.ID, store.ChatQueueStatusDelivered, 5*time.Second)
	waitForStatus(t, reg2, *got.RunID, StatusDone, 5*time.Second)
}

func Test_held_retry_item_is_not_replayed_after_a_side_effect_interrupt(t *testing.T) {
	t.Parallel()
	e := newQueuedTestEnv(t, "")
	chat, err := e.wm.DefaultChat(e.task.ID)
	if err != nil {
		t.Fatal(err)
	}
	item, err := e.st.EnqueueChatPromptAt(chat.ID, "retry it", `{"provider":"glm","failoverOf":"failed-1","retryTransient":true}`, store.ChatQueueSourceOrchestrator, 0, 0, 0, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	reg2, _ := e.seedInterrupted(t, "r-int", shellCall)

	reg2.DeliverQueued()
	e.assertStillQueued(t, item.ID)
	if n := e.runCount(t, chat.ID); n != 1 {
		t.Fatalf("runs on chat = %d, want 1", n)
	}
}

func Test_wake_timer_does_not_release_a_held_chat(t *testing.T) {
	t.Parallel()
	e := newQueuedTestEnv(t, "")
	hold := time.Now().Add(150 * time.Millisecond)
	item, chatID := e.enqueueHeld(t, "later", &hold)
	reg2, _ := e.seedInterrupted(t, "r-int", shellCall)

	reg2.DeliverQueued() // arms the wake timer for the not_before
	time.Sleep(600 * time.Millisecond)
	e.assertStillQueued(t, item.ID)
	if n := e.runCount(t, chatID); n != 1 {
		t.Fatalf("runs on chat = %d, want 1", n)
	}
}

func Test_a_new_human_run_ends_the_hold(t *testing.T) {
	t.Parallel()
	e := newQueuedTestEnv(t, "")
	item, chatID := e.enqueueHeld(t, "queued", nil)
	reg2, _ := e.seedInterrupted(t, "r-int", shellCall)
	reg2.DeliverQueued()
	e.assertStillQueued(t, item.ID)

	runID, err := reg2.Start(context.Background(), e.wm, e.runner, e.task.ID, chatID, taskrunner.ProviderGLM, "continue", taskrunner.PermissionSettings{}, "")
	if err != nil {
		t.Fatalf("Start(continue) = %v", err)
	}
	waitForStatus(t, reg2, runID, StatusDone, 5*time.Second)
	got := pollItem(t, e.st, item.ID, store.ChatQueueStatusDelivered, 5*time.Second)
	waitForStatus(t, reg2, *got.RunID, StatusDone, 5*time.Second)
}

func Test_queue_delivery_is_unchanged_without_an_interrupt(t *testing.T) {
	t.Parallel()
	e := newQueuedTestEnv(t, "")
	item, _ := e.enqueueHeld(t, "plain", nil)
	e.reg.DeliverQueued()
	got := pollItem(t, e.st, item.ID, store.ChatQueueStatusDelivered, 5*time.Second)
	waitForStatus(t, e.reg, *got.RunID, StatusDone, 5*time.Second)
}
