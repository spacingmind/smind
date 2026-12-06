package wsapi

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/store"
)

// subscribeAll runs events.subscribe over the rig's subscriber the way the conn does.
func subscribeAll(t *testing.T, r *busRig, api *API, params string) subscribeResult {
	t.Helper()
	h := handleEventsSubscribe(r.sub, api.jb)
	out, err := h(context.Background(), nil, json.RawMessage(params))
	must(t, err)
	return out.(subscribeResult)
}

func allTopicsJSON(afterSeq string) string {
	topics := []string{TopicTaskStatus, TopicRunStatus, TopicChatCreated, TopicWorkspaceCreated, TopicTaskCreated}
	b, _ := json.Marshal(topics)
	return `{"topics":` + string(b) + afterSeq + `}`
}

// TestSubscribe_AfterSeq_ReplaysMissed: a client that reconnects with the last
// seq it applied gets ONE resume naming, by id, what changed after it (and
// nothing from before it); the result says seqs are journal seqs.
func TestSubscribe_AfterSeq_ReplaysMissed(t *testing.T) {
	env := newJournalEnv(t)
	db := env.db
	ws, err := db.CreateWorkspace(store.Workspace{Path: "/repo", Title: "repo", RoutingPolicy: "hard"})
	must(t, err)
	task, err := db.CreateTask(store.Task{WorkspaceID: ws.ID, Title: "t", Status: "created"})
	must(t, err)
	tr := &recTransport{}
	r := newBusRig(t, tr)
	api := env.journalAPI(r.bus)
	must(t, api.SetBusFromJournal(context.Background(), true))
	heads := journalSeqs(t, db, 0)
	after := heads[len(heads)-1]

	// The client is away: a chat appears, a run starts and the task finishes.
	chat, err := db.CreateChat(task.ID, "main")
	must(t, err)
	_, err = db.CreateRun(store.Run{ID: "run-1", TaskID: task.ID, ChatID: chat.ID, Provider: "claude", Prompt: "p", Status: "running", StartedAt: time.Now().UTC()})
	must(t, err)
	_, err = db.UpdateTaskStatus(task.ID, "done")
	must(t, err)

	res := subscribeAll(t, r, api, allTopicsJSON(`,"afterSeq":`+seqArg(after)))
	r.stop()
	if !res.Journal || res.Seq <= after {
		t.Fatalf("result = %+v, want journal true and seq past %d", res, after)
	}
	got := tr.got()
	if len(got) != 1 || got[0].Topic != TopicResume {
		t.Fatalf("wire = %v, want exactly one resume", topicsOf(got))
	}
	var p resumePayload
	must(t, json.Unmarshal(got[0].Payload, &p))
	if p.FromSeq != after || p.Seq != res.Seq || got[0].Seq != res.Seq {
		t.Fatalf("resume = %+v (wire seq %d), want from %d to %d", p, got[0].Seq, after, res.Seq)
	}
	want := map[resumeChange]bool{
		{Topic: TopicChatCreated, TaskID: task.ID, ChatID: chat.ID, WorkspaceID: ws.ID}:               true,
		{Topic: TopicRunStatus, TaskID: task.ID, RunID: "run-1", ChatID: chat.ID, WorkspaceID: ws.ID}: true,
		{Topic: TopicTaskStatus, TaskID: task.ID, WorkspaceID: ws.ID}:                                 true,
	}
	for _, c := range p.Changes {
		if c.Topic == TopicWorkspaceCreated || c.Topic == TopicTaskCreated {
			t.Fatalf("resume names %+v, a change from before afterSeq", c)
		}
		delete(want, c)
	}
	if len(want) != 0 {
		t.Fatalf("resume %+v lacks %+v", p.Changes, want)
	}
}

// TestSubscribe_BelowFloor_Resync: a client whose seq was pruned (or is past
// the head) gets resync{seq: head, reason: floor} and no resume.
func TestSubscribe_BelowFloor_Resync(t *testing.T) {
	env := newJournalEnv(t)
	db := env.db
	ws, err := db.CreateWorkspace(store.Workspace{Path: "/repo", Title: "repo", RoutingPolicy: "hard"})
	must(t, err)
	task, err := db.CreateTask(store.Task{WorkspaceID: ws.ID, Title: "t", Status: "created"})
	must(t, err)
	_, err = db.UpdateTaskStatus(task.ID, "running")
	must(t, err)
	_, err = db.UpdateTaskStatus(task.ID, "done")
	must(t, err)
	seqs := journalSeqs(t, db, 0)
	head := seqs[len(seqs)-1]
	// Prune the oldest rows: the floor moves to seqs[1].
	_, err = db.DB().Exec(`DELETE FROM events WHERE seq <= ?`, seqs[1])
	must(t, err)
	tr := &recTransport{}
	r := newBusRig(t, tr)
	api := env.journalAPI(r.bus)
	must(t, api.SetBusFromJournal(context.Background(), true))

	subscribeAll(t, r, api, allTopicsJSON(`,"afterSeq":`+seqArg(seqs[0])))
	subscribeAll(t, r, api, allTopicsJSON(`,"afterSeq":`+seqArg(head+100)))
	r.stop()
	got := tr.got()
	if len(got) != 2 {
		t.Fatalf("wire = %v, want two resyncs", topicsOf(got))
	}
	for _, e := range got {
		var p resyncPayload
		must(t, json.Unmarshal(e.Payload, &p))
		if e.Topic != TopicResync || p.Seq != head || p.Reason != resyncBelowFloor || e.Seq != head {
			t.Fatalf("event %s seq %d payload %+v, want resync head %d reason floor", e.Topic, e.Seq, p, head)
		}
	}
}

// TestSubscribe_NoJournal_NoResume: with the flag off seqs are per-connection
// counters, so the result says so and afterSeq is ignored.
func TestSubscribe_NoJournal_NoResume(t *testing.T) {
	env := newJournalEnv(t)
	tr := &recTransport{}
	r := newBusRig(t, tr)
	api := env.journalAPI(r.bus)
	res := subscribeAll(t, r, api, allTopicsJSON(`,"afterSeq":3`))
	r.stop()
	if res.Journal || res.Seq != 0 || len(tr.got()) != 0 {
		t.Fatalf("result %+v, wire %v: want no journal and nothing sent", res, topicsOf(tr.got()))
	}
}

func seqArg(n int64) string {
	b, _ := json.Marshal(n)
	return string(b)
}
