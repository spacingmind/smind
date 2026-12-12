package main

import (
	"strings"
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/runs"
	"github.com/spacingmind/smind/internal/runs/failure"
)

func TestRunStatusTextShowsPermissionEndCause(t *testing.T) {
	r := runSummaryRow{Status: string(runs.StatusDone), Err: `cancelled: permission "git ls-tree origin/develop" timed out after 5m0s`}
	got := runStatusText(r, time.Now())
	if !strings.HasPrefix(got, "done (cancelled: permission ") || !strings.Contains(got, "timed out after 5m0s") {
		t.Fatalf("runStatusText = %q", got)
	}
}

func TestRunStatusTextShowsPermissionEndCauseAfterProviderError(t *testing.T) {
	cause := `cancelled: permission "make test" was abandoned by the provider`
	r := runSummaryRow{Status: string(runs.StatusError), FailureKind: failure.KindCLIExited, Err: cause}
	if got := runStatusText(r, time.Now()); !strings.Contains(got, cause) {
		t.Fatalf("generic provider failure hid permission cause: %q", got)
	}
}
