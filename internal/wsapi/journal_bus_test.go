package wsapi

import (
	"context"
	"encoding/json"
	"path/filepath"
	"reflect"
	"sync"
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/events"
	"github.com/spacingmind/smind/internal/runs"
	"github.com/spacingmind/smind/internal/store"
)

// recTransport records what a connection's pump writes. When gate is set,
// Send blocks on it after announcing itself on entered.
type recTransport struct {
	mu      sync.Mutex
	sent    []wireEvent
	gate    chan struct{}
	entered chan struct{}
}

type wireEvent struct {
	Topic   string          `json:"topic"`
	Seq     int64           `json:"seq"`
	Payload json.RawMessage `json:"payload"`
}

func (r *recTransport) Receive() ([]byte, error) { select {} }
func (r *recTransport) Close() error             { return nil }
func (r *recTransport) Send(b []byte) error {
	var env struct {
		Event wireEvent `json:"event"`
	}
	_ = json.Unmarshal(b, &env)
	if r.gate != nil {
		select {
		case r.entered <- struct{}{}:
		default:
		}
		<-r.gate
	}
	r.mu.Lock()
	r.sent = append(r.sent, env.Event)
	r.mu.Unlock()
	return nil
}
func (r *recTransport) got() []wireEvent {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]wireEvent(nil), r.sent...)
}

// busRig is one bus with a subscriber whose pump writes to a recTransport.
type busRig struct {
	bus    *eventBus
	tr     *recTransport
	sub    *subscriber
	cancel context.CancelFunc
	done   chan struct{}
}

func newBusRig(t *testing.T, tr *recTransport) *busRig {
	t.Helper()
	bus := newEventBus()
	sub := newSubscriber()
	all := make([]string, 0, len(knownTopics))
	for k := range knownTopics {
		all = append(all, k)
	}
	sub.subscribe(all)
	bus.register(sub)
	ctx, cancel := context.WithCancel(context.Background())
	r := &busRig{bus: bus, tr: tr, sub: sub, cancel: cancel, done: make(chan struct{})}
	c := newConn(tr, nil)
	go func() { c.pumpEvents(ctx, sub); close(r.done) }()
	t.Cleanup(r.stop)
	return r
}

// stop ends the pump once its queue is drained.
func (r *busRig) stop() {
	r.cancel()
	<-r.done
}

type journalEnv struct {
	db   *store.Store
	disp *events.Dispatcher
}

