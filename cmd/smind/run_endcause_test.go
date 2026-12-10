package main

import (
	"strings"
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/runs"
)

func TestRunStatusTextShowsPermissionEndCause(t *testing.T) {
	r := runSummaryRow{Status: string(runs.StatusDone), Err: `cancelled: permission "git ls-tree origin/develop" timed out after 5m0s`}
	got := runStatusText(r, time.Now())
	if !strings.HasPrefix(got, "done (cancelled: permission ") || !strings.Contains(got, "timed out after 5m0s") {
		t.Fatalf("runStatusText = %q", got)
	}
}
