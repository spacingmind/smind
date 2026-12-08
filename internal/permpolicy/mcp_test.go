package permpolicy

import (
	"fmt"
	"testing"
)

func TestPolicy_MCPReadOnly_AllowablePerSeat(t *testing.T) {
	wt := t.TempDir()
	for _, tool := range []string{"task_wait", "task_status", "task_logs", "validation_get"} {
		p, err := Load([]byte(fmt.Sprintf("version: 1\nrules:\n  - id: mcp-read\n    action: allow\n    why: read-only MCP\n    match:\n      seats: [lead-agy]\n      tool: %s\n", tool)))
		if err != nil {
			t.Fatal(err)
		}
		for _, seat := range []string{"lead-agy", "lead-other", "peer-agy", ""} {
			d := Decide(Request{Tool: tool, Seat: seat, Worktree: wt, Cwd: wt}, p)
			want := ActionAsk
			if seat == "lead-agy" {
				want = ActionAllow
			}
			if d.Action != want {
				t.Fatalf("%s seat %q: %+v, want %s", tool, seat, d, want)
			}
		}
		for _, other := range []string{"validation_request", "task_send", "task_archive", "Bash", "task_wait_extra"} {
			if d := Decide(Request{Tool: other, Seat: "lead-agy", Worktree: wt, Cwd: wt}, p); d.Action != ActionAsk {
				t.Fatalf("rule for %s widened to %s: %+v", tool, other, d)
			}
		}
	}
}
