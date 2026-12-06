package push_test

import (
	"context"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/events"
	"github.com/spacingmind/smind/internal/push"
	"github.com/spacingmind/smind/internal/store"
)

type recordSender struct {
	mu   sync.Mutex
	msgs []push.Message
}

func (s *recordSender) Send(_ context.Context, msgs []push.Message) ([]push.Result, error) {
	s.mu.Lock()
	s.msgs = append(s.msgs, msgs...)
	s.mu.Unlock()
	out := make([]push.Result, len(msgs))
	for i, m := range msgs {
		out[i] = push.Result{Token: m.Token, OK: true}
	}
	return out, nil
}

func (s *recordSender) count() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.msgs)
}

func newTestPushRegistry(t *testing.T, dir string) *push.Registry {
	t.Helper()
	reg, err := push.OpenRegistry(filepath.Join(dir, "push-registrations.json"))
	if err != nil {
		t.Fatal(err)
	}
	key := make([]byte, push.KeySize)
	for i := range key {
		key[i] = byte(i + 1)
	}
	if err := reg.Put(push.Registration{
		DeviceID:     "dev-1",
		Provider:     push.ProviderExpo,
		Token:        "ExponentPushToken[test-dev-1]",
		Platform:     push.PlatformAndroid,
		Key:          key,
		Kinds:        push.AllKinds,
		RegisteredAt: time.Now().UTC(),
	}); err != nil {
		t.Fatal(err)
	}
	return reg
}

func seedRootTask(t *testing.T, st *store.Store) store.Task {
	t.Helper()
	ws, err := st.CreateWorkspace(store.Workspace{Path: t.TempDir(), Title: "ws", RoutingPolicy: "hard"})
	if err != nil {
		t.Fatal(err)
	}
	task, err := st.CreateTask(store.Task{WorkspaceID: ws.ID, Title: "root-task", Status: "created"})
	if err != nil {
		t.Fatal(err)
	}
	return task
}

func TestPush_DedupeSurvivesRestart(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "smind.db")
	reg := newTestPushRegistry(t, dir)
	sender := &recordSender{}
	ctx := context.Background()

	// Part 1: delivered notification dedupe survives a daemon restart.
	st1, err := store.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	task := seedRootTask(t, st1)
	taskLookup := func(st *store.Store) func(int64) (push.TaskInfo, bool) {
		return func(id int64) (push.TaskInfo, bool) {
			tk, err := st.GetTask(id)
			if err != nil {
				return push.TaskInfo{}, false
			}
			return push.TaskInfo{Title: tk.Title, Root: tk.ParentTaskID == nil, System: tk.Kind == store.TaskKindSystem}, true
		}
	}

	n1 := push.NewNotifier(push.Deps{
		Registry: reg,
		Sender:   sender,
		Outbox:   push.NewOutbox(st1.DB()),
		Task:     taskLookup(st1),
	})
	in := push.Input{Kind: push.KindDone, Key: "run-restart-1:done", TaskID: task.ID, RunID: "run-restart-1"}
	if got := n1.Notify(ctx, in); got != 1 {
		t.Fatalf("first notify sent = %d, want 1", got)
	}
	n1.Close()
	if err := st1.Close(); err != nil {
		t.Fatal(err)
	}

	// Simulate restart: fresh Store and fresh Notifier on the same SQLite DB.
	st2, err := store.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	n2 := push.NewNotifier(push.Deps{
		Registry: reg,
		Sender:   sender,
		Outbox:   push.NewOutbox(st2.DB()),
		Task:     taskLookup(st2),
	})
	if got := n2.Notify(ctx, in); got != 0 {
		t.Fatalf("post-restart duplicate notify sent = %d, want 0", got)
	}
	if sender.count() != 1 {
		t.Fatalf("sender count after restart duplicate = %d, want 1", sender.count())
	}

	// Part 2: pending notification written by the journal consumer survives a
	// restart and is delivered exactly once.
	disp := events.NewDispatcher(st2.DB(), events.Retention{})
	consumer := push.NewConsumer(push.NewOutbox(st2.DB()), nil, nil)
	if err := disp.Register(ctx, consumer, events.FromLatest); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	if _, err := st2.CreateRun(store.Run{
		ID: "run-pending-1", TaskID: task.ID, Provider: "glm", Prompt: "p", Status: "running", StartedAt: now,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := st2.UpdateRunStatus("run-pending-1", "done", &now, "end_turn", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := disp.DispatchOnce(ctx); err != nil {
		t.Fatalf("dispatch: %v", err)
	}
	// Crash before delivery: close n2 and st2 without draining.
	n2.Close()
	if err := st2.Close(); err != nil {
		t.Fatal(err)
	}

	// Restart: n3 drains pending outbox rows and delivers exactly once.
	st3, err := store.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer st3.Close()
	n3 := push.NewNotifier(push.Deps{
		Registry: reg,
		Sender:   sender,
		Outbox:   push.NewOutbox(st3.DB()),
		Task:     taskLookup(st3),
	})
	defer n3.Close()
	if got := n3.DrainPending(ctx); got != 1 {
		t.Fatalf("post-restart drain sent = %d, want 1", got)
	}
	if got := n3.DrainPending(ctx); got != 0 {
		t.Fatalf("second drain sent = %d, want 0", got)
	}
	if sender.count() != 2 {
		t.Fatalf("total sender count = %d, want 2 (1 initial + 1 pending after restart)", sender.count())
	}
}

func TestPush_SecondNotifierSameKey_NoDuplicate(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "smind.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	task := seedRootTask(t, st)
	reg := newTestPushRegistry(t, dir)
	sender := &recordSender{}
	outbox := push.NewOutbox(st.DB())
	lookup := func(id int64) (push.TaskInfo, bool) {
		tk, err := st.GetTask(id)
		if err != nil {
			return push.TaskInfo{}, false
		}
		return push.TaskInfo{Title: tk.Title, Root: tk.ParentTaskID == nil, System: tk.Kind == store.TaskKindSystem}, true
	}

	n1 := push.NewNotifier(push.Deps{Registry: reg, Sender: sender, Outbox: outbox, Task: lookup})
	defer n1.Close()
	n2 := push.NewNotifier(push.Deps{Registry: reg, Sender: sender, Outbox: outbox, Task: lookup})
	defer n2.Close()

	in := push.Input{Kind: push.KindDone, Key: "run-shared-1:done", TaskID: task.ID, RunID: "run-shared-1"}
	ctx := context.Background()
	if got := n1.Notify(ctx, in); got != 1 {
		t.Fatalf("notifier 1 sent = %d, want 1", got)
	}
	if got := n2.Notify(ctx, in); got != 0 {
		t.Fatalf("notifier 2 sent = %d, want 0 (duplicate key must be suppressed across notifiers)", got)
	}
	if sender.count() != 1 {
		t.Fatalf("sender count = %d, want 1", sender.count())
	}
}
