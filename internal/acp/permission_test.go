package acp

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

type permissionCapture struct{ got RequestPermissionParams }

func (p *permissionCapture) Decide(_ context.Context, req RequestPermissionParams) (string, error) {
	p.got = req
	return "allow-1", nil
}

func TestACP_PermissionToolCallCorrelation(t *testing.T) {
	t.Parallel()
	full := "git status " + strings.Repeat(" ", 3000) + "; git log -1"
	for _, tc := range []struct {
		name, session, id, requestInput, want string
		complete                              bool
		inactive, reused                      bool
	}{
		{name: "matching call", session: "s1", id: "call-1", want: full},
		{name: "different call", session: "s1", id: "call-2"},
		{name: "different session", session: "s2", id: "call-1"},
		{name: "no id", session: "s1"},
		{name: "request authoritative", session: "s1", id: "call-1", requestInput: `{"command":"git diff"}`, want: "git diff"},
		{name: "explicit empty input", session: "s1", id: "call-1", requestInput: `{}`},
		{name: "explicit null input", session: "s1", id: "call-1", requestInput: `null`},
		{name: "completed call", session: "s1", id: "call-1", complete: true},
		{name: "no active prompt", session: "s1", id: "call-1", inactive: true},
		{name: "reused id", session: "s1", id: "call-1", reused: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			capture := &permissionCapture{}
			c := &Client{policy: capture, updateSubs: map[string]*updateSub{"s1": {ch: make(chan SessionUpdate, 8)}}}
			if tc.inactive {
				c.updateSubs = nil
			}
			notify := func(update map[string]any) {
				b, _ := json.Marshal(map[string]any{"sessionId": "s1", "update": update})
				c.handleSessionUpdate(b)
			}
			notify(map[string]any{"sessionUpdate": "tool_call", "toolCallId": "call-1", "kind": "execute", "rawInput": map[string]any{"command": full}})
			// Partial status updates must not discard the input.
			notify(map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": "call-1", "status": "in_progress"})
			if tc.reused {
				notify(map[string]any{"sessionUpdate": "tool_call", "toolCallId": "call-1", "kind": "execute"})
			}
			if tc.complete {
				notify(map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": "call-1", "status": "completed"})
			}
			call := map[string]any{"toolCallId": tc.id, "title": "git status …"}
			if tc.requestInput != "" {
				call["rawInput"] = json.RawMessage(tc.requestInput)
			}
			callJSON, _ := json.Marshal(call)
			raw, _ := json.Marshal(RequestPermissionParams{SessionID: tc.session, ToolCall: callJSON, Options: permOptions})
			if _, err := c.handleRequestPermission(context.Background(), raw); err != nil {
				t.Fatal(err)
			}
			var got struct {
				Kind     string `json:"kind"`
				Title    string `json:"title"`
				RawInput struct {
					Command string `json:"command"`
				} `json:"rawInput"`
			}
			if err := json.Unmarshal(capture.got.ToolCall, &got); err != nil {
				t.Fatal(err)
			}
			if got.RawInput.Command != tc.want || got.Title != "git status …" {
				t.Fatalf("got %+v, want command %q and original title", got, tc.want)
			}
			if tc.name == "matching call" && got.Kind != "execute" {
				t.Fatal("missing kind was not recovered")
			}
		})
	}
}

var permOptions = []PermissionOption{
	{OptionID: "allow-1", Name: "Allow", Kind: PermissionAllowOnce},
	{OptionID: "allow-always-1", Name: "Allow Always", Kind: PermissionAllowAlways},
	{OptionID: "reject-1", Name: "Reject", Kind: PermissionRejectOnce},
	{OptionID: "reject-always-1", Name: "Reject Always", Kind: PermissionRejectAlways},
}

func TestAutoApprovePolicy_Decide(t *testing.T) {
	t.Parallel()
	got, err := AutoApprovePolicy{}.Decide(context.Background(), RequestPermissionParams{Options: permOptions})
	if err != nil {
		t.Fatalf("Decide() error = %v", err)
	}
	if got != "allow-1" {
		t.Fatalf("Decide() = %q, want %q", got, "allow-1")
	}
}

func TestAutoApprovePolicy_Decide_NoAllowOption(t *testing.T) {
	t.Parallel()
	options := []PermissionOption{{OptionID: "reject-1", Name: "Reject", Kind: PermissionRejectOnce}}
	if _, err := (AutoApprovePolicy{}).Decide(context.Background(), RequestPermissionParams{Options: options}); err == nil {
		t.Fatal("Decide() succeeded, want error when no allow option is offered")
	}
}

func TestAutoDenyPolicy_Decide(t *testing.T) {
	t.Parallel()
	got, err := AutoDenyPolicy{}.Decide(context.Background(), RequestPermissionParams{Options: permOptions})
	if err != nil {
		t.Fatalf("Decide() error = %v", err)
	}
	if got != "reject-1" {
		t.Fatalf("Decide() = %q, want %q", got, "reject-1")
	}
}

func TestAutoDenyPolicy_Decide_NoRejectOption(t *testing.T) {
	t.Parallel()
	options := []PermissionOption{{OptionID: "allow-1", Name: "Allow", Kind: PermissionAllowOnce}}
	if _, err := (AutoDenyPolicy{}).Decide(context.Background(), RequestPermissionParams{Options: options}); err == nil {
		t.Fatal("Decide() succeeded, want error when no reject option is offered")
	}
}

func TestClient_HandleRequestPermission(t *testing.T) {
	t.Parallel()

	raw, err := json.Marshal(RequestPermissionParams{SessionID: "s1", Options: permOptions})
	if err != nil {
		t.Fatalf("Marshal() error = %v", err)
	}

	tests := []struct {
		name       string
		policy     PermissionPolicy
		wantOption string
	}{
		{"auto approve", AutoApprovePolicy{}, "allow-1"},
		{"auto deny", AutoDenyPolicy{}, "reject-1"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := &Client{policy: tt.policy}
			result, rpcErr := c.handleRequestPermission(context.Background(), raw)
			if rpcErr != nil {
				t.Fatalf("handleRequestPermission() error = %v", rpcErr)
			}
			outcome := result.(requestPermissionResult).Outcome
			if outcome.Outcome != "selected" || outcome.OptionID != tt.wantOption {
				t.Fatalf("handleRequestPermission() outcome = %+v, want optionId %q", outcome, tt.wantOption)
			}
		})
	}
}
