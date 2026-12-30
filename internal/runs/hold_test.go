package runs

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/taskrunner"
	"github.com/spacingmind/smind/internal/toolsets"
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

func Test_queued_item_is_delivered_after_a_side_effect_interrupt_with_auto_continue(t *testing.T) {
	t.Parallel()
	e := newQueuedTestEnv(t, "")
	item, _ := e.enqueueHeld(t, "next", nil)
	reg2, _ := e.seedInterrupted(t, "r-int", shellCall)

	reg2.SetToolSwitch(onlySets(toolsets.AutoContinue))
	reg2.DeliverQueued()
	got := pollItem(t, e.st, item.ID, store.ChatQueueStatusDelivered, 5*time.Second)
	waitForStatus(t, reg2, *got.RunID, StatusDone, 5*time.Second)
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

func Test_queue_listing_says_why_the_chat_is_held(t *testing.T) {
	t.Parallel()
	e := newQueuedTestEnv(t, "")
	a, chatID := e.enqueueHeld(t, "one", nil)
	b, _ := e.enqueueHeld(t, "two", nil)

	// A free chat: no heldFor.
	items, err := e.reg.ListChatQueue(chatID)
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range items {
		if it.HeldFor != nil {
			t.Fatalf("free chat: item %d heldFor = %+v, want nil", it.ID, it.HeldFor)
		}
	}

	reg2, _ := e.seedInterrupted(t, "r-int", shellCall)
	items, err = reg2.ListChatQueue(chatID)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 2 {
		t.Fatalf("items = %d, want 2", len(items))
	}
	for _, it := range items {
		if it.ID != a.ID && it.ID != b.ID {
			t.Fatalf("unexpected item %d", it.ID)
		}
		if it.HeldFor == nil || it.HeldFor.RunID != "r-int" || it.HeldFor.Reason != store.QueueHeldInterruptedRun {
			t.Fatalf("item %d heldFor = %+v, want {r-int interrupted_run}", it.ID, it.HeldFor)
		}
	}
}

func Test_parent_notification_says_the_child_may_have_changed_things(t *testing.T) {
	t.Parallel()
	const sentence = "It may have changed things (it ran commands or used the browser)."
	base := ChildEventFacts{TaskID: 3, Title: "T", RunID: "r-2", Status: "interrupted", StopReason: "daemon_restart"}
	some := base
	some.SideEffects = store.SideEffectsSome
	if got := BuildChildEventBlock(some); !strings.Contains(got, sentence) {
		t.Fatalf("some: %q lacks the sentence", got)
	}
	none := base
	none.SideEffects = store.SideEffectsNone
	if got := BuildChildEventBlock(none); strings.Contains(got, "may have changed") {
		t.Fatalf("none: %q must not say it", got)
	}
	if got := BuildChildEventBlock(base); strings.Contains(got, "may have changed") {
		t.Fatalf("unknown: %q must not say it", got)
	}
	// The facts builder copies the run row's classification.
	e := newQueuedTestEnv(t, "")
	f := e.reg.childEventFacts(e.task, store.Run{ID: "x", Status: "interrupted", StopReason: "daemon_restart", SideEffects: store.SideEffectsSome})
	if f.SideEffects != store.SideEffectsSome {
		t.Fatalf("childEventFacts.SideEffects = %q, want some", f.SideEffects)
	}
}

func Test_a_non_human_send_to_a_held_chat_is_refused(t *testing.T) {
	t.Parallel()
	e := newQueuedTestEnv(t, "")
	_, chatID := e.enqueueHeld(t, "queued", nil)
	reg2, _ := e.seedInterrupted(t, "r-int", shellCall)
	for _, src := range []string{store.ChatQueueSourceAgent, store.ChatQueueSourceRemote} {
		for _, wb := range []WhenBusy{WhenBusyReject, WhenBusyQueue} {
			_, err := reg2.StartWhenBusy(context.Background(), e.wm, e.runner, e.task.ID, chatID, taskrunner.ProviderGLM, "continue", taskrunner.PermissionSettings{}, "", wb, src, 0, 0)
			var held *HeldError
			if !errors.As(err, &held) {
				t.Fatalf("source %s whenBusy %s: err = %v, want HeldError", src, wb, err)
			}
		}
	}
	if n := e.runCount(t, chatID); n != 1 {
		t.Fatalf("runs on the chat = %d, want only the interrupted one", n)
	}
}

func Test_a_human_send_to_a_held_chat_starts_a_run(t *testing.T) {
	t.Parallel()
	e := newQueuedTestEnv(t, "")
	_, chatID := e.enqueueHeld(t, "queued", nil)
	reg2, _ := e.seedInterrupted(t, "r-int", shellCall)
	out, err := reg2.StartWhenBusy(context.Background(), e.wm, e.runner, e.task.ID, chatID, taskrunner.ProviderGLM, "continue", taskrunner.PermissionSettings{}, "", WhenBusyReject, store.ChatQueueSourceHuman, 0, 0)
	if err != nil {
		t.Fatalf("human send = %v", err)
	}
	waitForStatus(t, reg2, out.RunID, StatusDone, 5*time.Second)
}
