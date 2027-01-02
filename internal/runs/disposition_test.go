package runs

import (
	"testing"
	"time"
)

// The status values are unchanged by D13: a disposition is not a status.
func TestDispositionIsNotAStatus(t *testing.T) {
	for _, s := range []Status{StatusRunning, StatusDone, StatusError, StatusStopped, StatusInterrupted} {
		if string(s) == DispositionNeedsContinue {
			t.Fatalf("status %q collides with the disposition value", s)
		}
		if !ValidRunListStatus(s) {
			t.Fatalf("status %q is no longer a valid run.list status", s)
		}
	}
	if ValidRunListStatus(Status(DispositionNeedsContinue)) {
		t.Fatal(`"needs-continue" must not be accepted as a run status`)
	}
}

// TestDispositionOf is the J1 table: which finished runs offer a continue. Each
// row names why. The rate_limited rows hinge on the reset time against Now.
func TestDispositionOf(t *testing.T) {
	now := time.Date(2026, 10, 25, 12, 0, 0, 0, time.UTC)
	past, future := now.Add(-time.Minute), now.Add(time.Hour)
	tests := []struct {
		name string
		f    DispositionFacts
		want string
	}{
		{"done at max_turn_requests", DispositionFacts{Status: StatusDone, StopReason: "max_turn_requests"}, DispositionNeedsContinue},
		{"done at max_tokens", DispositionFacts{Status: StatusDone, StopReason: "max_tokens"}, DispositionNeedsContinue},
		{"done at budget_exceeded", DispositionFacts{Status: StatusDone, StopReason: "budget_exceeded"}, DispositionNeedsContinue},
		{"stopped by daemon_restart", DispositionFacts{Status: StatusStopped, StopReason: StopReasonDaemonRestart}, DispositionNeedsContinue},
		{"interrupted by daemon_restart", DispositionFacts{Status: StatusInterrupted, StopReason: StopReasonDaemonRestart}, DispositionNeedsContinue},
		{"daemon_restart_fresh: no session", DispositionFacts{Status: StatusInterrupted, StopReason: StopReasonDaemonRestartFresh}, ""},
		{"stopped by the user", DispositionFacts{Status: StatusStopped, StopReason: "cancelled", HasSession: true}, ""},
		{"done normally", DispositionFacts{Status: StatusDone, StopReason: "end_turn", HasSession: true}, ""},
		{"error cli_exited with a session", DispositionFacts{Status: StatusError, FailureKind: "cli_exited", HasSession: true}, DispositionNeedsContinue},
		{"error cli_exited without a session", DispositionFacts{Status: StatusError, FailureKind: "cli_exited"}, ""},
		{"error rate_limited, reset passed", DispositionFacts{Status: StatusError, FailureKind: "rate_limited", FailureResetAt: &past, HasSession: true}, DispositionNeedsContinue},
		{"error rate_limited, reset at Now", DispositionFacts{Status: StatusError, FailureKind: "rate_limited", FailureResetAt: &now, HasSession: true}, DispositionNeedsContinue},
		{"error rate_limited, reset in the future", DispositionFacts{Status: StatusError, FailureKind: "rate_limited", FailureResetAt: &future, HasSession: true}, ""},
		{"error rate_limited, reset unknown", DispositionFacts{Status: StatusError, FailureKind: "rate_limited", HasSession: true}, ""},
		{"error rate_limited, reset passed, no session", DispositionFacts{Status: StatusError, FailureKind: "rate_limited", FailureResetAt: &past}, ""},
		{"error permission denied/timeout (no kind)", DispositionFacts{Status: StatusError, HasSession: true}, ""},
		{"error auth", DispositionFacts{Status: StatusError, FailureKind: "auth", HasSession: true}, ""},
		{"error invalid model", DispositionFacts{Status: StatusError, FailureKind: "invalid_model", HasSession: true}, ""},
		{"error refused", DispositionFacts{Status: StatusError, FailureKind: "refused", HasSession: true}, ""},
		{"cli_exited kind on a running run", DispositionFacts{Status: StatusRunning, FailureKind: "cli_exited", HasSession: true}, ""},
		{"cli_exited kind on a done run", DispositionFacts{Status: StatusDone, FailureKind: "cli_exited", HasSession: true}, ""},
	}
	for _, tt := range tests {
		tt.f.Now = now
		if got := DispositionOf(tt.f); got != tt.want {
			t.Errorf("%s: DispositionOf = %q, want %q", tt.name, got, tt.want)
		}
	}
}
