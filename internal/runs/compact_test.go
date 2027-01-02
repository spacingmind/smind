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
