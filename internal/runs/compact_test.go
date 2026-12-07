package runs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/taskrunner"
)

type compactEnv struct {
	st     *store.Store
	reg    *Registry
	task   store.Task
	chat   store.Chat
	runIDs []string
}

// newCompactEnv seeds a chat of n finished turns ("question i" / "answer i").
// Turn 1 also ran two tool calls (one failed) and one permission decision.
func newCompactEnv(t *testing.T, n int) *compactEnv { return newPaddedCompactEnv(t, n, 0) }

func newPaddedCompactEnv(t *testing.T, n, pad int) *compactEnv {
	t.Helper()
	wm, st := newTestWorkspaceManager(t)
	task := newTestTask(t, wm, "")
	chat, err := wm.DefaultChat(task.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.SetChatAgentSession(chat.ID, `{"sessionId":"old"}`); err != nil {
		t.Fatal(err)
	}
	e := &compactEnv{st: st, reg: newTestRegistry(t, st), task: task, chat: chat}
	base := time.Now().Add(-time.Hour).UTC()
	for i := 0; i < n; i++ {
		id := fmt.Sprintf("turn-%02d", i)
		started := base.Add(time.Duration(i) * time.Minute)
		fin := started.Add(time.Second)
		if _, err := st.CreateRun(store.Run{ID: id, TaskID: task.ID, ChatID: chat.ID, Provider: "glm", Prompt: fmt.Sprintf("question %d", i), Status: "done", StartedAt: started, FinishedAt: &fin}); err != nil {
			t.Fatal(err)
		}
		hist := []Event{{Type: taskrunner.EventTypeText, Text: fmt.Sprintf("answer %d", i) + strings.Repeat("x", pad)}}
		if i == 1 {
			hist = append([]Event{
				{Type: taskrunner.EventTypeToolCall, ToolCallID: "a", ToolName: "Bash", ToolStatus: taskrunner.ToolStatusRunning},
				{Type: taskrunner.EventTypeToolCall, ToolCallID: "a", ToolName: "Bash", ToolStatus: taskrunner.ToolStatusSuccess, ToolResult: json.RawMessage(`"SECRET-RESULT-A"`)},
				{Type: taskrunner.EventTypeToolCall, ToolCallID: "b", ToolName: "Bash", ToolStatus: taskrunner.ToolStatusFailure, ToolResult: json.RawMessage(`"SECRET-RESULT-B"`)},
				{Type: taskrunner.EventTypePermissionRequest, PermissionRequestID: "p"},
				{Type: taskrunner.EventTypePermissionResolved, PermissionRequestID: "p", PermissionOptionID: "allow"},
			}, hist...)
		}
		hist = append(hist, Event{Type: taskrunner.EventTypeDone, StopReason: "end_turn"})
		for j, ev := range hist {
			data, err := encodeEvent(ev)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := st.AppendRunEvent(id, int64(j), data); err != nil {
				t.Fatal(err)
			}
		}
		e.runIDs = append(e.runIDs, id)
	}
	return e
}

type fakeSummariser struct{ calls int }

func (f *fakeSummariser) Summarise(_ context.Context, older []CompactTurn, _ int) (string, error) {
	f.calls++
	return fmt.Sprintf("FAKE SUMMARY of %d turns", len(older)), nil
}

func opts(keep, budget int, s Summariser) CompactOptions {
	return CompactOptions{KeepTurns: keep, BudgetTokens: budget, Summariser: s}
}

func TestChatCompact_ReplacesOldTurnsWithSummary(t *testing.T) {
	t.Parallel()
	e := newCompactEnv(t, 8)
	fake := &fakeSummariser{}
	c, err := e.reg.CompactChat(context.Background(), e.chat.ID, "human", opts(3, 6000, fake))
	if err != nil {
		t.Fatal(err)
	}
	if fake.calls != 1 || c.TurnsSummarised != 5 || c.TurnsKept != 3 {
		t.Fatalf("calls=%d summarised=%d kept=%d, want 1/5/3", fake.calls, c.TurnsSummarised, c.TurnsKept)
	}
	if !strings.Contains(c.Seed, "FAKE SUMMARY of 5 turns") {
		t.Fatalf("seed lacks the summary:\n%s", c.Seed)
	}
	for i := 0; i < 5; i++ {
		if strings.Contains(c.Seed, fmt.Sprintf("question %d\n", i)) {
			t.Fatalf("older turn %d still in the seed verbatim:\n%s", i, c.Seed)
		}
	}
	// The run start delivers the view: the claimed seed is the compaction's, once.
	seed, ok, err := e.st.ClaimChatCompactionSeed(e.chat.ID, time.Now())
	if err != nil || !ok || seed != c.Seed {
		t.Fatalf("claim = ok %v err %v", ok, err)
	}
	if _, ok, _ := e.st.ClaimChatCompactionSeed(e.chat.ID, time.Now()); ok {
		t.Fatal("the seed was delivered twice")
	}
	chat, _ := e.st.GetChat(e.chat.ID)
	if chat.AgentSession != nil {
		t.Fatal("the provider session still carries the old history")
	}
}

func TestChatCompact_KeepsRecentTurnsVerbatim(t *testing.T) {
	t.Parallel()
	e := newCompactEnv(t, 8)
	c, err := e.reg.CompactChat(context.Background(), e.chat.ID, "human", opts(3, 6000, &fakeSummariser{}))
	if err != nil {
		t.Fatal(err)
	}
	want := "User: question 5\nAssistant: answer 5\n\nUser: question 6\nAssistant: answer 6\n\nUser: question 7\nAssistant: answer 7"
	if !strings.Contains(c.Seed, want) {
		t.Fatalf("recent turns not verbatim and in order:\n%s", c.Seed)
	}
	if c.KeptFromRunID != "turn-05" {
		t.Fatalf("kept from %q, want turn-05", c.KeptFromRunID)
	}
}

func TestChatCompact_FullHistoryRestorable(t *testing.T) {
	t.Parallel()
	e := newCompactEnv(t, 6)
	before := mustRunIDs(t, e.st, e.chat.ID)
	c, err := e.reg.CompactChat(context.Background(), e.chat.ID, "human", opts(2, 6000, &fakeSummariser{}))
	if err != nil {
		t.Fatal(err)
	}
	// Compaction deleted nothing: every run, its prompt and its events remain.
	if got := mustRunIDs(t, e.st, e.chat.ID); strings.Join(got, ",") != strings.Join(before, ",") {
		t.Fatalf("runs after compaction = %v, want %v", got, before)
	}
	if txt, err := e.reg.FinalAgentText("turn-00"); err != nil || txt != "answer 0" {
		t.Fatalf("history of a summarised turn = %q %v", txt, err)
	}
	// Restore puts the provider session back and drops the view.
	if _, err := e.st.RestoreChatCompaction(e.chat.ID); err != nil {
		t.Fatal(err)
	}
	chat, _ := e.st.GetChat(e.chat.ID)
	if chat.AgentSession == nil || *chat.AgentSession != *c.PrevAgentSession {
		t.Fatalf("session after restore = %v", chat.AgentSession)
	}
	if _, ok, _ := e.st.ClaimChatCompactionSeed(e.chat.ID, time.Now()); ok {
		t.Fatal("a restored compaction still delivers a seed")
	}
	// ...and the chat can be re-compacted from the same full history.
	again, err := e.reg.CompactChat(context.Background(), e.chat.ID, "human", opts(4, 6000, &fakeSummariser{}))
	if err != nil || again.TurnsSummarised != 2 || again.TurnsKept != 4 {
		t.Fatalf("re-compact = %+v %v", again, err)
	}
}

func mustRunIDs(t *testing.T, st *store.Store, chatID int64) []string {
	t.Helper()
	rs, err := st.ListUserRunsByChat(chatID)
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, r := range rs {
		ids = append(ids, r.ID)
	}
	return ids
}

func TestChatCompact_MarkersForOmittedToolResults(t *testing.T) {
	t.Parallel()
	e := newCompactEnv(t, 6)
	// Even a summariser that says nothing about tools cannot drop the marker.
	c, err := e.reg.CompactChat(context.Background(), e.chat.ID, "human", opts(2, 6000, &fakeSummariser{}))
	if err != nil {
		t.Fatal(err)
	}
	want := "2 tool call(s) and their results (1 failed) and 1 permission decision(s) across 4 turn(s)"
	if !strings.Contains(c.Seed, want) {
		t.Fatalf("seed lacks the omission marker %q:\n%s", want, c.Seed)
	}
	if strings.Contains(c.Seed, "SECRET-RESULT") {
		t.Fatal("a tool result payload leaked into the summary")
	}
	var om Omitted
	if err := json.Unmarshal([]byte(c.OmittedJSON), &om); err != nil || om.ToolCalls != 2 || om.ToolFailures != 1 || om.PermissionDecisions != 1 {
		t.Fatalf("stored omitted = %s (%v)", c.OmittedJSON, err)
	}
	// No tools at all still says so, so "nothing omitted" is never "not reported".
	cc, _ := BuildCompaction(context.Background(), []CompactTurn{{RunID: "a", Prompt: "p", Answer: "a"}, {RunID: "b", Prompt: "p", Answer: "a"}}, opts(1, 6000, &fakeSummariser{}))
	if !strings.Contains(cc.Seed, "no tool calls or permission decisions") {
		t.Fatalf("clean chat seed has no explicit marker:\n%s", cc.Seed)
	}
}

func TestChatCompact_WithinTokenBudget(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("lorem ipsum dolor sit amet ", 400) // ~10 KB per field
	var turns []CompactTurn
	for i := 0; i < 30; i++ {
		turns = append(turns, CompactTurn{RunID: fmt.Sprintf("r%d", i), Prompt: long, Answer: long, ToolCalls: 1})
	}
	for _, budget := range []int{500, 1500, 6000} {
		res, err := BuildCompaction(context.Background(), turns, CompactOptions{KeepTurns: 4, BudgetTokens: budget})
		if err != nil {
			t.Fatal(err)
		}
		if res.TokenEstimate > budget {
			t.Fatalf("budget %d: seed is ~%d tokens", budget, res.TokenEstimate)
		}
		if !strings.Contains(res.Seed, "tool call(s) and their results") || !strings.Contains(res.Seed, "end of the earlier turns") {
			t.Fatalf("budget %d: the marker or the boundary was cut:\n%s", budget, res.Seed)
		}
	}
	// A chat with nothing older than the window is refused, not padded.
	if _, err := BuildCompaction(context.Background(), turns[:3], CompactOptions{KeepTurns: 3, BudgetTokens: 6000}); !errors.Is(err, ErrNothingToCompact) {
		t.Fatalf("err = %v, want ErrNothingToCompact", err)
	}
}

// TestChatCompact_RunStartDeliversView: a run started on a compacted chat gets
// the seed in front of its prompt once, and the stored prompt stays the user's.
func TestChatCompact_RunStartDeliversView(t *testing.T) {
	t.Parallel()
	wm, st := newTestWorkspaceManager(t)
	task := newTestTask(t, wm, "")
	chat, _ := wm.DefaultChat(task.ID)
	reg := newTestRegistry(t, st)
	for i := 0; i < 3; i++ {
		id := fmt.Sprintf("old-%d", i)
		fin := time.Now().Add(-time.Hour).UTC()
		if _, err := st.CreateRun(store.Run{ID: id, TaskID: task.ID, ChatID: chat.ID, Provider: "glm", Prompt: fmt.Sprintf("q%d", i), Status: "done", StartedAt: fin.Add(-time.Minute * time.Duration(3-i)), FinishedAt: &fin}); err != nil {
			t.Fatal(err)
		}
	}
	c, err := reg.CompactChat(context.Background(), chat.ID, "human", opts(1, 6000, &fakeSummariser{}))
	if err != nil {
		t.Fatal(err)
	}
	runID, err := reg.Start(context.Background(), wm, newTestRunner(wm), task.ID, chat.ID, taskrunner.ProviderGLM, "next question", taskrunner.PermissionSettings{}, "")
	if err != nil {
		t.Fatal(err)
	}
	waitForStatus(t, reg, runID, StatusDone, 10*time.Second)
	r, err := reg.get(runID)
	if err != nil {
		t.Fatal(err)
	}
	r.mu.Lock()
	delivered, stored := r.deliveredPrompt, r.prompt
	r.mu.Unlock()
	if delivered != c.Seed+"next question" || stored != "next question" {
		t.Fatalf("delivered %q stored %q", delivered, stored)
	}
	got, _ := st.ListChatCompactions(chat.ID)
	if len(got) != 1 || got[0].SeedUsedAt == nil {
		t.Fatalf("seed not marked used: %+v", got)
	}
}

// TestChatCompact_AutoOffByDefault_RunStart: with the default settings a long chat is
// never compacted by a run start; with chat.autoCompact on it is.
func TestChatCompact_AutoOffByDefault_RunStart(t *testing.T) {
	t.Parallel()
	if DefaultCompactSettings().Auto {
		t.Fatal("DefaultCompactSettings().Auto = true, want off")
	}
	e := newPaddedCompactEnv(t, 8, 400)
	r := &run{id: "next", chatID: e.chat.ID}
	e.reg.autoCompactBeforeRun(context.Background(), r)
	if _, err := e.st.ActiveChatCompaction(e.chat.ID); err == nil {
		t.Fatal("a default-config run start compacted the chat")
	}
	e.reg.SetCompactSettings(CompactSettings{Auto: true, KeepTurns: 2, Budget: 500})
	e.reg.SetCompactSummariser(&fakeSummariser{})
	// Under the budget: still nothing.
	small := newCompactEnv(t, 3)
	small.reg.SetCompactSettings(CompactSettings{Auto: true, KeepTurns: 2, Budget: 6000})
	small.reg.autoCompactBeforeRun(context.Background(), &run{id: "next", chatID: small.chat.ID})
	if _, err := small.st.ActiveChatCompaction(small.chat.ID); err == nil {
		t.Fatal("a chat under the budget was compacted")
	}
	// Over the budget with the opt-in on: compacted, recorded as auto.
	e.reg.autoCompactBeforeRun(context.Background(), r)
	c, err := e.st.ActiveChatCompaction(e.chat.ID)
	if err != nil || c.Actor != "auto" {
		t.Fatalf("auto compaction = %+v %v", c, err)
	}
}
