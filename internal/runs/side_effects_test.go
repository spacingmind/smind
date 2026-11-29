package runs

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/taskrunner"
)

func toolEv(id, name, status, input string) taskrunner.Event {
	return taskrunner.Event{Type: taskrunner.EventTypeToolCall, ToolCallID: id, ToolName: name, ToolStatus: status, ToolInput: json.RawMessage(input)}
}

func eventRows(t *testing.T, evs ...taskrunner.Event) []store.RunEvent {
	t.Helper()
	var rows []store.RunEvent
	for i, e := range evs {
		data, err := encodeEvent(e)
		if err != nil {
			t.Fatalf("encodeEvent: %v", err)
		}
		rows = append(rows, store.RunEvent{Seq: int64(i), EventData: data})
	}
	return rows
}

func Test_classifyRunSideEffects(t *testing.T) {
	t.Parallel()
	text := taskrunner.Event{Type: taskrunner.EventTypeText, Text: "hi"}
	cases := []struct {
		name string
		evs  []taskrunner.Event
		want string
	}{
		{"no events", nil, store.SideEffectsNone},
		{"text only", []taskrunner.Event{text}, store.SideEffectsNone},
		{"finished reads", []taskrunner.Event{toolEv("1", "Read", "success", ""), toolEv("2", "Grep", "success", ""), toolEv("3", "read", "success", "")}, store.SideEffectsNone},
		{"failed read stays none", []taskrunner.Event{toolEv("1", "Read", "failure", "")}, store.SideEffectsNone},
		{"failed shell is some", []taskrunner.Event{toolEv("1", "Bash", "failure", `{"command":"ls"}`)}, store.SideEffectsSome},
		{"successful edit", []taskrunner.Event{toolEv("1", "Edit", "success", "")}, store.SideEffectsSome},
		{"still running read is some", []taskrunner.Event{toolEv("1", "Read", "running", "")}, store.SideEffectsSome},
		{"update fills missing name", []taskrunner.Event{toolEv("1", "", "running", ""), toolEv("1", "Read", "success", "")}, store.SideEffectsNone},
		{"update fills missing name, write", []taskrunner.Event{toolEv("1", "Write", "running", ""), toolEv("1", "", "failure", "")}, store.SideEffectsSome},
		{"empty name is some", []taskrunner.Event{toolEv("1", "", "success", "")}, store.SideEffectsSome},
		{"unknown mcp tool", []taskrunner.Event{toolEv("1", "mcp__foo__bar", "success", "")}, store.SideEffectsSome},
		{"browser read tool", []taskrunner.Event{toolEv("1", "mcp__smind-browser__browser_snapshot", "success", ""), toolEv("2", "browser_tabs", "success", "")}, store.SideEffectsNone},
		{"browser act tool", []taskrunner.Event{toolEv("1", "browser_open", "success", "")}, store.SideEffectsSome},
		{"shell is some", []taskrunner.Event{toolEv("1", "execute", "success", `{"command":"ls"}`)}, store.SideEffectsSome},
		{"read then edit", []taskrunner.Event{toolEv("1", "Read", "success", ""), toolEv("2", "Edit", "success", "")}, store.SideEffectsSome},
	}
	for _, c := range cases {
		if got := classifyRunSideEffects(eventRows(t, c.evs...)); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}

// seededInterruptedSideEffects seeds a "running" run with evs, restarts the registry
// and returns the side_effects the reconciled row records.
func seededInterruptedSideEffects(t *testing.T, evs ...taskrunner.Event) string {
	t.Helper()
	wm, st := newTestWorkspaceManager(t)
	task := newTestTask(t, wm, "hang")
	if _, err := st.CreateRun(store.Run{ID: "r1", TaskID: task.ID, Provider: "glm", Prompt: "hi", Status: "running", StartedAt: time.Now().UTC()}); err != nil {
		t.Fatalf("CreateRun: %v", err)
	}
	for i, row := range eventRows(t, evs...) {
		if _, err := st.AppendRunEvent("r1", int64(i), row.EventData); err != nil {
			t.Fatalf("AppendRunEvent: %v", err)
		}
	}
	newTestRegistry(t, st) // the restart
	r, err := st.GetRun("r1")
	if err != nil {
		t.Fatalf("GetRun: %v", err)
	}
	if r.Status != string(StatusInterrupted) {
		t.Fatalf("Status = %q, want interrupted", r.Status)
	}
	return r.SideEffects
}

func Test_interrupted_run_with_a_shell_call_has_side_effects(t *testing.T) {
	t.Parallel()
	if got := seededInterruptedSideEffects(t, toolEv("1", "Bash", "success", `{"command":"ls"}`)); got != store.SideEffectsSome {
		t.Fatalf("SideEffects = %q, want some", got)
	}
}

func Test_interrupted_run_with_only_reads_has_none(t *testing.T) {
	t.Parallel()
	if got := seededInterruptedSideEffects(t, toolEv("1", "Read", "success", ""), toolEv("2", "Grep", "success", "")); got != store.SideEffectsNone {
		t.Fatalf("SideEffects = %q, want none", got)
	}
}

func Test_interrupted_run_with_a_browser_act_tool_has_side_effects(t *testing.T) {
	t.Parallel()
	if got := seededInterruptedSideEffects(t, toolEv("1", "mcp__smind-browser__browser_open", "success", "")); got != store.SideEffectsSome {
		t.Fatalf("SideEffects = %q, want some", got)
	}
}

func Test_interrupted_run_with_a_tool_still_running_has_side_effects(t *testing.T) {
	t.Parallel()
	if got := seededInterruptedSideEffects(t, toolEv("1", "Read", "running", "")); got != store.SideEffectsSome {
		t.Fatalf("SideEffects = %q, want some", got)
	}
}

func Test_interrupted_run_with_no_tool_calls_has_none(t *testing.T) {
	t.Parallel()
	if got := seededInterruptedSideEffects(t, taskrunner.Event{Type: taskrunner.EventTypeText, Text: "hi"}); got != store.SideEffectsNone {
		t.Fatalf("SideEffects = %q, want none", got)
	}
}

func Test_an_mcp_tool_named_like_a_read_tool_is_not_read_only(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"mcp__other__read", "mcp__other__search", "mcp__smind-browser__read", "mcp__x__browser_snapshot"} {
		if got := classifyRunSideEffects(eventRows(t, toolEv("1", name, "success", `{}`))); got != store.SideEffectsSome {
			t.Errorf("%s = %q, want some", name, got)
		}
	}
	if got := classifyRunSideEffects(eventRows(t, toolEv("1", "mcp__smind-browser__browser_snapshot", "success", `{}`))); got != store.SideEffectsNone {
		t.Errorf("the built-in browser snapshot = %q, want none", got)
	}
}

func Test_an_unreadable_event_row_counts_as_side_effects(t *testing.T) {
	t.Parallel()
	rows := append(eventRows(t, toolEv("1", "Read", "success", `{}`)), store.RunEvent{Seq: 9, EventData: "{not json"})
	if got := classifyRunSideEffects(rows); got != store.SideEffectsSome {
		t.Errorf("got %q, want some", got)
	}
}
