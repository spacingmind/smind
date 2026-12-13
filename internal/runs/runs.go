// Package runs tracks a task.prompt turn as a Run: a server-side object
// with a lifetime independent of whichever WebSocket connection started it.
// A Registry owns each Run's background goroutine (driving
// taskrunner.Runner.RunPrompt to completion regardless of whether anyone
// is still watching) plus its accumulated event history, so a later
// connection can list runs, attach to a still-running one (backfilled with
// everything emitted so far, then the live tail), fetch its full history
// without live-following, or stop it -- all independent of which
// connection, if any, originally started it.
package runs

import (
	"errors"
	"time"

	"github.com/spacingmind/smind/internal/attach"
	"github.com/spacingmind/smind/internal/runs/failure"
	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/taskrunner"
)

// Event is the unit of a Run's history and live stream. It's exactly
// taskrunner.Event: Registry doesn't need to add anything to it, since
// Run-level bookkeeping (status, timestamps, stop reason) lives on
// RunStatus instead.
type Event = taskrunner.Event

// Status is a Run's lifecycle state.
type Status string

const (
	// StatusRunning is a Run's state from Start until its RunPrompt call
	// returns.
	StatusRunning Status = "running"

	// StatusDone is a Run that completed its turn normally.
	StatusDone Status = "done"

	// StatusError is a Run whose RunPrompt call returned an error not
	// caused by Stop (a backend failure, a bad task, etc.).
	StatusError Status = "error"

	// StatusStopped is a Run that ended because Stop was called on it,
	// distinguished from StatusError so callers can tell a deliberate stop
	// from an actual backend failure.
	StatusStopped Status = "stopped"

	// StatusInterrupted is a Run whose persisted row was still "running"
	// when the daemon started up -- meaning the process driving it is
	// definitely gone (nothing ties a run.start-originated subprocess's
	// lifetime to the daemon's; see Registry.CloseAll's doc comment), but
	// unlike StatusStopped (a deliberate, successful cancellation) or
	// StatusError (a reported backend failure), its actual fate is unknown.
	// Only ever assigned by Registry's startup reconciliation, never by a
	// live run.
	StatusInterrupted Status = "interrupted"
)

// ProgressState is the run.progress payload state vocabulary (a subset of
// Status). The values match StatusRunning / StatusDone; the names exist so
// call sites do not spell the wire strings.
const (
	ProgressStateRunning = "running"
	ProgressStateDone    = "done"

	// Aliases kept for call sites and tests that name the progress consumer
	// state differently.
	ProgressRunStateRunning = "running"
	ProgressRunStateDone    = "done"
	RunProgressStateRunning = "running"
	RunProgressStateDone    = "done"
)

