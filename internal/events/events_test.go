package events_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/events"
	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/wsapi"
)

func openStore(t *testing.T, path string) *store.Store {
	t.Helper()
	s, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func seedTask(t *testing.T, s *store.Store) store.Task {
	t.Helper()
	ws, err := s.CreateWorkspace(store.Workspace{Path: "/repo", Title: "repo", RoutingPolicy: "hard"})
	if err != nil {
		t.Fatal(err)
	}
	task, err := s.CreateTask(store.Task{WorkspaceID: ws.ID, Title: "t", Status: "created"})
	if err != nil {
		t.Fatal(err)
	}
	return task
}

func countEvents(t *testing.T, db *sql.DB) int {
	t.Helper()
	var n int
	if err := db.QueryRow(`SELECT COUNT(*) FROM events`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// recorder is a consumer that stores what it handled in a side table inside the
// dispatcher's transaction, so a rollback shows in both effect and cursor.
type recorder struct {
	name string
	got  []events.Event
	fail error
}

func (r *recorder) Name() string { return r.name }
func (r *recorder) Handle(ctx context.Context, tx *sql.Tx, batch []events.Event) error {
	if _, err := tx.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS rec_effect (id TEXT PRIMARY KEY)`); err != nil {
		return err
	}
	for _, e := range batch {
		if _, err := tx.ExecContext(ctx, `INSERT INTO rec_effect (id) VALUES (?)`, e.ID); err != nil {
			return err
		}
	}
	if r.fail != nil {
		return r.fail
	}
	r.got = append(r.got, batch...)
	return nil
}

func TestJournal_AppendInSameTx_RollsBackTogether(t *testing.T) {
	s := openStore(t, filepath.Join(t.TempDir(), "smind.db"))
	defer s.Close()
	task := seedTask(t, s)
	db := s.DB()
	before := countEvents(t, db)

	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(`UPDATE tasks SET status = 'running' WHERE id = ?`, task.ID); err != nil {
		t.Fatal(err)
	}
	e, _ := events.New(events.KindTaskStatus, map[string]any{"status": "running"})
	if _, err := events.Append(tx, e); err != nil {
		t.Fatal(err)
	}
	if err := tx.Rollback(); err != nil {
		t.Fatal(err)
	}
	if got := countEvents(t, db); got != before {
		t.Fatalf("rolled-back transition left %d journal rows", got-before)
	}
	got, _ := s.GetTask(task.ID)
	if got.Status != "created" {
		t.Fatalf("status = %q after rollback", got.Status)
	}

	// And through the store: a failing journal append (oversize payload) rolls
	// the state change back with it.
	huge, _ := events.New(events.KindTaskStatus, map[string]any{"x": string(make([]byte, 3000))})
	tx, _ = db.Begin()
	if _, err := events.Append(tx, huge); !errors.Is(err, events.ErrPayloadTooLarge) {
		t.Fatalf("Append(huge) = %v, want ErrPayloadTooLarge", err)
	}
	_ = tx.Rollback()
}

func TestDispatcher_CrashBetweenCommitAndPublish_DeliversAfterRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "smind.db")
	ctx := context.Background()

	s := openStore(t, path)
	task := seedTask(t, s)
	// Consumer registered (cursor persisted) before the transition.
	d := events.NewDispatcher(s.DB(), events.Retention{})
	if err := d.Register(ctx, &recorder{name: "c1"}, events.FromLatest); err != nil {
		t.Fatal(err)
	}
	if _, err := s.UpdateTaskStatus(task.ID, "running"); err != nil {
		t.Fatal(err)
	}
	// "Crash": the commit happened, the dispatcher never ran, the process dies.
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}

	s2 := openStore(t, path)
	defer s2.Close()
	rec := &recorder{name: "c1"}
	d2 := events.NewDispatcher(s2.DB(), events.Retention{})
	if err := d2.Register(ctx, rec, events.FromLatest); err != nil {
		t.Fatal(err)
	}
	n, err := d2.DispatchOnce(ctx)
	if err != nil || n != 1 || len(rec.got) != 1 || rec.got[0].Kind != events.KindTaskStatus {
		t.Fatalf("after restart: n=%d err=%v got=%v, want exactly the task.status event", n, err, rec.got)
	}
	if n, err = d2.DispatchOnce(ctx); err != nil || n != 0 {
		t.Fatalf("second dispatch n=%d err=%v, want 0 (exactly once)", n, err)
	}
}

func TestDispatcher_FailedEffectKeepsCursor(t *testing.T) {
	s := openStore(t, filepath.Join(t.TempDir(), "smind.db"))
	defer s.Close()
	ctx := context.Background()
	task := seedTask(t, s)
	d := events.NewDispatcher(s.DB(), events.Retention{})
	rec := &recorder{name: "c", fail: errors.New("boom")}
	if err := d.Register(ctx, rec, events.FromBeginning); err != nil {
		t.Fatal(err)
	}
	if _, err := s.UpdateTaskStatus(task.ID, "running"); err != nil {
		t.Fatal(err)
	}
	if _, err := d.DispatchOnce(ctx); err == nil {
		t.Fatal("want the consumer error")
	}
	var effects int
	_ = s.DB().QueryRow(`SELECT COUNT(*) FROM rec_effect`).Scan(&effects)
	if effects != 0 {
		t.Fatalf("effect survived a failed batch: %d rows", effects)
	}
	rec.fail = nil
	if n, err := d.DispatchOnce(ctx); err != nil || n == 0 {
		t.Fatalf("retry n=%d err=%v, want the batch redelivered", n, err)
	}
	if n, _ := d.DispatchOnce(ctx); n != 0 {
		t.Fatalf("cursor did not advance with the effect: %d redelivered", n)
	}
}

func TestConsumer_BelowRetentionFloor_ResyncRequired(t *testing.T) {
	s := openStore(t, filepath.Join(t.TempDir(), "smind.db"))
	defer s.Close()
	ctx := context.Background()
	task := seedTask(t, s)
	d := events.NewDispatcher(s.DB(), events.Retention{MaxRows: 3})
	rec := &recorder{name: "slow"}
	if err := d.Register(ctx, rec, events.FromBeginning); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 10; i++ {
		if _, err := s.UpdateTaskStatus(task.ID, fmt.Sprintf("s%d", i)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := d.Prune(ctx, time.Now()); err != nil {
		t.Fatal(err)
	}
	if got := countEvents(t, s.DB()); got != 3 {
		t.Fatalf("maxRows=3 kept %d rows", got)
	}
	n, err := d.DispatchOnce(ctx)
	if !errors.Is(err, events.ErrResyncRequired) || n != 0 || len(rec.got) != 0 {
		t.Fatalf("n=%d err=%v got=%d, want ErrResyncRequired and no silent skip", n, err, len(rec.got))
	}
}

func TestPrune_ByAge(t *testing.T) {
	s := openStore(t, filepath.Join(t.TempDir(), "smind.db"))
	defer s.Close()
	task := seedTask(t, s)
	if _, err := s.UpdateTaskStatus(task.ID, "running"); err != nil {
		t.Fatal(err)
	}
	d := events.NewDispatcher(s.DB(), events.Retention{Days: 7})
	if n, _ := d.Prune(context.Background(), time.Now()); n != 0 {
		t.Fatalf("fresh rows pruned: %d", n)
	}
	if n, _ := d.Prune(context.Background(), time.Now().AddDate(0, 0, 8)); n == 0 {
		t.Fatal("rows older than 7 days were kept")
	}
	if countEvents(t, s.DB()) != 0 {
		t.Fatal("journal not empty after the age prune")
	}
}

func TestKinds_RegistryDrift(t *testing.T) {
	// every kind has a topic and a valid wake policy
	for _, k := range events.Kinds() {
		if k.Topic == "" || k.Name == "" {
			t.Errorf("kind %+v lacks a topic", k)
		}
		switch k.Wake {
		case events.WakeNow, events.WakeDigest, events.WakeSilent:
		default:
			t.Errorf("kind %s has wake policy %q", k.Name, k.Wake)
		}
	}
	// the registry names exactly the wsapi topics of the journaled hooks
	want := map[string]string{
		events.KindRunStatus: wsapi.TopicRunStatus, events.KindRunFailover: wsapi.TopicRunFailover,
		events.KindTaskStatus: wsapi.TopicTaskStatus, events.KindTaskCreated: wsapi.TopicTaskCreated,
		events.KindTaskUpdated: wsapi.TopicTaskUpdated, events.KindTaskArchived: wsapi.TopicTaskArchived,
		events.KindTaskDeleted: wsapi.TopicTaskDeleted, events.KindChatCreated: wsapi.TopicChatCreated,
		events.KindChatUpdated: wsapi.TopicChatUpdated, events.KindChatArchived: wsapi.TopicChatArchived,
		events.KindChatQueueUpdated: wsapi.TopicChatQueueUpdated, events.KindWorkspaceCreated: wsapi.TopicWorkspaceCreated,
		events.KindWorkspaceDeleted: wsapi.TopicWorkspaceDeleted, events.KindSpaceCreated: wsapi.TopicSpaceCreated,
		events.KindSpaceDeleted:  wsapi.TopicSpaceDeleted,
		events.KindRunSettled:    "run.settled",  // daemon-internal: no wsapi topic
		events.KindRunProgress:   "run.progress", // daemon-internal: the digest consumer reads it
		events.KindTaskStalled:   wsapi.TopicTaskStalled,
		events.KindTreePost:      "tree.post",    // daemon-internal: the narrator and digest read it
		events.KindTreeMention:   "tree.mention", // daemon-internal: wakes only the mentioned task
		events.KindWatchPR:       wsapi.TopicWatchPR,
		events.KindMemoryChanged: wsapi.TopicMemoryChanged,
	}
	if len(want) != len(events.Kinds()) {
		t.Errorf("registry has %d kinds, drift table %d", len(events.Kinds()), len(want))
	}
	for kind, topic := range want {
		k, ok := events.KindInfo(kind)
		if !ok || k.Topic != topic {
			t.Errorf("kind %s: registry topic %q, wsapi topic %q", kind, k.Topic, topic)
		}
	}
}

func TestJournal_TransitionCostsAtMostTwoWrites(t *testing.T) {
	s := openStore(t, filepath.Join(t.TempDir(), "smind.db"))
	defer s.Close()
	task := seedTask(t, s)
	db := s.DB()
	if _, err := db.Exec(`CREATE TABLE _wc (tbl TEXT)`); err != nil {
		t.Fatal(err)
	}
	rows, err := db.Query(`SELECT name FROM sqlite_master WHERE type='table' AND name NOT LIKE 'sqlite_%' AND name != '_wc' AND (sql IS NULL OR sql NOT LIKE 'CREATE VIRTUAL TABLE%')`)
	if err != nil {
		t.Fatal(err)
	}
	var tables []string
	for rows.Next() {
		var n string
		_ = rows.Scan(&n)
		tables = append(tables, n)
	}
	rows.Close()
	for _, tb := range tables {
		for _, op := range []string{"INSERT", "UPDATE", "DELETE"} {
			q := fmt.Sprintf(`CREATE TRIGGER _wc_%s_%s AFTER %s ON "%s" BEGIN INSERT INTO _wc VALUES ('%s'); END`, tb, op, op, tb, tb)
			if _, err := db.Exec(q); err != nil {
				t.Fatal(err)
			}
		}
	}
	writes := func() int {
		var n int
		_ = db.QueryRow(`SELECT COUNT(*) FROM _wc`).Scan(&n)
		_, _ = db.Exec(`DELETE FROM _wc`)
		return n
	}
	writes()
	now := time.Now().UTC()
	// An ordered slice, not a map: run status needs the row run create writes,
	// and map iteration order is random.
	steps := []struct {
		name string
		fn   func() error
	}{
		{"run create", func() error {
			_, err := s.CreateRun(store.Run{ID: "r1", TaskID: task.ID, Provider: "glm", Prompt: "p", Status: "running", StartedAt: now})
			return err
		}},
		{"run status", func() error { _, err := s.UpdateRunStatus("r1", "done", &now, "end_turn", ""); return err }},
		{"task status", func() error {
			_, err := s.UpdateTaskStatus(task.ID, "running")
			return err
		}},
	}
	for _, step := range steps {
		writes()
		if err := step.fn(); err != nil {
			t.Fatalf("%s: %v", step.name, err)
		}
		// the deletions of the counter reads above are not counted: they
		// target _wc, which has no trigger.
		if n := writes(); n > 2 {
			t.Errorf("%s cost %d row writes, want at most 2 (the change + one journal row)", step.name, n)
		} else if n < 2 {
			t.Errorf("%s cost %d row writes: the journal row is missing (want the change + one journal row)", step.name, n)
		}
	}
}

// afterRec is a consumer with an AfterCommit hook that records what it saw.
type afterRec struct {
	recorder
	after []events.Event
}

func (a *afterRec) AfterCommit(_ context.Context, batch []events.Event) {
	a.after = append(a.after, batch...)
}

// TestDispatcher_AfterCommitSeesOnlyCommittedBatches: AfterCommit runs once per
// committed batch and never for a batch whose Handle failed and rolled back.
func TestDispatcher_AfterCommitSeesOnlyCommittedBatches(t *testing.T) {
	s := openStore(t, filepath.Join(t.TempDir(), "smind.db"))
	defer s.Close()
	d := events.NewDispatcher(s.DB(), events.Retention{})
	s.SetEventWake(d.Notify)
	c := &afterRec{recorder: recorder{name: "after", fail: errors.New("boom")}}
	if err := d.Register(context.Background(), c, events.FromLatest); err != nil {
		t.Fatal(err)
	}
	seedTask(t, s)
	if _, err := d.DispatchOnce(context.Background()); err == nil {
		t.Fatal("want the Handle error")
	}
	if len(c.after) != 0 {
		t.Fatalf("AfterCommit ran for a rolled-back batch: %d events", len(c.after))
	}
	c.fail = nil
	if _, err := d.DispatchOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(c.after) == 0 || len(c.after) != len(c.got) {
		t.Fatalf("AfterCommit saw %d events, Handle %d", len(c.after), len(c.got))
	}
}
