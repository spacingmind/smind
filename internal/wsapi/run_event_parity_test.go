package wsapi

import (
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"reflect"
	"testing"

	"github.com/spacingmind/smind/internal/runs"
	"github.com/spacingmind/smind/internal/taskrunner"
)

// How each taskrunner.EventType reaches a client. A new type must be added
// here, which forces the author to decide what run.attach and run.logs do with
// it (#1722): the live stream and the stored log are two switches, and a type
// handled in only one shows up as a row that appears after a reload.
const (
	// parityBoth: run.attach and run.logs send the same row.
	parityBoth = iota
	// parityTerminal: run.logs has a row; run.attach ends with the terminal result.
	parityTerminal
	// parityNever: internal/runs applies it to the run and never records it, so
	// neither run.attach nor run.logs ever sees it.
	parityNever
)

var eventParity = map[string]int{
	"EventTypeText":                  parityBoth,
	"EventTypeDone":                  parityTerminal,
	"EventTypePermissionRequest":     parityBoth,
	"EventTypePermissionResolved":    parityBoth,
	"EventTypeUserMessage":           parityBoth,
	"EventTypeThinking":              parityBoth,
	"EventTypeToolCall":              parityBoth,
	"EventTypeRaw":                   parityBoth,
	"EventTypeSessionNote":           parityBoth,
	"EventTypePermissionModeChanged": parityNever,
	"EventTypeUsage":                 parityBoth,
	"EventTypeMcpServers":            parityBoth,
	"EventTypeRateLimit":             parityNever,
	"EventTypeQuestionRequest":       parityBoth,
	"EventTypeQuestionResolved":      parityBoth,
	"EventTypeUserSteer":             parityBoth,
	"EventTypeEffort":                parityNever,
}

// declaredEventTypes reads the EventType constants from event.go in iota
// order: name -> value.
func declaredEventTypes(t *testing.T) map[string]taskrunner.EventType {
	t.Helper()
	f, err := parser.ParseFile(token.NewFileSet(), "../taskrunner/event.go", nil, 0)
	if err != nil {
		t.Fatalf("parse event.go: %v", err)
	}
	out := map[string]taskrunner.EventType{}
	for _, d := range f.Decls {
		gd, ok := d.(*ast.GenDecl)
		if !ok || gd.Tok != token.CONST || len(gd.Specs) == 0 {
			continue
		}
		first, ok := gd.Specs[0].(*ast.ValueSpec)
		if !ok || len(first.Names) != 1 || first.Names[0].Name != "EventTypeText" {
			continue
		}
		for i, s := range gd.Specs {
			out[s.(*ast.ValueSpec).Names[0].Name] = taskrunner.EventType(i)
		}
	}
	if len(out) < 10 {
		t.Fatalf("found %d EventType constants in event.go, want the whole iota block", len(out))
	}
	return out
}

func sampleEvent(typ taskrunner.EventType) taskrunner.Event {
	n := int64(7)
	q := &taskrunner.QuestionRequest{Source: "agent", Questions: []taskrunner.Question{{ID: "q1", Text: "which?"}}}
	return taskrunner.Event{
		Type:                 typ,
		Text:                 "text",
		StopReason:           "end_turn",
		PermissionRequestID:  "p1",
		PermissionSummary:    "run a command",
		PermissionOptions:    []taskrunner.PermissionOption{{ID: "allow", Label: "Allow", Kind: "allow_once"}},
		PermissionOptionID:   "allow",
		PermissionResolution: taskrunner.PermissionResolvedByHuman,
		PermissionActor:      "user:alice",
		Question: &taskrunner.QuestionEvent{
			RequestID: "q1", Request: q, Resolution: taskrunner.QuestionResolvedByHuman,
			Answer: &taskrunner.QuestionAnswer{Action: taskrunner.QuestionActionAnswer},
		},
		Steer:      &taskrunner.SteerEvent{SteerID: "s1", Text: "nudge", Source: "human", State: "sent"},
		ToolCallID: "t1", ToolName: "Bash", ToolTitle: "ls", ToolStatus: taskrunner.ToolStatusSuccess,
		ToolInput: json.RawMessage(`{"command":"ls"}`), ToolResult: json.RawMessage(`"ok"`),
		RawKind: "plan", RawPayload: json.RawMessage(`{"entries":[]}`),
		Usage:      &taskrunner.Usage{Output: &n},
		McpServers: []taskrunner.McpServerState{{Name: "docs", Transport: "stdio", Status: taskrunner.McpStatusActive}},
	}
}

// liveToLogKey maps a live frame's param to the run.logs field that carries it,
// where the two wires name it differently.
var liveToLogKey = map[string]string{"request": "question", "answer": "questionAnswer"}

// TestRunEventFrameMatchesRunLogEvent is the guard for #1722: for every
// taskrunner.EventType, the live frame (run.attach, task.prompt) and the
// run.logs row agree, or the type is listed as deliberately one-sided. It fails
// when a new EventType is added and handled in only one of runEventFrame and
// toRunLogEvent, and when a new EventType is added with no entry in eventParity.
func TestRunEventFrameMatchesRunLogEvent(t *testing.T) {
	t.Parallel()
	declared := declaredEventTypes(t)
	for name := range declared {
		if _, ok := eventParity[name]; !ok {
			t.Errorf("%s is a new taskrunner.EventType: handle it in runEventFrame and toRunLogEvent (or list it as one-sided) and add it to eventParity", name)
		}
	}
	for name := range eventParity {
		if _, ok := declared[name]; !ok {
			t.Errorf("eventParity lists %s, which is not an EventType in taskrunner/event.go", name)
		}
	}

	for name, typ := range declared {
		mode, ok := eventParity[name]
		if !ok {
			continue
		}
		e := sampleEvent(typ)
		frameName, params, hasFrame := runEventFrame(taskrunner.NewToolCallElider(), e)
		row := toRunLogEvent(taskrunner.NewToolCallElider(), e)
		switch mode {
		case parityBoth:
			if !hasFrame {
				t.Errorf("%s: run.logs sends a %q row but run.attach sends nothing", name, row.Type)
				continue
			}
			if frameName != row.Type {
				t.Errorf("%s: run.attach sends %q, run.logs sends %q", name, frameName, row.Type)
			}
			live := toJSONMap(t, params)
			logged := toJSONMap(t, row)
			for k, v := range live {
				lk := k
				if renamed, ok := liveToLogKey[k]; ok {
					lk = renamed
				}
				if !reflect.DeepEqual(v, logged[lk]) {
					t.Errorf("%s: run.attach %q = %v, run.logs %q = %v", name, k, v, lk, logged[lk])
				}
			}
			for k, v := range logged {
				if k == "type" {
					continue
				}
				lk := k
				for liveKey, logKey := range liveToLogKey {
					if k == logKey {
						lk = liveKey
					}
				}
				if !reflect.DeepEqual(v, live[lk]) {
					t.Errorf("%s: run.logs %q = %v, run.attach %q = %v", name, k, v, lk, live[lk])
				}
			}
		case parityTerminal:
			if hasFrame {
				t.Errorf("%s: run.attach sends a %q frame; the stream ends with the terminal result instead", name, frameName)
			}
			if row.Type != string(runs.StatusDone) {
				t.Errorf("%s: run.logs row type = %q, want done", name, row.Type)
			}
		case parityNever:
			if hasFrame {
				t.Errorf("%s is never recorded into history but run.attach sends a %q frame", name, frameName)
			}
		}
	}
}

func toJSONMap(t *testing.T, v any) map[string]any {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	return m
}
