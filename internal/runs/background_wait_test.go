package runs

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/events"
	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/taskrunner"
)

func feedBackground(r *run, evs ...taskrunner.Event) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, e := range evs {
		r.noteBackgroundEventLocked(e)
	}
}

func bgTool(id, name string, input any) taskrunner.Event {
	raw, _ := json.Marshal(input)
	return taskrunner.Event{Type: taskrunner.EventTypeToolCall, ToolCallID: id, ToolName: name, ToolStatus: taskrunner.ToolStatusRunning, ToolInput: raw}
}

func bgToolDone(id string) taskrunner.Event {
	return taskrunner.Event{Type: taskrunner.EventTypeToolCall, ToolCallID: id, ToolStatus: taskrunner.ToolStatusSuccess}
}

func bgText(s string) taskrunner.Event {
	return taskrunner.Event{Type: taskrunner.EventTypeText, Text: s}
}

func bgCause(r *run, stopReason string) string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.backgroundWaitCauseLocked(stopReason)
}

// TestBackgroundWait_EndTurnWaitingOnJob is the #1524 incident: the Lead runs
// verify.sh in the background and ends its turn waiting for the notification.
func TestBackgroundWait_EndTurnWaitingOnJob(t *testing.T) {
	r := &run{}
	feedBackground(r,
		bgTool("t1", "Bash", map[string]any{"command": "scripts/verify.sh", "run_in_background": true}),
		bgToolDone("t1"),
		bgText("Waiting for verify.sh to finish; "),
		bgText("I'll get notified."),
	)
	got := bgCause(r, "end_turn")
	if !strings.HasPrefix(got, BackgroundWaitPrefix) || !strings.Contains(got, `"scripts/verify.sh"`) {
		t.Fatalf("cause = %q, want the background-wait cause naming the command", got)
	}
	if bgCause(r, StopReasonCancelled) != "" {
		t.Fatal("only an end_turn may carry the background-wait cause")
	}
}

func TestBackgroundWait_MonitorCounts(t *testing.T) {
	r := &run{}
	feedBackground(r,
		bgTool("m1", "Monitor", map[string]any{"description": "CI on PR 12"}),
		bgText("I'll report back once it finishes."),
	)
	if got := bgCause(r, "end_turn"); !strings.Contains(got, `"CI on PR 12"`) {
		t.Fatalf("cause = %q, want the monitor named", got)
	}
}

func TestBackgroundWait_NoCause(t *testing.T) {
	cases := map[string][]taskrunner.Event{
		"foreground command": {
			bgTool("t1", "Bash", map[string]any{"command": "scripts/verify.sh"}),
			bgText("Waiting on nothing; verify passed."),
		},
		"job stopped": {
			bgTool("t1", "Bash", map[string]any{"command": "npm run dev", "run_in_background": true}),
			bgTool("k1", "KillShell", map[string]any{"shell_id": "s1"}),
			bgText("Stopped the dev server; waiting is not needed."),
		},
		"closing text is a summary": {
			bgTool("t1", "Bash", map[string]any{"command": "scripts/verify.sh", "run_in_background": true}),
			bgText("Verify passed and the PR is open: #12."),
		},
		"work after the wait words": {
			bgTool("t1", "Bash", map[string]any{"command": "scripts/verify.sh", "run_in_background": true}),
			bgText("Waiting for verify."),
			bgTool("t2", "Read", map[string]any{"file_path": "out.log"}),
			bgText("Verify passed."),
		},
	}
	for name, evs := range cases {
		r := &run{}
		feedBackground(r, evs...)
		if got := bgCause(r, "end_turn"); got != "" {
			t.Errorf("%s: cause = %q, want none", name, got)
		}
	}
}

// TestBackgroundWait_ShownInChildEvent: the parent's child event carries the
// cause stored in the run's err text.
func TestBackgroundWait_ShownInChildEvent(t *testing.T) {
	e := newNotifyEnv(t)
	cause := BackgroundWaitPrefix + `"scripts/verify.sh" ran in the background and stopped with the run`
	run := store.Run{ID: "bg1", TaskID: e.child.ID, Provider: "glm", Prompt: "p", Status: "done", StopReason: "end_turn", ErrMsg: cause, StartedAt: time.Now().UTC()}
	f := e.reg.childEventFacts(e.child, run)
	if f.EndCause != cause {
		t.Fatalf("EndCause = %q, want %q", f.EndCause, cause)
	}
	if block := BuildChildEventBlock(f); !strings.Contains(block, "stopped with the run") {
		t.Fatalf("child event hides the cause: %s", block)
	}
}

// TestStallNotice_SaysNothingRuns: a stall notice for a task with no running or
// queued run says so, with the last run's end, so the follower does not treat
// it as still active (#1524).
func TestStallNotice_SaysNothingRuns(t *testing.T) {
	e := newNotifyEnv(t)
	e.reg.SetNotifyDebounce(time.Hour)
	cause := BackgroundWaitPrefix + `"scripts/verify.sh" ran in the background and stopped with the run`
	if _, err := e.st.CreateRun(store.Run{ID: "bg1", TaskID: e.child.ID, Provider: "glm", Prompt: "p", Status: "done", StopReason: "end_turn", ErrMsg: cause, StartedAt: time.Now().UTC()}); err != nil {
		t.Fatalf("CreateRun() error = %v", err)
	}
	ev, err := events.New(events.KindTaskStalled, map[string]any{
		"title": "worker", "minutes": 15, "since": time.Now().UTC().Format(time.RFC3339),
	})
	if err != nil {
		t.Fatalf("build stall event: %v", err)
	}
	ev.TaskID = e.child.ID
	if err := e.reg.FollowConsumer().noticeStall(ev); err != nil {
		t.Fatalf("noticeStall() error = %v", err)
	}
	items := e.events(t, e.parentChat.ID)
	if len(items) != 1 {
		t.Fatalf("child_event items = %d, want 1", len(items))
	}
	for _, want := range []string{"is stalled", "no running or queued run", "bg1", "stopped with the run", "Nothing will resume it by itself"} {
		if !strings.Contains(items[0].Prompt, want) {
			t.Fatalf("stall notice %q lacks %q", items[0].Prompt, want)
		}
	}
}
