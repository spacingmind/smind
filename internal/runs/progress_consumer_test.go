package runs

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/events"
	"github.com/spacingmind/smind/internal/taskrunner"
	"github.com/spacingmind/smind/internal/tasktree"
)

// eventForTool builds one successful tool call event.
func eventForTool(id, name string, input json.RawMessage) taskrunner.Event {
	return taskrunner.Event{
		Type: taskrunner.EventTypeToolCall, ToolCallID: id,
		ToolName: name, ToolStatus: taskrunner.ToolStatusSuccess, ToolInput: input,
	}
}

// progressEvent wraps a summary as the journal row the consumer reads.
func progressEvent(t *testing.T, s ProgressSummary) events.Event {
	t.Helper()
	e, err := events.New(events.KindRunProgress, s)
	if err != nil {
		t.Fatalf("build progress event: %v", err)
	}
	e.RunID, e.TaskID, e.CreatedAt = s.RunID, s.TaskID, s.At
	return e
}

// busyWindow is the supervisor's 2026-12-04 loop window: eight identical
// `sleep 90; smind validation show 250` reads.
func busyWindow(base time.Time) []ProgressCall {
	calls := make([]ProgressCall, 0, noProgressWindow)
	for i := 0; i < noProgressWindow; i++ {
		calls = append(calls, ProgressCall{Key: "9f1c0a2b", Kind: "r", At: base.Add(time.Duration(i) * time.Second)})
	}
	return calls
}

// TestProgress_BusyWaitLoop_FlagsStalled replays the 2026-12-04 supervisor
// `sleep` + `validation show` loop: summaries keep arriving, but the window
// never advances, so after stuck-after the run is flagged and not live.
func TestProgress_BusyWaitLoop_FlagsStalled(t *testing.T) {
	reg := &Registry{runs: map[string]*run{}}
	c := reg.ProgressConsumer()
	base := time.Now().Add(-25 * time.Minute)
	window := busyWindow(base)
	for m := 0; m <= 25; m += 5 {
		at := base.Add(time.Duration(m) * time.Minute)
		if err := c.Process(context.Background(), []events.Event{progressEvent(t, ProgressSummary{
			RunID: "r1", TaskID: 7, State: "running", Calls: window, StuckAfterSeconds: 1200, At: at,
		})}); err != nil {
			t.Fatalf("process: %v", err)
		}
	}
	f, ok := c.FlagsKnown("r1", base.Add(25*time.Minute))
	if !ok || !f.NoProgress {
		t.Fatalf("flags = %+v (known %v), want NoProgress after 25m in the loop", f, ok)
	}
	live := c.Liveness()[7]
	if !live.Equal(base) {
		t.Fatalf("liveness = %v, want %v: a busy loop is not progress", live, base)
	}
}

// TestProgress_RealWork_NotFlagged: a run whose window keeps advancing (new
// targets, writes, dispatches) is never flagged and stays live.
func TestProgress_RealWork_NotFlagged(t *testing.T) {
	reg := &Registry{runs: map[string]*run{}}
	c := reg.ProgressConsumer()
	base := time.Now().Add(-25 * time.Minute)
	var window []ProgressCall
	kinds := []string{"r", "w", "r", "d", "r", "w", "r", "r"}
	for i, kind := range kinds {
		window = append(window, ProgressCall{Key: progressCallKey("target-" + string(rune('a'+i))), Kind: kind, At: base.Add(time.Duration(i) * time.Minute)})
		at := base.Add(time.Duration(i) * time.Minute)
		if err := c.Process(context.Background(), []events.Event{progressEvent(t, ProgressSummary{
			RunID: "r1", TaskID: 7, State: "running", Calls: window, StuckAfterSeconds: 1200, At: at,
		})}); err != nil {
			t.Fatalf("process: %v", err)
		}
	}
	f, ok := c.FlagsKnown("r1", base.Add(25*time.Minute))
	if !ok || f.NoProgress {
		t.Fatalf("flags = %+v (known %v), want no NoProgress for real work", f, ok)
	}
	if live := c.Liveness()[7]; !live.Equal(base.Add(7 * time.Minute)) {
		t.Fatalf("liveness = %v, want the last new target", live)
	}
}

