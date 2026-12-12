package runs

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/taskrunner"
)

func toolEvents(id, name, input, result string) []taskrunner.Event {
	return []taskrunner.Event{
		{Type: taskrunner.EventTypeToolCall, ToolCallID: id, ToolName: name, ToolInput: json.RawMessage(input), ToolStatus: taskrunner.ToolStatusRunning},
		{Type: taskrunner.EventTypeToolCall, ToolCallID: id, ToolStatus: taskrunner.ToolStatusSuccess, ToolResult: json.RawMessage(result)},
	}
}

func liveRun(t *testing.T, e *treeGuardEnv) (string, *run) {
	t.Helper()
	runID := startWithProfile(t, e, e.tasks[0].ID, 0)
	e.reg.mu.Lock()
	r := e.reg.runs[runID]
	e.reg.mu.Unlock()
	if r == nil {
		t.Fatal("run not found")
	}
	return runID, r
}

// TestRun_RepeatedToolCall_StopsLoopDetected: the same (tool, args, result)
// repeated N times stops the run with loop_detected (done, not no_progress,
// not an error); varied calls never trip it.
func TestRun_RepeatedToolCall_StopsLoopDetected(t *testing.T) {
	t.Parallel()
	e := newTreeGuardEnv(t, 1, false)
	e.reg.SetLoopDetector(3, 0)
	runID, r := liveRun(t, e)
	for i := 0; i < 2; i++ {
		for _, ev := range toolEvents(fmt.Sprint("a", i), "Bash", `{"cmd":"ls"}`, `"same"`) {
			e.reg.forwardEvent(r, ev)
		}
	}
	// a different result is a different hash
	for _, ev := range toolEvents("b", "Bash", `{"cmd":"ls"}`, `"other"`) {
		e.reg.forwardEvent(r, ev)
	}
	r.mu.Lock()
	still := r.status == StatusRunning && !r.loopDetected
	r.mu.Unlock()
	if !still {
		t.Fatal("two repeats of three must not stop the run")
	}
	for _, ev := range toolEvents("a2", "Bash", `{"cmd":"ls"}`, `"same"`) {
		e.reg.forwardEvent(r, ev)
	}
	status := waitForStatus(t, e.reg, runID, StatusDone, 15*time.Second)
	if status.StopReason != StopReasonLoopDetected || status.Err != "" {
		t.Fatalf("stop reason = %q err = %q, want loop_detected and no error", status.StopReason, status.Err)
	}
	if status.Disposition == DispositionNeedsContinue {
		t.Fatal("loop_detected must not read as needs-continue")
	}
}

// TestRun_RepeatedToolCall_OffByDefault: unconfigured, the detector never fires.
func TestRun_RepeatedToolCall_OffByDefault(t *testing.T) {
	t.Parallel()
	e := newTreeGuardEnv(t, 1, false)
	_, r := liveRun(t, e)
	for i := 0; i < 50; i++ {
		for _, ev := range toolEvents(fmt.Sprint("a", i), "Bash", `{}`, `"same"`) {
			e.reg.forwardEvent(r, ev)
		}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.loopDetected || r.status != StatusRunning {
		t.Fatal("detector fired while off")
	}
}

// TestTree_ParentChildExchangeCap_Enforced: the (N+1)th agent exchange between
// a parent and its child is refused in either direction; an unrelated pair and
// the off state are free.
func TestTree_ParentChildExchangeCap_Enforced(t *testing.T) {
	t.Parallel()
	e := newTreeGuardEnv(t, 2, false)
	root, kid, other := e.root.ID, e.tasks[0].ID, e.tasks[1].ID
	if _, err := e.reg.ChargeExchange(root, kid); err != nil {
		t.Fatalf("cap off must never refuse: %v", err)
	}
	e.reg.SetMaxParentChildExchanges(2)
	if _, err := e.reg.ChargeExchange(root, kid); err != nil {
		t.Fatal(err)
	}
	if _, err := e.reg.ChargeExchange(kid, root); err != nil {
		t.Fatal(err)
	}
	_, err := e.reg.ChargeExchange(root, kid)
	if err == nil || !strings.Contains(err.Error(), "exchange cap") {
		t.Fatalf("third exchange = %v, want cap error", err)
	}
	if _, err := e.reg.ChargeExchange(kid, root); err == nil {
		t.Fatal("reverse direction shares the same count")
	}
	// the sibling pair is a different pair; siblings are not parent/child.
	if _, err := e.reg.ChargeExchange(root, other); err != nil {
		t.Fatalf("other child has its own count: %v", err)
	}
	for i := 0; i < 5; i++ {
		if _, err := e.reg.ChargeExchange(kid, other); err != nil {
			t.Fatalf("siblings are not capped: %v", err)
		}
	}
}

// TestTree_ExchangeRefund_GivesBackUndeliveredSend: a refunded exchange does
// not count against the cap.
func TestTree_ExchangeRefund_GivesBackUndeliveredSend(t *testing.T) {
	t.Parallel()
	e := newTreeGuardEnv(t, 1, false)
	e.reg.SetMaxParentChildExchanges(1)
	root, kid := e.root.ID, e.tasks[0].ID
	refund, err := e.reg.ChargeExchange(root, kid)
	if err != nil {
		t.Fatal(err)
	}
	refund()
	if _, err := e.reg.ChargeExchange(root, kid); err != nil {
		t.Fatalf("a refunded exchange must not count: %v", err)
	}
}

// TestRun_PartialResultUpdates_NotRepeats: ACP-style calls whose result arrives
// in an update before a status-only completion keep that result, so three
// different results never read as a loop.
func TestRun_PartialResultUpdates_NotRepeats(t *testing.T) {
	t.Parallel()
	var st loopState
	cfg := &loopConfig{repeats: 3, window: 20}
	for i := 0; i < 3; i++ {
		id := fmt.Sprint("c", i)
		st.noteToolEvent(cfg, taskrunner.Event{Type: taskrunner.EventTypeToolCall, ToolCallID: id, ToolName: "execute", ToolInput: json.RawMessage(`{"cmd":"ls"}`), ToolStatus: taskrunner.ToolStatusRunning})
		st.noteToolEvent(cfg, taskrunner.Event{Type: taskrunner.EventTypeToolCall, ToolCallID: id, ToolStatus: taskrunner.ToolStatusRunning, ToolResult: json.RawMessage(fmt.Sprintf(`"out %d"`, i))})
		if st.noteToolEvent(cfg, taskrunner.Event{Type: taskrunner.EventTypeToolCall, ToolCallID: id, ToolStatus: taskrunner.ToolStatusSuccess}) {
			t.Fatalf("call %d with a distinct result read as a loop", i)
		}
	}
}
