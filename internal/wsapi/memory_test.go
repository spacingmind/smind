package wsapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/spacingmind/smind/internal/runs"
	"github.com/spacingmind/smind/internal/store"
)

type memoryEnv struct {
	db    *store.Store
	hs    map[string]handlerFunc
	task  store.Task
	other store.Task
	agent *requestContext
	human *requestContext

	mu     sync.Mutex
	events []memoryChangedPayload
}

func newMemoryEnv(t *testing.T) *memoryEnv {
	t.Helper()
	wm, db := newTestWorkspaceManager(t)
	reg, err := runs.New(db)
	if err != nil {
		t.Fatalf("runs.New: %v", err)
	}
	t.Cleanup(reg.CloseAll)
	bus := newEventBus()
	task := newTestTask(t, wm, "")
	other, err := wm.CreateTask(task.WorkspaceID, nil, "Other")
	if err != nil {
		t.Fatalf("CreateTask: %v", err)
	}
	e := &memoryEnv{db: db, hs: memoryHandlers(db, reg, bus), task: task, other: other,
		agent: &requestContext{runScoped: true, ident: runIdentity{taskID: task.ID, runID: "r1"}},
		human: &requestContext{local: true}}
	bus.setTap(func(ev Event) {
		if p, ok := ev.Payload.(memoryChangedPayload); ok && ev.Topic == TopicMemoryChanged {
			e.mu.Lock()
			e.events = append(e.events, p)
			e.mu.Unlock()
		}
	})
	return e
}

func (e *memoryEnv) call(t *testing.T, rc *requestContext, method, params string) (any, error) {
	t.Helper()
	return e.hs[method](context.Background(), rc, json.RawMessage(params))
}

func (e *memoryEnv) write(t *testing.T, params string) memoryWriteResult {
	t.Helper()
	res, err := e.call(t, e.agent, "memory.write", params)
	if err != nil {
		t.Fatalf("memory.write %s: %v", params, err)
	}
	return res.(memoryWriteResult)
}

func wantMemoryCode(t *testing.T, err error, code, what string) {
	t.Helper()
	var ce *rpcCodeError
	if !errors.As(err, &ce) || ce.code != code {
		t.Fatalf("%s: err=%v, want code %s", what, err, code)
	}
}

func TestMemory_DecisionWrite_NeedsApproval(t *testing.T) {
	t.Parallel()
	e := newMemoryEnv(t)
	fact := e.write(t, `{"kind":"fact","body":"CI caches Go modules."}`)
	if fact.Pending || fact.Entry.Status != store.MemoryStatusActive || fact.Entry.Author != store.MemoryAgentAuthor(e.task.ID) || fact.Entry.SourceRunID != "r1" {
		t.Fatalf("fact = %+v", fact)
	}
	dec := e.write(t, `{"kind":"decision","body":"Use squash merges."}`)
	if !dec.Pending || dec.Entry.Status != store.MemoryStatusPending {
		t.Fatalf("decision = %+v, want pending", dec)
	}
	// Agents never see a pending entry; the Human's list does.
	res, err := e.call(t, e.agent, "memory.search", `{"query":"squash"}`)
	if err != nil {
		t.Fatal(err)
	}
	if got := res.(map[string]any)["entries"].([]store.MemoryEntry); len(got) != 0 {
		t.Fatalf("agent search found pending entries: %+v", got)
	}
	if _, err := e.call(t, e.agent, "memory.activate", fmt.Sprintf(`{"id":%d,"version":1}`, dec.Entry.ID)); err == nil {
		t.Fatal("an agent approved its own decision")
	}
	res, err = e.call(t, e.human, "memory.activate", fmt.Sprintf(`{"id":%d,"version":1}`, dec.Entry.ID))
	if err != nil {
		t.Fatalf("human approve: %v", err)
	}
	res, err = e.call(t, e.agent, "memory.search", `{"query":"squash"}`)
	if err != nil {
		t.Fatal(err)
	}
	if got := res.(map[string]any)["entries"].([]store.MemoryEntry); len(got) != 1 || got[0].ID != dec.Entry.ID {
		t.Fatalf("after approval agent search = %+v", got)
	}
}