// TestProgress_FlagsEquivalentToHeuristic pins the #1210 JSON contract: the
// consumer's flags equal the in-memory heuristic for the same run, and the
// task.tree fields keep their names.
func TestProgress_FlagsEquivalentToHeuristic(t *testing.T) {
	reg := &Registry{runs: map[string]*run{}}
	reg.SetNoProgressThreshold(20 * time.Minute)
	c := reg.ProgressConsumer()
	now := time.Now()

	// A running busy loop.
	r := &run{id: "r1", taskID: 7, status: StatusRunning, startedAt: now.Add(-30 * time.Minute), stuckAfter: 20 * time.Minute}
	in := json.RawMessage(`{"command":"sleep 90; smind validation show 250"}`)
	for i := 0; i < 4; i++ {
		r.recentToolCalls = noteToolProgressTarget(r.recentToolCalls, eventForTool(fmt.Sprintf("c%d", i), "Bash", in), now.Add(-25*time.Minute+time.Duration(i)*time.Second))
	}
	reg.runs[r.id] = r
	var window []ProgressCall
	for _, call := range r.recentToolCalls {
		window = append(window, ProgressCall{Key: progressCallKey(call.key), Kind: progressKindCode(call.kind), At: call.at})
	}
	if err := c.Process(context.Background(), []events.Event{progressEvent(t, ProgressSummary{
		RunID: "r1", TaskID: 7, State: "running", Calls: window, StuckAfterSeconds: 1200, At: now,
	})}); err != nil {
		t.Fatalf("process: %v", err)
	}
	heuristic := noProgressLoop(r.recentToolCalls, now, 20*time.Minute)
	if got := reg.TaskRunFacts()[7].NoProgress; got != heuristic || !got {
		t.Fatalf("noProgress = %v, heuristic = %v; want both true", got, heuristic)
	}

	// A done turn that ended with a question after an orchestrator wake.
	r.mu.Lock()
	r.status = StatusDone
	r.history = []Event{{Type: taskrunner.EventTypeText, Text: "I finished the refactor. Should I also update the docs?"}}
	r.waitingDecision = waitingDecision(r.history)
	r.prompt, r.origin = "[child event]\n- task #1", "orchestrator"
	r.wakeNoDispatch = isOrchestratorWake(r.prompt, r.origin) && !hasChildDispatch(r.history)
	r.mu.Unlock()
	if err := c.Process(context.Background(), []events.Event{progressEvent(t, ProgressSummary{
		RunID: "r1", TaskID: 7, State: "done", Calls: window,
		LastText:         "I finished the refactor. Should I also update the docs?",
		OrchestratorWake: true, Dispatched: false, StuckAfterSeconds: 1200, At: now.Add(time.Second),
	})}); err != nil {
		t.Fatalf("process: %v", err)
	}
	fact := reg.TaskRunFacts()[7]
	if fact.WaitingDecision != r.waitingDecision || !fact.WaitingDecision {
		t.Fatalf("waitingDecision = %v, heuristic = %v", fact.WaitingDecision, r.waitingDecision)
	}
	if fact.WakeNoDispatch != r.wakeNoDispatch || !fact.WakeNoDispatch {
		t.Fatalf("wakeNoDispatch = %v, heuristic = %v", fact.WakeNoDispatch, r.wakeNoDispatch)
	}

	// The JSON fields keep their names (#1210).
	b, err := json.Marshal(tasktree.NodeRun{NoProgress: true, WaitingDecision: true, WakeNoDispatch: true})
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"noProgress", "waitingDecision", "wakeNoDispatch"} {
		if _, ok := m[key]; !ok {
			t.Fatalf("task.tree run JSON lost the %q field: %s", key, b)
		}
	}
}
