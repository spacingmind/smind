package runs

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/store"
)

func addMemory(t *testing.T, e *compactEnv, taskID int64, kind, body string, pending bool) store.MemoryEntry {
	t.Helper()
	m, err := e.st.CreateMemory(e.task.WorkspaceID, taskID, store.MemoryWrite{Kind: kind, Body: body, Author: store.MemoryAgentAuthor(e.task.ID), SourceTaskID: e.task.ID, Pending: pending})
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// #1293: a new chat's first run reads the task's and the workspace's active
// memory, fenced as untrusted data, within the read budget; another task's
// entries and pending entries stay out, and later runs get nothing.
func TestMemory_ScopedRead_WithinBudget(t *testing.T) {
	t.Parallel()
	e := newCompactEnv(t, 0)
	setAgentContext(t, e, func(c *store.WorkspaceAgentContext) { c.Snapshot = false }) // the memory block alone
	other, err := e.st.CreateTask(store.Task{WorkspaceID: e.task.WorkspaceID, Title: "other", Status: "idle"})
	if err != nil {
		t.Fatal(err)
	}
	addMemory(t, e, 0, store.MemoryKindPreference, "Use table-driven tests.", false)
	addMemory(t, e, e.task.ID, store.MemoryKindFact, "The flaky test is TestX; rerun once <b>.", false)
	addMemory(t, e, other.ID, store.MemoryKindFact, "OTHER TASK ONLY", false)
	addMemory(t, e, 0, store.MemoryKindDecision, "PENDING DECISION", true)

	first := handoffRun(e, newHandoffChat(t, e))
	seed := e.reg.workspaceContextSeed(context.Background(), first)
	if !strings.HasPrefix(seed, memoryHeader+memoryOpen) || !strings.Contains(seed, memoryClose) {
		t.Fatalf("seed is not a fenced memory block: %q", seed)
	}
	taskAt := strings.Index(seed, "The flaky test is TestX; rerun once &lt;b&gt;.")
	wsAt := strings.Index(seed, "Use table-driven tests.")
	if taskAt < 0 || wsAt < 0 || taskAt > wsAt {
		t.Fatalf("want the task's entry (escaped) before the workspace's: %q", seed)
	}
	for _, out := range []string{"OTHER TASK ONLY", "PENDING DECISION"} {
		if strings.Contains(seed, out) {
			t.Errorf("seed carries %q: %q", out, seed)
		}
	}
	later := &run{id: "later", taskID: e.task.ID, chatID: first.chatID}
	if _, err := e.st.CreateRun(store.Run{ID: "earlier", TaskID: e.task.ID, ChatID: first.chatID, Provider: "glm", Prompt: "hi", Status: "done", StartedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	if s := e.reg.workspaceContextSeed(context.Background(), later); s != "" {
		t.Fatalf("a later run of the chat got memory: %q", s)
	}

	// A small budget keeps the first entries and counts the rest.
	e.reg.SetMemorySettings(MemorySettings{ReadBudgetTokens: (len(memoryHeader) + len(memoryOpen) + len(memoryClose) + 260) / memoryBytesPerToken})
	small := e.reg.workspaceContextSeed(context.Background(), handoffRun(e, newHandoffChat(t, e)))
	if !strings.Contains(small, "TestX") || strings.Contains(small, "table-driven") || !strings.Contains(small, `<more entries="1">`) {
		t.Fatalf("budgeted seed = %q", small)
	}
	if len(small) > len(memoryHeader)+len(memoryOpen)+len(memoryClose)+260+1 {
		t.Fatalf("budgeted seed is %d bytes, over the budget", len(small))
	}
	e.reg.SetMemorySettings(MemorySettings{ReadBudgetTokens: 0})
	if s := e.reg.workspaceContextSeed(context.Background(), handoffRun(e, newHandoffChat(t, e))); s != "" {
		t.Fatalf("read budget 0 still seeded %q", s)
	}
}

func TestMemory_DeleteByHuman_NotInjected(t *testing.T) {
	t.Parallel()
	e := newCompactEnv(t, 0)
	setAgentContext(t, e, func(c *store.WorkspaceAgentContext) { c.Snapshot = false }) // the memory block alone
	m := addMemory(t, e, 0, store.MemoryKindFact, "Deploys go through staging.", false)
	if s := e.reg.workspaceContextSeed(context.Background(), handoffRun(e, newHandoffChat(t, e))); !strings.Contains(s, "Deploys go through staging.") {
		t.Fatalf("seed before delete = %q", s)
	}
	if _, err := e.st.DeleteMemory(m.ID); err != nil {
		t.Fatal(err)
	}
	if s := e.reg.workspaceContextSeed(context.Background(), handoffRun(e, newHandoffChat(t, e))); s != "" {
		t.Fatalf("a deleted entry was read into the next new chat: %q", s)
	}
}

func TestRenderMemorySeed_EntryOverBudgetLeavesNothing(t *testing.T) {
	t.Parallel()
	entries := []store.MemoryEntry{{ID: 1, Kind: store.MemoryKindFact, Scope: store.MemoryScopeWorkspace, Body: strings.Repeat("x", 500), Author: "human", Version: 1}}
	if s := RenderMemorySeed(entries, 100); s != "" {
		t.Fatalf("seed = %q, want nothing", s)
	}
	if s := RenderMemorySeed(nil, 1000); s != "" {
		t.Fatalf("empty seed = %q", s)
	}
}
