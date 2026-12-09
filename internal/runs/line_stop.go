package runs

import (
	"fmt"
	"time"
)

// LineStoppedError means the workspace line stop is active, so new runs must
// not start (issue #1432).
type LineStoppedError struct {
	WorkspaceID int64
	PulledBy    string
	Reason      string
	PulledAt    time.Time
}

func (e *LineStoppedError) Error() string {
	when := ""
	if !e.PulledAt.IsZero() {
		when = " at " + e.PulledAt.UTC().Format(time.RFC3339)
	}
	return fmt.Sprintf("runs: start: line stopped for workspace %d by %s%s: %s", e.WorkspaceID, e.PulledBy, when, e.Reason)
}
