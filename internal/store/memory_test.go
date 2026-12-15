package store

import (
	"errors"
	"strings"
	"testing"

	"github.com/spacingmind/smind/internal/events"
)

func memoryFixture(t *testing.T) (*Store, int64, Task, Task) {
	t.Helper()
	s := newTestStore(t)
	ws := grantWorkspaces(t, s, 1)
	a, err := s.CreateTask(Task{WorkspaceID: ws[0], Title: "a", Status: "idle"})
	if err != nil {
		t.Fatal(err)
	}
	b, err := s.CreateTask(Task{WorkspaceID: ws[0], Title: "b", Status: "idle"})
	if err != nil {
		t.Fatal(err)
	}
	return s, ws[0], a, b
}

func agentWrite(task Task, kind, body string) MemoryWrite {
	return MemoryWrite{Kind: kind, Body: body, Author: MemoryAgentAuthor(task.ID), SourceTaskID: task.ID, SourceRunID: "run-1"}
}

func TestMemory_StaleWrite_Rejected(t *testing.T) {
	t.Parallel()
	s, ws, a, _ := memoryFixture(t)
	e, err := s.CreateMemory(ws, 0, agentWrite(a, MemoryKindFact, "  tests run with task test\r\n"))
	if err != nil {
		t.Fatal(err)
	}
	if e.Version != 1 || e.Body != "tests run with task test" || e.Scope != MemoryScopeWorkspace || e.Status != MemoryStatusActive {
		t.Fatalf("created = %+v", e)
	}
	e2, err := s.UpdateMemory(e.ID, 1, agentWrite(a, MemoryKindFact, "tests run with task test:short"))
	if err != nil {
		t.Fatal(err)
	}
	if e2.Version != 2 {
		t.Fatalf("version after update = %d, want 2", e2.Version)
	}
	// A writer that read version 1 is refused and changes nothing.
	if _, err := s.UpdateMemory(e.ID, 1, MemoryWrite{Kind: MemoryKindFact, Body: "lost update", Author: MemoryAuthorHuman}); !errors.Is(err, ErrMemoryStale) {
		t.Fatalf("stale update err = %v, want ErrMemoryStale", err)
	}
	got, err := s.GetMemory(e.ID)
	if err != nil || got.Body != "tests run with task test:short" || got.Version != 2 {
		t.Fatalf("after stale write: %+v %v", got, err)
	}
	hist, err := s.MemoryHistory(e.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(hist) != 2 || hist[0].Body != "tests run with task test" || hist[1].Version != 2 || hist[0].SourceRunID != "run-1" {
		t.Fatalf("history = %+v", hist)
	}
	if _, err := s.UpdateMemory(9999, 1, agentWrite(a, MemoryKindFact, "x")); !errors.Is(err, ErrMemoryNotFound) {
		t.Fatalf("update of a missing entry err = %v, want ErrMemoryNotFound", err)
	}
}

func TestMemory_ValidationAndScopes(t *testing.T) {
	t.Parallel()
	s, ws, a, b := memoryFixture(t)
	for _, w := range []MemoryWrite{
		agentWrite(a, "rumor", "x"),
		agentWrite(a, MemoryKindFact, "   "),
		agentWrite(a, MemoryKindFact, strings.Repeat("x", MemoryBodyMaxBytes+1)),
		{Kind: MemoryKindFact, Body: "no author"},
	} {
		if _, err := s.CreateMemory(ws, 0, w); !errors.Is(err, ErrMemoryInvalid) {
			t.Errorf("CreateMemory(%q, %q) err = %v, want ErrMemoryInvalid", w.Kind, w.Body, err)
		}
	}
	other := grantWorkspaces(t, s, 1)[0]
	if _, err := s.CreateMemory(other, a.ID, agentWrite(a, MemoryKindFact, "x")); !errors.Is(err, ErrMemoryInvalid) {
		t.Fatalf("task scope in another workspace err = %v", err)
	}
	if _, err := s.CreateMemory(ws, a.ID, agentWrite(a, MemoryKindFact, "a only")); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateMemory(ws, b.ID, agentWrite(b, MemoryKindFact, "b only")); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateMemory(ws, 0, agentWrite(a, MemoryKindPreference, "everyone")); err != nil {
		t.Fatal(err)
	}
	got, err := s.MemoryForRun(ws, a.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Body != "a only" || got[1].Body != "everyone" {
		t.Fatalf("MemoryForRun(a) = %+v, want a's entry then the workspace's", got)
	}
	found, err := s.ListMemory(MemoryFilter{WorkspaceID: ws, Query: "ONLY b"})
	if err != nil || len(found) != 1 || found[0].Body != "b only" {
		t.Fatalf("query = %+v %v", found, err)
	}
}

func TestMemory_ScopeCapIsVisible(t *testing.T) {
	t.Parallel()
	s, ws, a, _ := memoryFixture(t)
	for i := 0; i < MemoryMaxEntriesPerScope; i++ {
		if _, err := s.CreateMemory(ws, a.ID, agentWrite(a, MemoryKindFact, "fact")); err != nil {
			t.Fatalf("entry %d: %v", i, err)
		}
	}
	if _, err := s.CreateMemory(ws, a.ID, agentWrite(a, MemoryKindFact, "one too many")); !errors.Is(err, ErrMemoryScopeFull) {
		t.Fatalf("full scope err = %v, want ErrMemoryScopeFull", err)
	}
	// The workspace scope has its own room.
	if _, err := s.CreateMemory(ws, 0, agentWrite(a, MemoryKindFact, "workspace")); err != nil {
		t.Fatal(err)
	}
}

func TestMemory_ApproveAndDelete(t *testing.T) {
	t.Parallel()
	s, ws, a, _ := memoryFixture(t)
	w := agentWrite(a, MemoryKindDecision, "ship on Fridays")
	w.Pending = true
	e, err := s.CreateMemory(ws, 0, w)
	if err != nil {
		t.Fatal(err)
	}
	if e.Status != MemoryStatusPending {
		t.Fatalf("status = %s, want pending", e.Status)
	}
	if got, _ := s.MemoryForRun(ws, a.ID); len(got) != 0 {
		t.Fatalf("a pending entry is read at run start: %+v", got)
	}
	if _, err := s.ApproveMemory(e.ID, 7); !errors.Is(err, ErrMemoryStale) {
		t.Fatalf("approve of an unseen version err = %v", err)
	}
	ok, err := s.ApproveMemory(e.ID, 1)
	if err != nil || ok.Status != MemoryStatusActive || ok.Version != 2 || ok.Author != MemoryAgentAuthor(a.ID) {
		t.Fatalf("approved = %+v %v", ok, err)
	}
	hist, _ := s.MemoryHistory(e.ID)
	if len(hist) != 2 || hist[1].Author != MemoryAuthorHuman {
		t.Fatalf("approval revision = %+v", hist)
	}
	if _, err := s.DeleteMemory(e.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.GetMemory(e.ID); !errors.Is(err, ErrMemoryNotFound) {
		t.Fatalf("deleted entry still readable: %v", err)
	}
	if hist, _ := s.MemoryHistory(e.ID); len(hist) != 0 {
		t.Fatalf("history kept after delete: %+v", hist)
	}
}

func TestMemory_JournaledWithoutText(t *testing.T) {
	t.Parallel()
	s, ws, a, _ := memoryFixture(t)
	head, err := s.JournalHead()
	if err != nil {
		t.Fatal(err)
	}
	e, err := s.CreateMemory(ws, a.ID, agentWrite(a, MemoryKindFact, "secret-ish text"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.UpdateMemory(e.ID, 1, agentWrite(a, MemoryKindFact, "newer text")); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DeleteMemory(e.ID); err != nil {
		t.Fatal(err)
	}
	evs, err := s.ReadJournalEventsAfter(head, 100)
	if err != nil {
		t.Fatal(err)
	}
	var ops []string
	for _, ev := range evs {
		if ev.Kind != events.KindMemoryChanged {
			continue
		}
		if ev.WorkspaceID != ws || ev.TaskID != a.ID {
			t.Errorf("event ids = ws %d task %d", ev.WorkspaceID, ev.TaskID)
		}
		if strings.Contains(string(ev.Payload), "text") {
			t.Errorf("journal payload carries the entry's text: %s", ev.Payload)
		}
		ops = append(ops, string(ev.Payload))
	}
	if len(ops) != 3 || !strings.Contains(ops[0], `"op":"created"`) || !strings.Contains(ops[2], `"op":"deleted"`) {
		t.Fatalf("memory.changed rows = %v", ops)
	}
}
