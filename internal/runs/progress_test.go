package runs

import (
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/taskrunner"
	"github.com/spacingmind/smind/internal/tasktree"
)

func TestTurnEnd_BlockedHandoffIsWaiting(t *testing.T) {
	reg := &Registry{runs: map[string]*run{}}
	r := &run{id: "r1", taskID: 7, status: StatusDone}
	reg.runs[r.id] = r

	// Blocked handoff => waiting_decision.
	r.history = []Event{{Type: taskrunner.EventTypeText, Text: "```json\n{\"status\":\"blocked\",\"branch\":\"task/x\",\"commits\":[],\"tests_run\":[],\"not_verified\":[],\"notes\":\"need a decision\"}\n```"}}
	r.waitingDecision = waitingDecision(r.history)

	f := reg.TaskRunFacts()[r.taskID]
	if f.State != tasktree.StateWaitingDecision {
		t.Fatalf("blocked handoff state = %q, want waiting_decision", f.State)
	}
	if !f.WaitingDecision {
		t.Fatalf("blocked handoff fact = %+v, want WaitingDecision=true", f)
	}

	// Trailing question => waiting_decision.
	r.history = []Event{{Type: taskrunner.EventTypeText, Text: "I finished the refactor. Should I also update the docs?"}}
	r.waitingDecision = waitingDecision(r.history)

	f = reg.TaskRunFacts()[r.taskID]
	if f.State != tasktree.StateWaitingDecision {
		t.Fatalf("trailing question state = %q, want waiting_decision", f.State)
	}
}

func TestOrchestratorWake_NoChildStart_Flagged(t *testing.T) {
	reg := &Registry{runs: map[string]*run{}}
	r := &run{id: "r1", taskID: 7, status: StatusDone, prompt: "[child event]\n- task #1 \"x\" run r1: done", origin: "orchestrator"}
	r.history = []Event{{Type: taskrunner.EventTypeText, Text: "Noted."}}
	r.wakeNoDispatch = isOrchestratorWake(r.prompt, r.origin) && !hasChildDispatch(r.history)
	reg.runs[r.id] = r

	f := reg.TaskRunFacts()[r.taskID]
	if !f.WakeNoDispatch {
		t.Fatalf("fact = %+v, want WakeNoDispatch=true", f)
	}

	// A wake that actually dispatched a child is not flagged.
	r.history = append(r.history, Event{
		Type: taskrunner.EventTypeToolCall, ToolCallID: "d1", ToolName: "mcp__smind__task_send",
		ToolStatus: taskrunner.ToolStatusSuccess, ToolInput: json.RawMessage(`{"taskId":1,"prompt":"go"}`),
	})
	r.wakeNoDispatch = isOrchestratorWake(r.prompt, r.origin) && !hasChildDispatch(r.history)

	f = reg.TaskRunFacts()[r.taskID]
	if f.WakeNoDispatch {
		t.Fatalf("dispatch fact = %+v, want WakeNoDispatch=false", f)
	}
}

func TestTaskTree_JSON_BackwardCompatible(t *testing.T) {
	// Existing fields remain and new flags are omitted when false.
	fact := tasktree.RunFact{State: tasktree.StateRunning, RunningRunIDs: []string{"r1"}}
	nodes, _ := tasktree.Build([]tasktree.Task{{ID: 1, WorkspaceID: 1, Title: "t", TaskStatus: "todo"}}, map[int64]tasktree.RunFact{1: fact}, nil, tasktree.Root{WorkspaceID: 1})
	if len(nodes) != 1 {
		t.Fatalf("len(nodes)=%d", len(nodes))
	}
	n := nodes[0]
	if n.Run.State != tasktree.StateRunning || len(n.Run.RunningRunIDs) != 1 || n.Run.RunningRunIDs[0] != "r1" {
		t.Fatalf("node=%+v", n.Run)
	}
	if n.Run.NoProgress || n.Run.WaitingDecision || n.Run.WakeNoDispatch {
		t.Fatalf("new flags should be zero/omitted when false: %+v", n.Run)
	}
}

func TestRunProgress_ProgressEventResetsStreak(t *testing.T) {
	reg := &Registry{runs: map[string]*run{}}
	reg.SetNoProgressThreshold(20 * time.Minute)
	r := &run{id: "r1", taskID: 7, status: StatusRunning, startedAt: time.Now().Add(-60 * time.Minute)}
	reg.runs[r.id] = r
	in := json.RawMessage(`{"command":"smind task status 1"}`)
	old := time.Now().Add(-30 * time.Minute)
	// Old repeat streak (would have been flagged on its own).
	for i := 0; i < 3; i++ {
		r.recentToolCalls = noteToolProgressTarget(r.recentToolCalls, taskrunner.Event{
			Type: taskrunner.EventTypeToolCall, ToolCallID: fmt.Sprintf("old%d", i),
			ToolName: "Bash", ToolStatus: taskrunner.ToolStatusSuccess, ToolInput: in,
		}, old.Add(time.Duration(i)*time.Second))
	}
	// Meaningful progress: a file write resets the streak anchor.
	r.recentToolCalls = noteToolProgressTarget(r.recentToolCalls, taskrunner.Event{
		Type: taskrunner.EventTypeToolCall, ToolCallID: "w1",
		ToolName: "Write", ToolStatus: taskrunner.ToolStatusSuccess,
		ToolInput: json.RawMessage(`{"file_path":"x.go"}`),
	}, time.Now().Add(-2*time.Minute))
	// A new repeat streak starts after the write, but it is recent.
	recent := time.Now().Add(-1 * time.Minute)
	for i := 0; i < 3; i++ {
		r.recentToolCalls = noteToolProgressTarget(r.recentToolCalls, taskrunner.Event{
			Type: taskrunner.EventTypeToolCall, ToolCallID: fmt.Sprintf("new%d", i),
			ToolName: "Bash", ToolStatus: taskrunner.ToolStatusSuccess, ToolInput: in,
		}, recent.Add(time.Duration(i)*time.Second))
	}
	f := reg.TaskRunFacts()[r.taskID]
	if f.NoProgress {
		t.Fatalf("fact = %+v, want NoProgress=false (progress event reset the streak)", f)
	}
}
