package runs

import (
	"time"

	"github.com/spacingmind/smind/internal/runs/failure"
)

// disposition.go -- the derived "what should happen next" of a finished run
// (ADR-0027 section 4, decision D13 of docs/plans/active/orchestration-reference-parity.md). It exists because a run that stopped at a budget cap ends with
// Status done: the agent process finished cleanly, so every consumer that only
// reads the status (a driver's task_wait, a queue's "finished" trigger, a
// glance at the task list) takes the work for complete. The cap is in StopReason,
// where only a reader who knows to look will find it.
//
// Disposition is computed from the status and the stop reason, never stored,
// and is not a status: Status keeps its five values, and nothing that waits
// for a terminal status changes behaviour. It is additive on every surface that
// reports StopReason, so a client that has not heard of it loses nothing.

// DispositionNeedsContinue marks a run that ended at a turn, token or budget
// cap: it is not finished, and a follow-up prompt ("continue") resumes it.
const DispositionNeedsContinue = "needs-continue"

// DispositionUnreported marks a contract run (its profile carries a seat
// contract or any per-run limit, #1068) that ended normally with no
// structured handoff: "done" was claimed in prose at most. A legacy run
// without a contract never reports it.
const DispositionUnreported = "unreported"

// needsContinueStopReasons are the stop reasons that mean "cut off by a cap".
// budget_exceeded is the ADR-0027 budget stop; no code emits it yet, but a run
// that does must read as needing a continue (a budget raise, then "continue")
// without a change here.
var needsContinueStopReasons = map[string]bool{
	"max_turn_requests": true,
	"max_tokens":        true,
	"budget_exceeded":   true,
}

// StopReasonDaemonRestart is the stop reason of a run the daemon ended by going
// down (a graceful shutdown stops it; after a crash the startup reconciliation
// marks it interrupted), recorded only when its chat has a stored agent session
// to resume. Such a run is not finished and "continue" picks it back up.
const StopReasonDaemonRestart = "daemon_restart"

// StopReasonDaemonRestartFresh is the same interruption for a chat with no
// stored session (the run died before the agent reported one): it says why the
// run ended, but there is nothing to continue from.
const StopReasonDaemonRestartFresh = "daemon_restart_fresh"

// Wake-reconcile stop reasons (#1244): a run the reconcile pass found dead
// after a sleep/wake or a lost connection. Both resume on "continue" when the
// chat has a stored session.
const StopReasonHostSleep = "host_sleep"
const StopReasonProcessGone = "process_gone"

// DispositionFor derives a run's disposition. It is empty for a run that is
// still going, failed, was stopped, or finished normally: a run that ended
// "done" at a cap needs a continue, and so does one the daemon's restart cut off
// (an error or a stop by the user already says it did not finish, and a cancel
// is the human's own choice).
func DispositionFor(status Status, stopReason string) string {
	switch {
	case status == StatusDone && needsContinueStopReasons[stopReason]:
		return DispositionNeedsContinue
	case (status == StatusStopped || status == StatusInterrupted) && (stopReason == StopReasonDaemonRestart ||
		stopReason == StopReasonHostSleep || stopReason == StopReasonProcessGone):
		return DispositionNeedsContinue
	}
	return ""
}

// DispositionFacts is what DispositionOf derives a disposition from: the run's
// terminal status and typed failure, whether its chat has a stored agent
// session to resume, and (#1068) whether the run's profile carries a seat
// contract and whether a structured handoff was submitted for it.
type DispositionFacts struct {
	Status         Status
	StopReason     string
	FailureKind    string
	FailureResetAt *time.Time
	// HasSession: the run's chat has a stored agent session (and provider), the
	// thing a "continue" resumes. An error run without one has nothing to resume.
	HasSession bool
	Now        time.Time
	// Contract: the run's profile carries a seat contract (orchestration
	// tools set) or any per-run limit (#1068). Only a contract run can
	// report DispositionUnreported.
	Contract bool
	// Handoff: a structured handoff was submitted for this run (#1068).
	Handoff bool
}

// DispositionOf is DispositionFor plus the resumable failures (J1) and the
// #1068 handoff rules: a contract run that ended done with no handoff row is
// "unreported" -- but a cap stop still wins over any handoff claim, because
// DispositionFor runs first. Every other failure (permission denial or
// timeout, auth/config/provider errors, an unclassified error) stays without
// a disposition: resuming would repeat it. A rate limit with an unknown
// reset time stays with the existing retry and wait machinery (the daemon
// never guesses the time). Without a stored session no error run is
// resumable, same as daemon_restart_fresh. A legacy profile (no contract)
// keeps today's dispositions exactly: neither new rule applies to it.
func DispositionOf(f DispositionFacts) string {
	if d := DispositionFor(f.Status, f.StopReason); d != "" {
		return d
	}
	if f.Status == StatusError {
		if !f.HasSession {
			return ""
		}
		switch f.FailureKind {
		case failure.KindCLIExited:
			return DispositionNeedsContinue
		case failure.KindPlanWindowExhausted, failure.KindRateLimited:
			if f.FailureResetAt != nil && !f.Now.Before(*f.FailureResetAt) {
				return DispositionNeedsContinue
			}
		}
		return ""
	}
	if f.Status == StatusDone && f.Contract && !f.Handoff {
		return DispositionUnreported
	}
	return ""
}