func newJournalEnv(t *testing.T) journalEnv {
	t.Helper()
	db, err := store.Open(filepath.Join(t.TempDir(), "smind.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	d := events.NewDispatcher(db.DB(), events.Retention{})
	db.SetEventWake(d.Notify)
	return journalEnv{db: db, disp: d}
}

func statusOfRun(r store.Run) runs.RunStatus {
	return runs.RunStatus{ID: r.ID, TaskID: r.TaskID, ChatID: r.ChatID, Status: runs.Status(r.Status), StopReason: r.StopReason}
}

// journalAPI wires a journal consumer for bus onto env, as serve.go does.
func (e journalEnv) journalAPI(bus *eventBus) *API {
	jb := &journalBus{bus: bus, db: e.db, runState: func(id string) (runs.RunStatus, error) {
		r, err := e.db.GetRun(id)
		return statusOfRun(r), err
	}}
	a := &API{bus: bus, jb: jb}
	a.SetEventDispatcher(e.disp)
	return a
}

func (e journalEnv) dispatch(t *testing.T) {
	t.Helper()
	if _, err := e.disp.DispatchOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
}

// strip removes seq so two paths compare by topic and payload.
func strip(evs []wireEvent) []wireEvent {
	out := make([]wireEvent, len(evs))
	for i, e := range evs {
		out[i] = wireEvent{Topic: e.Topic, Payload: e.Payload}
	}
	return out
}

func topicsOf(evs []wireEvent) []string {
	var out []string
	for _, e := range evs {
		out = append(out, e.Topic)
	}
	return out
}

// TestBus_EquivalentToNotifierPath drives one scenario (workspace, task and chat
// created, run start, permission request, queue change, run and task done)
// once, feeding two buses from the same transitions: A with the flag off (the
// notifier hooks publish) and B with it on (the journal consumer publishes; its
// notifier hooks are still called and must stay silent). Topic order and every
// payload are byte-equal, apart from seq.
func TestBus_EquivalentToNotifierPath(t *testing.T) {
	env := newJournalEnv(t)
	trA, trB := &recTransport{}, &recTransport{}
	a, b := newBusRig(t, trA), newBusRig(t, trB)
	api := env.journalAPI(b.bus)
	if err := api.SetBusFromJournal(context.Background(), true); err != nil {
		t.Fatal(err)
	}
	wnA := busWorkspaceNotifier{bus: a.bus, db: env.db}
	wnB := busWorkspaceNotifier{bus: b.bus, db: env.db}
	rnA := busRunNotifier{bus: a.bus, db: env.db, git: nil}
	rnB := busRunNotifier{bus: b.bus, db: env.db, git: nil}
	db := env.db

	ws, err := db.CreateWorkspace(store.Workspace{Path: "/repo", Title: "repo", RoutingPolicy: "hard"})
	must(t, err)
	wnA.NotifyWorkspaceCreated(ws)
	wnB.NotifyWorkspaceCreated(ws)
	task, err := db.CreateTask(store.Task{WorkspaceID: ws.ID, Title: "t", Status: "created"})
	must(t, err)
	wnA.NotifyTaskCreated(task)
	wnB.NotifyTaskCreated(task)
	chat, err := db.CreateChat(task.ID, "main")
	must(t, err)
	wnA.NotifyChatCreated(chat)
	wnB.NotifyChatCreated(chat)
	env.dispatch(t)

	run, err := db.CreateRun(store.Run{ID: "run-1", TaskID: task.ID, ChatID: chat.ID, Provider: "claude", Prompt: "p", Status: "running", StartedAt: time.Now().UTC()})
	must(t, err)
	rnA.NotifyRunStatus(statusOfRun(run))
	rnB.NotifyRunStatus(statusOfRun(run))
	env.dispatch(t)

	// Permission pending has no journal row: it is direct on both buses.
	rnA.NotifyPermissionPending(run.ID, task.ID, chat.ID, "req-1", "Run ls", nil)
	rnB.NotifyPermissionPending(run.ID, task.ID, chat.ID, "req-1", "Run ls", nil)

	_, err = db.EnqueueChatPrompt(chat.ID, "next", "", "human", 0, 0, 0)
	must(t, err)
	items, err := db.ListChatQueue(chat.ID)
	must(t, err)
	rnA.NotifyChatQueueUpdated(chat.ID, items)
	rnB.NotifyChatQueueUpdated(chat.ID, items)
	env.dispatch(t)

	fin := time.Now().UTC()
	run, err = db.UpdateRunStatus(run.ID, "done", &fin, "end_turn", "")
	must(t, err)
	rnA.NotifyRunStatus(statusOfRun(run))
	rnB.NotifyRunStatus(statusOfRun(run))
	env.dispatch(t)

	_, err = db.UpdateTaskStatus(task.ID, "done")
	must(t, err)
	wnA.NotifyTaskStatus(task.ID, "done")
	wnB.NotifyTaskStatus(task.ID, "done")
	env.dispatch(t)

	a.stop()
	b.stop()
	gotA, gotB := trA.got(), trB.got()
	want := []string{"workspace.created", "task.created", "chat.created", "run.status", "permission.pending", "chat.queueUpdated", "run.status", "task.status"}
	if !reflect.DeepEqual(topicsOf(gotA), want) {
		t.Fatalf("notifier path topics = %v, want %v", topicsOf(gotA), want)
	}
	if !reflect.DeepEqual(topicsOf(gotB), want) {
		t.Fatalf("journal path topics = %v, want %v", topicsOf(gotB), want)
	}
	sa, sb := strip(gotA), strip(gotB)
	for i := range sa {
		if string(sa[i].Payload) != string(sb[i].Payload) {
			t.Errorf("%s payload differs:\n notifier %s\n journal  %s", sa[i].Topic, sa[i].Payload, sb[i].Payload)
		}
	}
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func seqsOf(evs []wireEvent) []int64 {
	var out []int64
	for _, e := range evs {
		out = append(out, e.Seq)
	}
	return out
}

// journalSeqs returns the seqs of the journal rows after afterSeq, in order.
func journalSeqs(t *testing.T, db *store.Store, afterSeq int64) []int64 {
	t.Helper()
	rows, err := db.DB().Query(`SELECT seq FROM events WHERE seq > ? ORDER BY seq`, afterSeq)
	must(t, err)
	defer rows.Close()
	var out []int64
	for rows.Next() {
		var s int64
		must(t, rows.Scan(&s))
		out = append(out, s)
	}
	return out
}

// TestBus_SeqMonotonicAcrossTopics: events of different topics carry their
// journal seq, strictly increasing, not a per-connection counter.
func TestBus_SeqMonotonicAcrossTopics(t *testing.T) {
	env := newJournalEnv(t)
	db := env.db
	// Rows before the flag turns on push the journal seq past a fresh counter.
	ws, err := db.CreateWorkspace(store.Workspace{Path: "/repo", Title: "repo", RoutingPolicy: "hard"})
	must(t, err)
	task, err := db.CreateTask(store.Task{WorkspaceID: ws.ID, Title: "t", Status: "created"})
	must(t, err)
	tr := &recTransport{}
	r := newBusRig(t, tr)
	api := env.journalAPI(r.bus)
	must(t, api.SetBusFromJournal(context.Background(), true))
	head := journalSeqs(t, db, 0)
	after := head[len(head)-1]

	_, err = db.UpdateTaskStatus(task.ID, "running")
	must(t, err)
	chat, err := db.CreateChat(task.ID, "main")
	must(t, err)
	_, err = db.CreateRun(store.Run{ID: "run-1", TaskID: task.ID, ChatID: chat.ID, Provider: "claude", Prompt: "p", Status: "running", StartedAt: time.Now().UTC()})
	must(t, err)
	_, err = db.UpdateTaskStatus(task.ID, "done")
	must(t, err)
	env.dispatch(t)
	r.stop()

	got := tr.got()
	if len(got) < 4 {
		t.Fatalf("got %d events, want at least 4: %v", len(got), topicsOf(got))
	}
	want := journalSeqs(t, db, after)
	// task.status, chat.created, run.status, task.status: one journal row each.
	if !reflect.DeepEqual(seqsOf(got), want) {
		t.Fatalf("wire seqs = %v (%v), want the journal seqs %v", seqsOf(got), topicsOf(got), want)
	}
	for i := 1; i < len(got); i++ {
		if got[i].Seq <= got[i-1].Seq {
			t.Fatalf("seq not increasing: %v", seqsOf(got))
		}
	}
	if got[0].Seq <= 1 {
		t.Fatalf("first seq = %d, want the journal seq (> 1)", got[0].Seq)
	}
}

// TestBus_OverflowSendsResyncWithSeq: a connection that falls behind gets
// resync{seq} with the last journal seq it was sent, and no event.dropped.
func TestBus_OverflowSendsResyncWithSeq(t *testing.T) {
	tr := &recTransport{gate: make(chan struct{}), entered: make(chan struct{}, 1)}
	r := newBusRig(t, tr)
	r.bus.journal.Store(true)
	r.bus.publishJournaled(Event{Topic: TopicTaskStatus, Payload: taskStatusPayload{TaskID: 1, Status: "x"}, Seq: 10})
	<-tr.entered // the pump is blocked writing seq 10
	for i := 0; i < subscriberQueueCap+44; i++ {
		r.bus.publishJournaled(Event{Topic: TopicTaskStatus, Payload: taskStatusPayload{TaskID: 1, Status: "y"}, Seq: int64(11 + i)})
	}
	close(tr.gate)
	r.stop()
	got := tr.got()
	if len(got) < 2 {
		t.Fatalf("got %v", topicsOf(got))
	}
	if got[0].Seq != 10 {
		t.Fatalf("first seq = %d, want 10", got[0].Seq)
	}
	if got[1].Topic != TopicResync || got[1].Seq != 10 {
		t.Fatalf("second = %s seq %d, want resync seq 10", got[1].Topic, got[1].Seq)
	}
	var p resyncPayload
	must(t, json.Unmarshal(got[1].Payload, &p))
	if p.Seq != 10 || p.Count != 44 {
		t.Fatalf("resync payload = %+v, want seq 10 count 44", p)
	}
	for _, e := range got {
		if e.Topic == "event.dropped" {
			t.Fatalf("event.dropped sent in journal mode")
		}
	}
}

// TestBus_FlagFlip_NoDoubleDelivery: each transition reaches the connection
// once as the flag flips on and off, including a row committed while on and
// not yet dispatched when it flips off.
func TestBus_FlagFlip_NoDoubleDelivery(t *testing.T) {
	env := newJournalEnv(t)
	db := env.db
	tr := &recTransport{}
	r := newBusRig(t, tr)
	api := env.journalAPI(r.bus)
	wn := busWorkspaceNotifier{bus: r.bus, db: db}
	ws, err := db.CreateWorkspace(store.Workspace{Path: "/repo", Title: "repo", RoutingPolicy: "hard"})
	must(t, err)
	task, err := db.CreateTask(store.Task{WorkspaceID: ws.ID, Title: "t", Status: "created"})
	must(t, err)
	step := func(status string) {
		_, err := db.UpdateTaskStatus(task.ID, status)
		must(t, err)
		wn.NotifyTaskStatus(task.ID, status) // the production caller always calls the notifier
	}
	ctx := context.Background()

	step("s1") // flag off: notifier path
	env.dispatch(t)
	must(t, api.SetBusFromJournal(ctx, true))
	step("s2") // on: journal path
	env.dispatch(t)
	step("s3") // on, committed but not dispatched when the flag flips off
	must(t, api.SetBusFromJournal(ctx, false))
	step("s4") // off again: notifier path
	env.dispatch(t)
	must(t, api.SetBusFromJournal(ctx, true))
	step("s5")
	env.dispatch(t)
	r.stop()

	var statuses []string
	for _, e := range tr.got() {
		if e.Topic != TopicTaskStatus {
			continue
		}
		var p taskStatusPayload
		must(t, json.Unmarshal(e.Payload, &p))
		statuses = append(statuses, p.Status)
	}
	want := []string{"s1", "s2", "s3", "s4", "s5"}
	if !reflect.DeepEqual(statuses, want) {
		t.Fatalf("delivered statuses = %v, want each exactly once %v", statuses, want)
	}
}

// TestBus_UnjournaledTopic_SeqZero: a topic with no journal row still
// publishes directly while the flag is on, with seq 0 (live-only).
func TestBus_UnjournaledTopic_SeqZero(t *testing.T) {
	tr := &recTransport{}
	r := newBusRig(t, tr)
	r.bus.journal.Store(true)
	r.bus.Publish(Event{Topic: TopicPermissionPending, Payload: map[string]string{"requestId": "r1"}})
	r.bus.publishJournaled(Event{Topic: TopicTaskStatus, Payload: taskStatusPayload{TaskID: 1, Status: "x"}, Seq: 42})
	r.bus.Publish(Event{Topic: TopicConfigUpdated, Payload: map[string]string{"key": ""}})
	r.stop()
	got := tr.got()
	if !reflect.DeepEqual(topicsOf(got), []string{"permission.pending", "task.status", "config.updated"}) {
		t.Fatalf("topics = %v", topicsOf(got))
	}
	if !reflect.DeepEqual(seqsOf(got), []int64{0, 42, 0}) {
		t.Fatalf("seqs = %v, want [0 42 0]", seqsOf(got))
	}
}
