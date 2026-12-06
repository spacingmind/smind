package runs

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/taskrunner"
)

// TestQueueDelivery_MarkDeliveredFails_NoDuplicateRun is #1218: when marking a
// queue item delivered fails after its run started, a later DeliverQueued must
// converge on the existing run, not start the prompt a second time.
func TestQueueDelivery_MarkDeliveredFails_NoDuplicateRun(t *testing.T) {
	t.Parallel()
	e := newQueuedTestEnv(t, "hang")
	runA := e.startRun(t, "a")
	chatID := e.chatIDOf(t, runA)
	waitForHistoryLen(t, e.reg, runA, 1, 5*time.Second)
	t.Cleanup(func() { _ = e.reg.Stop(runA) })

	out, err := e.reg.StartWhenBusy(context.Background(), e.wm, e.runner, e.task.ID, chatID, taskrunner.ProviderGLM, "PROMPT-ONCE", taskrunner.PermissionSettings{}, "", WhenBusyQueue, store.ChatQueueSourceHuman, 0, 0)
	if err != nil || !out.Queued {
		t.Fatalf("queue: %+v, %v", out, err)
	}
	db := e.st.DB()
	if _, err := db.Exec(`CREATE TRIGGER fail_markdelivered BEFORE UPDATE OF status ON chat_queue WHEN NEW.status='delivered' BEGIN SELECT RAISE(ABORT,'markdelivered-fail'); END;`); err != nil {
		t.Fatal(err)
	}
	// The hang scenario would also hang B's run: clear it before A is stopped.
	if err := os.WriteFile(filepath.Join(*e.task.WorktreePath, "scenario"), []byte(""), 0o644); err != nil {
		t.Fatal(err)
	}
	_ = e.reg.Stop(runA)
	waitForStatus(t, e.reg, runA, StatusStopped, 5*time.Second)

	runCount := func() (n int) {
		_ = db.QueryRow(`SELECT COUNT(*) FROM runs WHERE prompt LIKE '%PROMPT-ONCE%'`).Scan(&n)
		return
	}
	deadline := time.Now().Add(5 * time.Second)
	for runCount() == 0 {
		if time.Now().After(deadline) {
			t.Fatal("the queued prompt never started")
		}
		time.Sleep(5 * time.Millisecond)
	}
	var runB string
	if err := db.QueryRow(`SELECT id FROM runs WHERE queue_item_id = ?`, out.QueueItemID).Scan(&runB); err != nil {
		t.Fatalf("the delivered run must carry queue_item_id: %v", err)
	}
	waitForStatus(t, e.reg, runB, StatusDone, 5*time.Second)
	if item, _ := e.st.GetChatQueueItem(out.QueueItemID); item.Status != store.ChatQueueStatusQueued {
		t.Fatalf("with MarkDelivered failing the item must stay queued, got %q", item.Status)
	}

	if _, err := db.Exec(`DROP TRIGGER fail_markdelivered`); err != nil {
		t.Fatal(err)
	}
	e.reg.DeliverQueued()

	if n := runCount(); n != 1 {
		t.Fatalf("runs with PROMPT-ONCE = %d, want 1", n)
	}
	item := e.waitForQueuedStatus(t, out.QueueItemID, store.ChatQueueStatusDelivered)
	if item.RunID == nil || *item.RunID != runB {
		t.Fatalf("item run = %v, want the first run %s", item.RunID, runB)
	}
}