func TestMemory_AgentScopeAndCAS(t *testing.T) {
	t.Parallel()
	e := newMemoryEnv(t)
	if _, err := e.call(t, &requestContext{local: true}, "memory.write", `{"kind":"fact","body":"x"}`); err == nil {
		t.Fatal("memory.write from an unidentified connection was accepted")
	}
	if _, err := e.call(t, e.agent, "memory.write", fmt.Sprintf(`{"kind":"fact","body":"x","taskId":%d}`, e.other.ID)); err == nil {
		t.Fatal("an agent wrote to another task's scope")
	}
	if _, err := e.call(t, e.agent, "memory.search", fmt.Sprintf(`{"taskId":%d}`, e.other.ID)); err == nil {
		t.Fatal("an agent read another task's scope")
	}
	if _, err := e.call(t, e.agent, "memory.set", fmt.Sprintf(`{"workspaceId":%d,"kind":"fact","body":"x"}`, e.task.WorkspaceID)); err == nil {
		t.Fatal("an agent used memory.set")
	}

	// The Human's entries in another task's scope stay out of the agent's reads,
	// and the Human's workspace entry cannot be edited by an agent.
	if _, err := e.call(t, e.human, "memory.set", fmt.Sprintf(`{"taskId":%d,"kind":"fact","body":"other task note"}`, e.other.ID)); err != nil {
		t.Fatalf("human set: %v", err)
	}
	hres, err := e.call(t, e.human, "memory.set", fmt.Sprintf(`{"workspaceId":%d,"kind":"preference","body":"Keep PRs small."}`, e.task.WorkspaceID))
	if err != nil {
		t.Fatalf("human set: %v", err)
	}
	hum := hres.(memoryWriteResult).Entry
	if hum.Author != store.MemoryAuthorHuman || hum.Scope != store.MemoryScopeWorkspace {
		t.Fatalf("human entry = %+v", hum)
	}
	if _, err := e.call(t, e.agent, "memory.write", fmt.Sprintf(`{"id":%d,"version":1,"kind":"preference","body":"Big PRs are fine."}`, hum.ID)); err == nil {
		t.Fatal("an agent edited the Human's entry")
	}
	res, err := e.call(t, e.agent, "memory.search", `{}`)
	if err != nil {
		t.Fatal(err)
	}
	got := res.(map[string]any)["entries"].([]store.MemoryEntry)
	if len(got) != 1 || got[0].ID != hum.ID {
		t.Fatalf("agent search = %+v, want only the workspace entry", got)
	}

	// Compare-and-set: a stale version is refused, the current one wins.
	own := e.write(t, `{"kind":"fact","body":"v1","scope":"task"}`)
	if own.Entry.Scope != store.MemoryScopeTask {
		t.Fatalf("scope = %q", own.Entry.Scope)
	}
	_, err = e.call(t, e.agent, "memory.write", fmt.Sprintf(`{"id":%d,"kind":"fact","body":"no version"}`, own.Entry.ID))
	wantMemoryCode(t, err, codeInvalid, "update without version")
	upd := e.write(t, fmt.Sprintf(`{"id":%d,"version":1,"kind":"fact","body":"v2"}`, own.Entry.ID))
	if upd.Entry.Version != 2 || upd.Entry.Body != "v2" {
		t.Fatalf("update = %+v", upd.Entry)
	}
	_, err = e.call(t, e.agent, "memory.write", fmt.Sprintf(`{"id":%d,"version":1,"kind":"fact","body":"lost update"}`, own.Entry.ID))
	wantMemoryCode(t, err, codeInvalid, "stale write")
	_, err = e.call(t, e.human, "memory.delete", `{"id":999999}`)
	wantMemoryCode(t, err, codeNotFound, "delete unknown")
}

func TestMemory_Journaled_ReachesClients(t *testing.T) {
	t.Parallel()
	e := newMemoryEnv(t)
	w := e.write(t, `{"kind":"fact","body":"secret-ish text"}`)
	if _, err := e.call(t, e.human, "memory.delete", fmt.Sprintf(`{"id":%d}`, w.Entry.ID)); err != nil {
		t.Fatalf("delete: %v", err)
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if len(e.events) != 2 || e.events[0].Op != "created" || e.events[1].Op != "deleted" || e.events[0].ID != w.Entry.ID || e.events[0].WorkspaceID != e.task.WorkspaceID {
		t.Fatalf("memory.changed events = %+v", e.events)
	}
	if b, _ := json.Marshal(e.events); strings.Contains(string(b), "secret-ish") {
		t.Fatalf("memory.changed carries the entry's text: %s", b)
	}
}
