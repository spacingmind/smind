package runs

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/taskrunner"
)

// TestPermissionTimeout_ReportedAsTimeout: an expired request resolves as a
// timeout (event + reason), never as a human denial (#1206).
func TestPermissionTimeout_ReportedAsTimeout(t *testing.T) {
	t.Parallel()
	reg, r, _, _ := policyRun(t, taskrunner.PermissionSettings{}, "-", false)
	reg.SetPermissionTimeout(30 * time.Millisecond)
	reg.SetHoldOnAskTimeout(false)
	d := runPermissionDecider{reg: reg, r: r}
	optionID, reason, err := d.DecideDetailedWithReason(context.Background(), "run Bash", bashDetail("make build"), allowDenyOptions)
	if err != nil || optionID != "deny-1" {
		t.Fatalf("decide = %q, %v; want deny-1", optionID, err)
	}
	if !taskrunner.IsTimeoutReason(reason) || strings.Contains(reason, "human reviewer") {
		t.Fatalf("reason = %q; want a timeout reason, never a human denial", reason)
	}
	_, resolved := permEvents(r)
	if len(resolved) != 1 || resolved[0].PermissionResolution != taskrunner.PermissionResolvedByTimeout {
		t.Fatalf("resolved events = %+v; want one timeout", resolved)
	}
	// The ACP path (no message channel) records the same timeout.
	if _, err := d.DecideDetailed(context.Background(), "run Bash", bashDetail("make test"), allowDenyOptions); err != nil {
		t.Fatal(err)
	}
	if _, resolved = permEvents(r); len(resolved) != 2 || resolved[1].PermissionResolution != taskrunner.PermissionResolvedByTimeout {
		t.Fatalf("ACP path resolved = %+v; want a second timeout", resolved)
	}
}

// TestPermissionPending_NotifiesHuman: one pending request sends exactly one
// permission.pending notification (the existing channel the push notifier and
// the web card consume); a timeout adds none.
func TestPermissionPending_NotifiesHuman(t *testing.T) {
	t.Parallel()
	reg, r, _, n := policyRun(t, taskrunner.PermissionSettings{}, "-", false)
	reg.SetPermissionTimeout(30 * time.Millisecond)
	reg.SetHoldOnAskTimeout(false)
	d := runPermissionDecider{reg: reg, r: r}
	if _, err := d.DecideDetailed(context.Background(), "run Bash", bashDetail("make build"), allowDenyOptions); err != nil {
		t.Fatal(err)
	}
	if got := n.pending.Load(); got != 1 {
		t.Fatalf("pending notifications = %d; want 1 per request", got)
	}
	if _, err := d.DecideDetailed(context.Background(), "run Bash", bashDetail("make test"), allowDenyOptions); err != nil {
		t.Fatal(err)
	}
	if got := n.pending.Load(); got != 2 {
		t.Fatalf("pending notifications = %d; want 2 for two requests", got)
	}
}

// TestPermissionTimeout_VisibleAfterExpiry: after expiry the run status and
// the task facts keep the count, though nothing is pending any more.
func TestPermissionTimeout_VisibleAfterExpiry(t *testing.T) {
	t.Parallel()
	reg, r, runID, _ := policyRun(t, taskrunner.PermissionSettings{}, "-", false)
	reg.SetPermissionTimeout(20 * time.Millisecond)
	reg.SetHoldOnAskTimeout(false)
	d := runPermissionDecider{reg: reg, r: r}
	for i := 0; i < 2; i++ {
		if _, err := d.DecideDetailed(context.Background(), "run Bash", bashDetail("make build"), allowDenyOptions); err != nil {
			t.Fatal(err)
		}
	}
	if pendingCount(r) != 0 {
		t.Fatal("nothing should be pending after expiry")
	}
	st, err := reg.State(runID)
	if err != nil {
		t.Fatal(err)
	}
	if st.ExpiredPermissions != 2 || st.LastPermissionExpiredAt == nil {
		t.Fatalf("status = %d expired, last %v; want 2 and a time", st.ExpiredPermissions, st.LastPermissionExpiredAt)
	}
	f := reg.TaskRunFacts()[r.taskID]
	if f.ExpiredPermissions != 2 || f.PendingPermissions != 0 || f.LastPermissionExpiredAt == nil {
		t.Fatalf("task fact = %+v; want 2 expired, 0 pending", f)
	}
	// An expiry older than the window drops out of the task facts.
	r.mu.Lock()
	r.lastExpiredAt = time.Now().Add(-2 * RecentExpiryWindow)
	r.mu.Unlock()
	if f := reg.TaskRunFacts()[r.taskID]; f.ExpiredPermissions != 0 {
		t.Fatalf("stale expiry still counted: %+v", f)
	}
}
