package runstats

import (
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/taskrunner"
)

// RunStats_ToolSelectionErrors_Counted: a call that ends failed (a denial
// reaches the log as a failed call) counts once however many events it has, and
// a call that re-runs a named tool right after a failure of that tool counts as
// a retry. A success clears the pending failure, and a free-form tool name is
// never matched by name.
func TestRunStats_ToolSelectionErrors_Counted(t *testing.T) {
	c := newCollector()
	ra := newRunAcc("claude-native")
	call := func(id, name, status string) {
		m := map[string]any{"toolCallId": id, "toolStatus": status}
		if name != "" {
			m["toolName"] = name
		}
		c.observe(ra, ev(t, taskrunner.EventTypeToolCall, m), time.Time{})
	}
	call("a1", "mcp__gh__list", "running")
	call("a1", "", "failure")              // failed (name omitted on the result event)
	call("a1", "", "failure")              // the same call again: still one failure
	call("a2", "mcp__gh__list", "running") // retried the failed tool
	call("a2", "", "success")
	call("a3", "mcp__gh__list", "running") // after a success: not a retry
	call("a3", "", "success")
	call("b1", "Read", "failure")
	call("b2", "Read", "running") // retried
	call("b2", "", "failure")     // failed again
	call("b3", "Read", "success") // a later call after b2's failure: retried too
	call("x1", "rm -rf SECRET", "failure")
	call("x2", "rm -rf SECRET", "running") // free-form names are not matched

	got := c.toolErrors
	if got.Failed != 4 || got.Retried != 3 {
		t.Fatalf("tool errors = %+v, want 4 failed and 3 retried", got)
	}
}