// RunStatus is a point-in-time snapshot of a Run's identity and lifecycle
// state, returned by History and (as RunSummary) by List.
type RunStatus struct {
	ID         string
	TaskID     int64
	ChatID     int64
	Provider   taskrunner.Provider
	Prompt     string
	Status     Status
	StartedAt  time.Time
	FinishedAt *time.Time

	// TraceID is the stable trace correlation id for this run (derived from ID).
	TraceID string `json:"traceId,omitempty"`

	// StopReason is populated once Status is StatusDone, carrying the
	// taskrunner.EventTypeDone event's StopReason.
	StopReason string

	// SideEffects is what a run interrupted by a restart may have changed:
	// "some", "none" or empty (unknown / not interrupted).
	SideEffects string `json:"sideEffects,omitempty"`

	// Disposition is derived from Status and StopReason (DispositionFor):
	// "needs-continue" for a run that ended done at a turn/token/budget cap,
	// empty otherwise. It is not a status and is never stored.
	Disposition string

	// FailureKind is the typed terminal reason of an error run (ADR-0041 B1):
	// rate_limited, cli_exited (the CLI died without a result) or empty.
	FailureKind string
	// FailureWindow is the exhausted quota window ("5h", "weekly", ...) or "".
	FailureWindow string
	// FailureResetAt is when the quota resets (UTC); nil = unknown.
	FailureResetAt *time.Time
	// FailureResetInferred: FailureResetAt was read in an assumed zone (shown
	// as approximate, "≈").
	FailureResetInferred bool
	// FailureResetZone names the zone the reset's text was read in (see
	// failure.Result.ResetZone); "" = none.
	FailureResetZone string
	// FailureAction is the next step for the failure (failure.NextAction),
	// derived on read, never stored; nil = none.
	FailureAction *failure.Action

	// ProfileID is the agent profile the run was launched with (0 = none)
	// and FailoverOf the run it continues after a rate limit ("" = none);
	// ADR-0041 F2.
	ProfileID  int64
	FailoverOf string

	// Carry is how the run's provider session began (#1147): "native" (it
	// resumed the chat's own provider session), "summary" (a fresh session
	// given a summary of earlier turns; run.carriedSummary returns the text)
	// or "none" (a fresh session, nothing carried). Omitted when not
	// recorded: a run that has not reached its provider yet, a system run,
	// or a row older than #1147.
	Carry string `json:"carry,omitempty"`

	// ExpiredPermissions counts this run's permission requests that expired
	// with no answer (#1206); LastPermissionExpiredAt is when the latest did.
	// Both omitted while none expired; in memory only.
	ExpiredPermissions      int        `json:"ExpiredPermissions,omitempty"`
	LastPermissionExpiredAt *time.Time `json:"LastPermissionExpiredAt,omitempty"`

	// PendingPermission is true while this run waits on an unanswered
	// permission request (#1371): the web attention resync reads it from
	// run.list instead of fetching every running run's whole log just to
	// detect one. Omitted when false; in memory only.
	PendingPermission bool `json:"PendingPermission,omitempty"`

	// PermissionHeld is true while a pending request has passed the permission
	// timeout and is held for the Human instead of denied (#1479): the run is
	// waiting on the Human, with no clock running. In memory only.
	PermissionHeld bool `json:"PermissionHeld,omitempty"`

	// HistoryPrunedAt is when retention deleted this run's detailed events;
	// nil while they exist. History/Tail then serve a summary.
	HistoryPrunedAt *time.Time

	// Err is populated once Status is StatusError, carrying the error
	// RunPrompt returned.
	Err string

	// PermissionMode/AutoAccept are this run's current provider-native
	// permission settings (ADR-0019) -- live (may differ from what Start
	// was called with, see Registry.SetPermissionMode/SetAutoAccept) for a
	// running run, and whatever they last were for a finished one.
	PermissionMode string
	AutoAccept     bool

	// ThinkingLevel is this run's taskrunner.ThinkingLevel as passed to
	// Start -- immutable thereafter (see the run struct's own field doc
	// comment), Claude-only, and not persisted across a daemon restart (a
	// rehydrated run always reports taskrunner.ThinkingLevelUnspecified
	// here). Lets a caller determine whether a failed Claude-native run has
	// a higher tier left to retry at ((removed 2026-12-09, see git history)
	// and-retry-effort.md's Item B).
	ThinkingLevel taskrunner.ThinkingLevel

	// AppliedEffort is the effort the run header shows (#1061 AC11): the
	// level the CLI reported on system/init.effort, or the requested level
	// when the CLI reported none. Empty when the run did not request an
	// effort. Not persisted across a daemon restart (same as ThinkingLevel).
	// The json names match the other untagged RunStatus fields (PascalCase)
	// and omitempty keeps a run with no effort off the wire.
	AppliedEffort string `json:"AppliedEffort,omitempty"`
	// EffortUnconfirmed is true when AppliedEffort is the requested level
	// because the CLI reported no applied effort (shown as "requested", D6).
	EffortUnconfirmed bool `json:"EffortUnconfirmed,omitempty"`

	// Model is the model this run was asked to use (ADR-0025), "" for the
	// provider's default; persisted, so it survives a daemon restart.
	Model string

	// Usage is what the agent itself reported this run consumed (ADR-0020);
	// nil until the run has emitted a usage event (a run whose backend
	// reports nothing never gets one).
	Usage *RunUsage `json:"usage,omitempty"`

	// BaseSHA/HeadSHA/Dirty are the run's git provenance (O1): the
	// worktree's HEAD at start and at the terminal state, and its dirty
	// state at the latest successful capture. nil = unknown (git failed,
	// no worktree, or a pre-O1 row).
	BaseSHA *string
	HeadSHA *string
	Dirty   *bool

	// Purpose is "user" for ordinary runs (omitted on the wire) or the
	// system purpose ("reflect", "curate") of a learning run (ADR-0026).
	Purpose string `json:"purpose,omitempty"`

	// Origin is who authored the run's prompt (human, orchestrator,
	// agent); omitted when unknown.
	Origin string `json:"origin,omitempty"`

	// Attachments is the public metadata of the prompt's attachments
	// (ADR-0038); never bytes. Omitted when the run had none.
	Attachments []attach.Item `json:"attachments,omitempty"`

	// Limits is the per-run limit contract the profile set (#1068,
	// ADR-0027 R5): the caps and which of them this provider cannot
	// enforce. Omitted when the profile set none.
	Limits *RunLimits `json:"limits,omitempty"`

	// Handoff is the run's structured handoff (#1068, ADR-0027 R6) when one
	// was submitted, carrying the Lead's review when one was recorded.
	// Omitted otherwise.
	Handoff *RunHandoff `json:"handoff,omitempty"`
}

