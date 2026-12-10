package runs

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/spacingmind/smind/internal/taskrunner"
)

// endcause.go -- why a run ended because of a permission (#1479). A run whose
// request was denied, timed out or abandoned usually ends "done (cancelled)":
// the provider stops the turn, and nothing says why. The cause is derived from
// the run's own permission events as they are recorded and stored in the
// run's err text when the run finishes, so `task runs`, the UI run row and the
// parent's child event all show it.

// StopReasonCancelled is the stop reason a provider reports for a turn that
// was cut short (an ACP "cancelled" stop).
const StopReasonCancelled = "cancelled"

// permEndCauseSummaryRunes caps the command text quoted in a cause.
const permEndCauseSummaryRunes = 100

// permRequestNote remembers what one pending request asked, to word the cause.
type permRequestNote struct {
	summary string
	options []taskrunner.PermissionOption
}

// notePermissionEventLocked updates the run's permission cause from one event.
// r.mu must be held. A later allow clears it: the run got past that request.
func (r *run) notePermissionEventLocked(e taskrunner.Event) {
	switch e.Type {
	case taskrunner.EventTypePermissionRequest:
		if r.permNotes == nil {
			r.permNotes = make(map[string]permRequestNote)
		}
		r.permNotes[e.PermissionRequestID] = permRequestNote{summary: e.PermissionSummary, options: e.PermissionOptions}
	case taskrunner.EventTypePermissionResolved:
		note := r.permNotes[e.PermissionRequestID]
		delete(r.permNotes, e.PermissionRequestID)
		what := quoteSummary(note.summary)
		switch e.PermissionResolution {
		case taskrunner.PermissionResolvedByTimeout:
			r.permCause = fmt.Sprintf("permission %s timed out after %s", what, r.permWaitLabel())
		case taskrunner.PermissionResolvedByProviderCancellation:
			r.permCause = fmt.Sprintf("permission %s was abandoned by the provider", what)
		case taskrunner.PermissionResolvedByPolicyDeny:
			r.permCause = fmt.Sprintf("permission %s was denied by policy", what)
		default:
			if isRejectOption(note.options, e.PermissionOptionID) {
				r.permCause = fmt.Sprintf("permission %s was denied", what)
			} else if e.PermissionOptionID != "" {
				r.permCause = ""
			}
		}
	}
}

func (r *run) permWaitLabel() string {
	if r.permWait <= 0 {
		return "the permission timeout"
	}
	return r.permWait.Round(time.Second).String()
}

func isRejectOption(options []taskrunner.PermissionOption, id string) bool {
	for _, o := range options {
		if o.ID == id {
			return strings.HasPrefix(o.Kind, "reject")
		}
	}
	return false
}

func quoteSummary(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > permEndCauseSummaryRunes {
		s = string(r[:permEndCauseSummaryRunes]) + "…"
	}
	return `"` + s + `"`
}

// EndCause is the text a finished run shows when a permission ended it:
// "cancelled: permission "…" timed out after 5m0s". "" when no permission
// is to blame (no cause recorded, or the run did not end cancelled).
func EndCause(stopReason, permCause string) string {
	if permCause == "" || stopReason != StopReasonCancelled {
		return ""
	}
	return stopReason + ": " + permCause
}

// A provider may abandon its pending request by returning a context error
// without emitting a cancelled stop event. Preserve the permission cause in
// that error path too, without attributing unrelated provider errors to it.
func permissionFailureCause(stopReason, permCause string, err error) string {
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		stopReason = StopReasonCancelled
	}
	return EndCause(stopReason, permCause)
}
