package runs

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/taskrunner"
)

var endCauseOptions = []taskrunner.PermissionOption{{ID: "allow-1", Kind: "allow_once"}, {ID: "deny-1", Kind: "reject_once"}}

func feedPermission(r *run, id, summary string, res taskrunner.PermissionResolution, option string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.notePermissionEventLocked(taskrunner.Event{Type: taskrunner.EventTypePermissionRequest, PermissionRequestID: id, PermissionSummary: summary, PermissionOptions: endCauseOptions})
	r.notePermissionEventLocked(taskrunner.Event{Type: taskrunner.EventTypePermissionResolved, PermissionRequestID: id, PermissionOptionID: option, PermissionResolution: res})
}

func TestRunEndCausePermissionTimeout(t *testing.T) {
	r := &run{permWait: 5 * time.Minute}
	feedPermission(r, "1", "git ls-tree origin/develop plugin-examples/", taskrunner.PermissionResolvedByTimeout, "deny-1")
	got := EndCause(StopReasonCancelled, r.permCause)
	want := `cancelled: permission "git ls-tree origin/develop plugin-examples/" timed out after 5m0s`
	if got != want {
		t.Fatalf("EndCause = %q, want %q", got, want)
	}
	if EndCause("end_turn", r.permCause) != "" {
		t.Fatal("a run that did not end cancelled must carry no permission cause")
	}
}

func TestRunEndCausePermissionDeny(t *testing.T) {
	r := &run{}
	feedPermission(r, "1", "rm -rf build", taskrunner.PermissionResolvedByHuman, "deny-1")
	if got := EndCause(StopReasonCancelled, r.permCause); got != `cancelled: permission "rm -rf build" was denied` {
		t.Fatalf("human deny: %q", got)
	}
	feedPermission(r, "2", "make", taskrunner.PermissionResolvedByPolicyDeny, "deny-1")
	if got := r.permCause; !strings.Contains(got, "denied by policy") {
		t.Fatalf("policy deny: %q", got)
	}
	feedPermission(r, "3", "make test", taskrunner.PermissionResolvedByProviderCancellation, "")
	if got := r.permCause; !strings.Contains(got, "abandoned by the provider") {
		t.Fatalf("provider cancel: %q", got)
	}
	// A later allow means the run got past it.
	feedPermission(r, "4", "make test", taskrunner.PermissionResolvedByHuman, "allow-1")
	if r.permCause != "" {
		t.Fatalf("a later allow must clear the cause, got %q", r.permCause)
	}
}

func TestRunEndCauseShownInChildEvent(t *testing.T) {
	block := BuildChildEventBlock(ChildEventFacts{
		TaskID: 7, Title: "t", RunID: "r1", Status: "done", StopReason: "cancelled",
		EndCause: `cancelled: permission "git ls-tree origin/develop" timed out after 5m0s`,
	})
	if !strings.Contains(block, `permission "git ls-tree origin/develop" timed out after 5m0s`) {
		t.Fatalf("child event hides the cause: %s", block)
	}
}

func TestRunEndCauseProviderAbandonmentWithoutStopEvent(t *testing.T) {
	r := &run{}
	feedPermission(r, "1", "make test", taskrunner.PermissionResolvedByProviderCancellation, "")
	for _, err := range []error{context.Canceled, context.DeadlineExceeded} {
		if got := permissionFailureCause("", r.permCause, err); !strings.Contains(got, "abandoned by the provider") {
			t.Fatalf("missing cause for %v: %q", err, got)
		}
	}
	if got := permissionFailureCause("", r.permCause, errors.New("unrelated failure")); got != "" {
		t.Fatalf("unrelated error attributed to a permission: %q", got)
	}
}

func TestRunEndCauseErrorShownInChildEvent(t *testing.T) {
	e := newNotifyEnv(t)
	cause := `cancelled: permission "make test" was abandoned by the provider`
	facts := e.reg.childEventFacts(e.child, store.Run{
		ID: "permission-error", TaskID: e.child.ID, Status: string(StatusError),
		ErrMsg: cause, FailureKind: "cli_exited",
	})
	if got := BuildChildEventBlock(facts); !strings.Contains(got, cause) {
		t.Fatalf("error child event hid permission cause: %s", got)
	}
}
