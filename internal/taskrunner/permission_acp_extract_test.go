package taskrunner

import (
	"encoding/json"
	"testing"
)

// agyCompound is the real shape of an Antigravity shell permission request
// (issue #1310): kind execute, the command under rawInput.CommandLine.
const agyCompound = "git status --short; git log -3 --oneline; git diff --stat"

func agyToolCall(kind string) json.RawMessage {
	m := map[string]any{
		"toolCallId": "tc-1",
		"title":      "run_command",
		"rawInput":   map[string]any{"CommandLine": agyCompound, "Cwd": "/work/tree", "SafeToAutoRun": false},
	}
	if kind != "" {
		m["kind"] = kind
	}
	b, _ := json.Marshal(m)
	return b
}

func TestACP_Antigravity_PermissionRequest_ExtractsCommand(t *testing.T) {
	t.Parallel()
	for _, kind := range []string{"execute", "", "other"} {
		d := BuildPermissionDetail("/work/tree", agyToolCall(kind))
		if d == nil || d.Kind != "execute" {
			t.Fatalf("kind %q: detail = %+v, want execute", kind, d)
		}
		if d.PolicyCommand != agyCompound {
			t.Errorf("kind %q: PolicyCommand = %q, want %q", kind, d.PolicyCommand, agyCompound)
		}
		if d.PolicyDoubt != "" {
			t.Errorf("kind %q: PolicyDoubt = %q, want none", kind, d.PolicyDoubt)
		}
	}
	// A file write names its path under TargetFile.
	edit, _ := json.Marshal(map[string]any{"kind": "edit", "title": "write_to_file",
		"rawInput": map[string]any{"TargetFile": "/work/tree/a.go", "CodeContent": "x"}})
	if d := BuildPermissionDetail("/work/tree", edit); d == nil || d.Path != "/work/tree/a.go" {
		t.Errorf("edit detail = %+v, want Path /work/tree/a.go", d)
	}
}

func TestACP_OpenCode_PermissionRequest_ExtractsCommand(t *testing.T) {
	t.Parallel()
	tc, _ := json.Marshal(map[string]any{
		"toolCallId": "call_1", "title": "bash", "kind": "execute",
		"rawInput": map[string]any{"command": agyCompound, "description": "Show repo state"},
	})
	d := BuildPermissionDetail("/work/tree", tc)
	if d == nil || d.Kind != "execute" || d.PolicyCommand != agyCompound || d.PolicyDoubt != "" {
		t.Fatalf("bash detail = %+v, want execute with the command", d)
	}
	// OpenCode names the edited file filePath.
	ed, _ := json.Marshal(map[string]any{"toolCallId": "call_2", "title": "edit", "kind": "edit",
		"rawInput": map[string]any{"filePath": "/work/tree/b.go", "oldString": "a", "newString": "b"}})
	if d := BuildPermissionDetail("/work/tree", ed); d == nil || d.Path != "/work/tree/b.go" {
		t.Errorf("edit detail = %+v, want Path /work/tree/b.go", d)
	}
}

func TestACP_ExecuteWithoutCommand_RecordsDoubt(t *testing.T) {
	t.Parallel()
	for _, raw := range []map[string]any{nil, {"unrelated": "x"}, {"CommandLine": "   "}} {
		tc, _ := json.Marshal(map[string]any{"kind": "execute", "title": "run_command", "rawInput": raw})
		d := BuildPermissionDetail("/work/tree", tc)
		if d == nil || d.Kind != "execute" || d.PolicyDoubt == "" || d.PolicyCommand != "" {
			t.Errorf("rawInput %v: detail = %+v, want execute with a PolicyDoubt", raw, d)
		}
	}
}