// RunUsage is RunStatus's usage totals. Every numeric field is nil when the
// backend didn't report it -- never estimated, and nil is not 0.
type RunUsage struct {
	InputTokens       *int64   `json:"inputTokens,omitempty"`
	CachedInputTokens *int64   `json:"cachedInputTokens,omitempty"`
	CacheWriteTokens  *int64   `json:"cacheWriteTokens,omitempty"`
	OutputTokens      *int64   `json:"outputTokens,omitempty"`
	ReasoningTokens   *int64   `json:"reasoningTokens,omitempty"`
	CostUSD           *float64 `json:"costUsd,omitempty"`
	Model             *string  `json:"model,omitempty"`
	ContextUsed       *int64   `json:"contextUsed,omitempty"`
	ContextSize       *int64   `json:"contextSize,omitempty"`
	Source            string   `json:"source"`
}

// UsageFromEvent converts a usage event's payload to its wire/summary shape.
func UsageFromEvent(u *taskrunner.Usage) *RunUsage {
	if u == nil {
		return nil
	}
	return &RunUsage{
		InputTokens: u.Input, CachedInputTokens: u.CachedInput, CacheWriteTokens: u.CacheWrite,
		OutputTokens: u.Output, ReasoningTokens: u.Reasoning, CostUSD: u.CostUSD, Model: u.Model,
		ContextUsed: u.ContextUsed, ContextSize: u.ContextSize, Source: string(u.Source),
	}
}

func runUsageFromStore(u store.RunUsage) *RunUsage {
	return &RunUsage{
		InputTokens: u.InputTokens, CachedInputTokens: u.CachedInputTokens, CacheWriteTokens: u.CacheWriteTokens,
		OutputTokens: u.OutputTokens, ReasoningTokens: u.ReasoningTokens, CostUSD: u.CostUSD, Model: u.Model,
		ContextUsed: u.ContextUsed, ContextSize: u.ContextSize, Source: u.Source,
	}
}

// RunSummary is the shape List returns; it's the same information as
// RunStatus, named separately because a run list and a single run's status
// lookup are different call sites even though they carry identical data
// today.
type RunSummary = RunStatus

// ErrNotFound is returned by Subscribe, History, and Stop when no Run with
// the given ID is known to the Registry -- either it never existed, or it
// finished long enough ago to have been evicted (see Registry's doc
// comment on retention).
var ErrNotFound = errors.New("runs: run not found")

// FailureResetRFC3339 formats rs.FailureResetAt as RFC 3339 UTC, "" when unknown.
func FailureResetRFC3339(rs RunStatus) string {
	if rs.FailureResetAt == nil {
		return ""
	}
	return rs.FailureResetAt.UTC().Format(time.RFC3339)
}
