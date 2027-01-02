package taskrunner

import (
	"encoding/json"
	"time"
)

// EventType discriminates which fields of an Event are populated.
//
// New values are always appended, never inserted -- EventType is persisted
// as its bare integer value (internal/runs/persist.go's persistedEvent),
// so inserting a new constant earlier in this list would silently
// reinterpret the type of every already-persisted event on the next
// decode. See (removed 2026-12-09, see git history)'s Compatibility
// strategy.
type EventType int

const (
	// EventTypeText is a chunk of assistant text streamed from the agent
	// mid-turn.
	EventTypeText EventType = iota

	// EventTypeDone is the terminal event for a turn: exactly one is sent,
	// last, before the events channel passed to Runner.RunPrompt is closed.
	EventTypeDone

	// EventTypePermissionRequest records a pending human-in-the-loop
	// permission request raised mid-turn (see PermissionDecider). Unlike
	// EventTypeText/EventTypeDone, this is never sent on the events channel
	// RunPrompt owns -- internal/runs constructs a PermissionDecider whose
	// Decide method records this event (and EventTypePermissionResolved)
	// directly via Registry.record, from whichever goroutine the provider
	// dispatches the permission callback on. See internal/runs/registry.go's
	// runPermissionDecider for why that's safe and EventTypeText/EventTypeDone's
	// single-writer events channel is not.
	EventTypePermissionRequest

	// EventTypePermissionResolved records the resolution of a prior
	// EventTypePermissionRequest (same PermissionRequestID). Recorded the
	// same way as EventTypePermissionRequest, immediately after the
	// decider's blocked Decide call wakes up with an answer.
	EventTypePermissionResolved

	// EventTypeUserMessage is a user-turn text chunk, populated by the ACP
	// path's "user_message_chunk" (e.g. a multi-agent GLM/Kimi session
	// synthesizing a follow-up user turn) and by a Claude Code user-line
	// echo (--replay-user-messages). The runs forwarder drops a Claude
	// line that only repeats the prompt, and turns one that matches a
	// pending steer into user_steer. See
	// (removed 2026-12-09, see git history)
	EventTypeUserMessage

	// EventTypeThinking is a reasoning/thinking text chunk: Claude Code's
	// ThinkingBlock, or ACP's "agent_thought_chunk".
	EventTypeThinking

	// EventTypeToolCall records one tool call's identity, input, lifecycle
	// status, and result. ToolCallID correlates multiple EventTypeToolCall
	// events for the same call -- typically one with ToolStatus
	// ToolStatusRunning when the call starts, followed later by one with
	// ToolStatusSuccess or ToolStatusFailure carrying ToolResult -- so a
	// UI merges them into one card rather than creating a new one per
	// status change. A later event may omit fields (ToolName, ToolInput)
	// that an earlier one for the same ToolCallID already carried -- ACP's
	// tool_call_update is a partial update, not a restatement of the full
	// call -- so a merge-by-ID, not replace-by-ID, is required.
	//
	// Not produced by Codex-native turns in this pass: internal/codex only
	// models Codex's text-delta notifications today, not its
	// item-lifecycle protocol. See
	// (removed 2026-12-09, see git history)'s Decision for why that
	// gap is deliberate.
	EventTypeToolCall

	// EventTypeRaw preserves an ACP session-update kind acpEvent doesn't
	// otherwise recognize (e.g. "plan", or any kind a future ACP revision
	// or provider adds) instead of silently dropping it -- see
	// (removed 2026-12-09, see git history) RawKind and
	// RawPayload carry the original wire kind and payload; no other field
	// is populated.
	EventTypeRaw

	// EventTypeSessionNote is a non-fatal, human-readable note about this
	// turn's session continuity, populated in Text: the run proceeded (a
	// fresh session was started), but a stored session handle could not be
	// resumed -- either because the provider doesn't support resume at all,
	// or because resuming the stored id itself failed (a stale/unknown
	// session). Never sent instead of EventTypeDone, only before it -- see
	// ADR-0016 section 2 / (removed 2026-12-09, see git history)'s P2.5.
	EventTypeSessionNote

	// EventTypePermissionModeChanged reports the provider-native permission
	// mode the session is actually in, populated in Text (ADR-0019): sent
	// by an ACP run once its start mode is applied (so a run that left the
	// agent in its own start mode records which one that is), and again
	// whenever the agent reports its own switch (current_mode_update). It
	// is bookkeeping for the run's status, not transcript: internal/runs
	// applies it to the run and never records it into history.
	EventTypePermissionModeChanged

	// EventTypeUsage carries the usage one turn consumed, normalized from
	// the agent's own report, in Usage (ADR-0020, ADR-0008). Sent once per
	// turn, just before EventTypeDone. Never carries prompt text.
	EventTypeUsage

	// EventTypeMcpServers reports which configured MCP servers applied to
	// this run's workspace and how each fared -- active on the agent's
	// wire, dropped (transport the agent doesn't advertise, an
	// unresolvable stdio command, or a provider without MCP support), or
	// failed to start (ADR-0018). Names, transports, and fixed status/
	// reason enums only: never a command, args, url, env, or header value,
	// which may carry secrets. ACP and Codex send it once per turn (before
	// the session is created); Claude-native sends it at start with every
	// row active, then again after the CLI's init message only when the
	// CLI reported failed servers (latest event wins). Sent only when at
	// least one server applies -- a run with no servers behaves exactly
	// as before.
	EventTypeMcpServers

	// EventTypeRateLimit is bookkeeping about the backend's own rate-limit
	// state (a claude-native rate_limit_event with status rejected); like
	// EventTypePermissionModeChanged it is for internal/runs to apply to
	// the run and is never recorded into the transcript.
	EventTypeRateLimit

	// EventTypeQuestionRequest records a pending question an agent asked the
	// human (ADR-0055): Question carries the request id and the questions.
	// Recorded directly by internal/runs, like the permission events.
	EventTypeQuestionRequest

	// EventTypeQuestionResolved records how a question request ended:
	// Question carries the same request id, the resolution and, for a human
	// answer, the answers.
	EventTypeQuestionResolved

	// EventTypeUserSteer records one mid-turn steer (ADR-0021 amendment).
	// Steer carries the id, text, source and state. Appended after
	// question_resolved so already-persisted rows keep their type numbers.
	// The integer value is 15.
	EventTypeUserSteer

	// EventTypeEffort reports the effort a claude-native run is showing
	// (#1061 AC11). Text is the level. EffortUnconfirmed is set when the
	// CLI's system/init frame named no effort, so Text is the level the run
	// asked for and the header shows it as "requested" (D6). Like
	// EventTypeRateLimit it is for internal/runs to apply to the run and is
	// never recorded into the transcript.
	EventTypeEffort
)

// SteerEvent is one mid-turn steer (ADR-0021). State is sent (written,
// not yet acked), echoed (the provider showed it land), queued (it fell
// back to the chat queue) or failed.
type SteerEvent struct {
	SteerID string    `json:"steerId"`
	Text    string    `json:"text"`
	Source  string    `json:"source"`
	State   string    `json:"state"`
	TurnID  string    `json:"turnId,omitempty"`
	At      time.Time `json:"at"`
}

// SteerAck is what a successful steer write reports. EchoedNow is set when
// the provider acks the injection itself (Codex turn/steer). Claude leaves
// it false until the replayed user line arrives.
type SteerAck struct {
	EchoedNow bool
	TurnID    string
}

// RateLimitSignal is the payload of EventTypeRateLimit.
type RateLimitSignal struct {
	// Status is the backend's reported status ("rejected", "allowed", ...).
	Status string
	// ResetsAt is when the limit resets; zero means unknown.
	ResetsAt time.Time
	// Type is the backend's limit kind (e.g. "five_hour").
	Type string
	// Utilization is the backend's reported utilization fraction (0..1)
	// for non-rejected events; zero when unknown.
	Utilization float64
	// Windows carries per-window observations when the event reports more
	// than one window. When empty, the top-level fields are the only window.
	Windows []RateLimitWindow
}

// RateLimitWindow is one window carried by a rate_limit_event.
type RateLimitWindow struct {
	Type        string
	Utilization float64
	ResetsAt    time.Time
}

// McpServerState status values for Event.McpServers (ADR-0018): a server
// the agent was handed, one that was dropped before the wire, or one the
// Claude CLI reported as failed to start.
const (
	McpStatusActive  = "active"
	McpStatusDropped = "dropped"
	McpStatusFailed  = "failed"
)

// McpServerState reason values, set whenever Status is not active.
const (
	// McpReasonTransportUnsupported: the agent doesn't advertise the
	// server's transport.
	McpReasonTransportUnsupported = "transport_unsupported"
	// McpReasonCommandNotFound: a stdio server's command wasn't resolvable
	// in PATH.
	McpReasonCommandNotFound = "command_not_found"
	// McpReasonProviderUnsupported: the provider has no MCP mechanism yet
	// (Codex, deferred per ADR-0018 resolved decision 1).
	McpReasonProviderUnsupported = "provider_unsupported"
	// McpReasonFailedToStart: the Claude CLI's init message reported the
	// server with status "failed".
	McpReasonFailedToStart = "failed_to_start"
)

// McpServerState is one configured MCP server's disposition for a run, as
// carried by EventTypeMcpServers. Deliberately names and fixed enums only
// -- no command, args, url, env, or header value ever appears here.
type McpServerState struct {
	Name      string `json:"name"`
	Transport string `json:"transport"`
	Status    string `json:"status"`
	Reason    string `json:"reason,omitempty"`
}

// Unified ToolStatus values for Event.ToolStatus, spanning both providers'
// own status vocabularies: Claude Code has no explicit tool-call status at
// all (a ToolUseBlock's completion is only ever known once its matching
// ToolResultBlock arrives), and ACP's ToolCallStatus
// ("pending"/"in_progress"/"completed"/"failed") is richer than a UI card
// needs to distinguish. ToolStatusRunning covers both ACP's "pending" and
// "in_progress" -- neither has a result yet, and a UI's running-state
// rendering (e.g. a spinner) doesn't need to distinguish "not started" from
// "in flight".
const (
	ToolStatusRunning = "running"
	ToolStatusSuccess = "success"
	ToolStatusFailure = "failure"
)

// Event is the provider-agnostic streaming update Runner.RunPrompt emits,
// translated from whichever backend (acp.SessionUpdate for GLM/ACP, or
// claudecode.Message/ResultMessage for Claude Code native) is actually
// driving the task.
//
// Text/user-message/thinking/tool-call events cover what
// (removed 2026-12-09, see git history)'s audit found both
// supported providers can actually produce: a text chunk, a reasoning
// chunk, and a tool call's identity/input/status/result. ACP and Claude
// Code each also carry a few things this type still doesn't model (ACP's
// plan updates, Claude Code's other content block kinds) -- Raw carries
// the original update so a caller that needs backend-specific detail
// beyond what's typed here can still get at it, without Event having to
// grow a field per variant speculatively ahead of a caller that needs it.
type Event struct {
	Type EventType

	// Text is populated for EventTypeText, EventTypeUserMessage, and
	// EventTypeThinking -- the three event types that are just "a chunk of
	// text from some role", differing only in Type.
	Text string

	// StopReason is populated for EventTypeDone: ACP's Prompt stop reason,
	// or Claude Code's ResultMessage.StopReason.
	StopReason string

	// Raw is the backend-native value this Event was translated from: an
	// acp.SessionUpdate, or a claudecode.Message (claudecode.AssistantMessage
	// for EventTypeText) / claudecode.ResultMessage (for EventTypeDone).
	// Nil for ACP's EventTypeDone, since ACP's turn-ending signal is just
	// the stop reason string already captured in StopReason. Always nil for
	// the permission event types, which have no single backend-native value
	// (their PermissionOptions are already the provider-agnostic shape).
	Raw any

	// PermissionRequestID identifies one pending permission request,
	// populated for both EventTypePermissionRequest and
	// EventTypePermissionResolved so a resolution can be correlated with
	// the request it answers.
	PermissionRequestID string

	// PermissionSummary describes what's being requested, populated for
	// EventTypePermissionRequest.
	PermissionSummary string

	// PermissionOptions are the choices offered, populated for
	// EventTypePermissionRequest.
	PermissionOptions []PermissionOption

	// PermissionDetail describes what the requested edit/execute will do,
	// populated for EventTypePermissionRequest when the provider supplies
	// one (ACP only today); nil otherwise.
	PermissionDetail *PermissionDetail

	// PermissionOptionID is the option that was chosen, populated for
	// EventTypePermissionResolved.
	PermissionOptionID string

	// PermissionResolution says *how* PermissionOptionID was decided,
	// populated for EventTypePermissionResolved -- see PermissionResolution's
	// doc comment. This is what lets a run's event/timeline (and run.logs)
	// distinguish an auto-resolution (policy match, or a timeout) from an
	// actual human clicking a button, per
	// (removed 2026-12-09, see git history) Item 2.
	PermissionResolution PermissionResolution

	// PermissionRuleID is the policy rule or floor id behind a
	// policy_allow/policy_deny PermissionResolution (ADR-0047 §2),
	// populated for EventTypePermissionResolved: the timeline renders the
	// rule's why next to the badge, and the audit links back to it. A saved
	// grant reuses it ("grant:<id>" for a use, "grant-saved:<id>" on the human
	// answer that saved one); empty for every other resolution.
	PermissionRuleID string

	// PermissionActor identifies who answered a permission request when
	// optional users and roles are enabled (e.g. "user:alice"; Issue #1299).
	// Empty when roles are off or for non-user resolutions.
	PermissionActor string

	// Question is populated for EventTypeQuestionRequest and
	// EventTypeQuestionResolved (ADR-0055).
	Question *QuestionEvent

	// Steer is populated for EventTypeUserSteer (ADR-0021 amendment).
	Steer *SteerEvent

	// ToolCallID identifies one tool call, populated for EventTypeToolCall.
	// Correlates a "running" event with the later "success"/"failure"
	// event for the same call -- see EventTypeToolCall's doc comment.
	ToolCallID string

	// ToolName is populated for EventTypeToolCall: the wire tool name for
	// Claude Code (e.g. "Bash", "Read", "Edit") or Codex, or ACP's ToolKind
	// string (e.g. "execute", "read") when the update carries one -- ACP
	// has no separate tool-name field, so ToolKind is the closest analog.
	// May be empty on a later ACP tool_call_update that only changes
	// status/result and doesn't repeat it.
	ToolName string

	// ToolTitle is an optional human-readable summary, populated for
	// EventTypeToolCall from ACP's ToolCallUpdate.Title. Always empty for
	// Claude Code, which has no equivalent field -- a UI falls back to
	// deriving a summary from ToolName/ToolInput itself.
	ToolTitle string

	// ToolStatus is one of ToolStatusRunning/ToolStatusSuccess/
	// ToolStatusFailure, populated for EventTypeToolCall.
	ToolStatus string

	// ToolInput is the tool call's raw arguments, populated for
	// EventTypeToolCall in the producing provider's own shape (Claude
	// Code's ToolUseBlock.Input marshaled back to JSON, or ACP's
	// rawInput) -- deliberately not normalized further; see Event's own
	// doc comment for why speculative per-provider field-chasing is
	// avoided here.
	ToolInput json.RawMessage

	// ToolResult is the tool call's raw output, populated for
	// EventTypeToolCall once ToolStatus leaves ToolStatusRunning: Claude
	// Code's ToolResultBlock.Content, or ACP's tool-call Content array.
	// Its shape carries the failure detail when ToolStatus is
	// ToolStatusFailure (there is no separate error-message field) --
	// same "provider-native, not normalized" reasoning as ToolInput.
	ToolResult json.RawMessage

	// RawKind is populated for EventTypeRaw: the original ACP
	// sessionUpdate discriminator value the normalizer didn't recognize
	// (e.g. "plan"). See (removed 2026-12-09, see git history)
	RawKind string

	// RawPayload is populated for EventTypeRaw: the original update's
	// full wire JSON (acp.SessionUpdate.Raw), forwarded unparsed since
	// there is no typed shape for a kind this package doesn't recognize.
	RawPayload json.RawMessage

	// Initial is set only on the EventTypePermissionModeChanged that
	// reports the mode a run started in.
	Initial bool

	// Usage is populated for EventTypeUsage.
	Usage *Usage

	// McpServers is populated for EventTypeMcpServers: every configured
	// server that applied to this run's workspace, in row order, with its
	// status (and reason, when not active). See McpServerState.
	McpServers []McpServerState

	// RateLimit is set for EventTypeRateLimit only; ResetsAt zero = unknown.
	RateLimit *RateLimitSignal

	// EffortUnconfirmed is set only on EventTypeEffort when system/init
	// carried no applied effort (#1061 D6). Text is then the requested level.
	EffortUnconfirmed bool
}

// PermissionResolution categorizes how an EventTypePermissionResolved
// event's PermissionOptionID was decided.
type PermissionResolution string

const (
	// PermissionResolvedByHuman is a real person answering via
	// run.respondPermission (internal/runs.Registry.RespondPermission)
	// before any auto-resolution fired.
	PermissionResolvedByHuman PermissionResolution = "human"
	PermissionResolvedByAgent PermissionResolution = "agent"

	// PermissionResolvedByAutoSafe is legacy (ADR-0019): smind's removed
	// auto-safe shell allowlist auto-allowing a request. No new event ever
	// carries it; it's kept only so history recorded before the removal
	// still decodes and renders.
	PermissionResolvedByAutoSafe PermissionResolution = "auto_safe"

	// PermissionResolvedByAutoAccept is an ACP run's AutoAccept setting
	// (PermissionSettings.AutoAccept, Paseo's auto_accept toggle)
	// approving the request -- no human was asked, because the human chose
	// that for this run.
	PermissionResolvedByAutoAccept PermissionResolution = "auto_accept"

	// PermissionResolvedByTimeout is the request having gone unanswered
	// long enough (see internal/runs's permission-timeout constant) that it
	// was auto-resolved to a deny option instead of blocking the run
	// forever -- never an allow, regardless of permission mode.
	PermissionResolvedByTimeout PermissionResolution = "timeout"

	// PermissionResolvedByProviderCancellation is the provider's own
	// per-request context being cancelled out from under the decider
	// before either a human or the timeout resolved it -- notably,
	// claude-native's real `claude` CLI subprocess has its own internal,
	// much-shorter-than-5-minutes auto-deny fallback for an unanswered
	// permission dialog, independent of and invisible to smind's own
	// timeout, and cancels this per-request ctx when it fires. No option
	// was actually chosen here (PermissionOptionID is empty); this
	// resolution exists so the timeline can tell "the request vanished
	// out from under us" apart from a real answer, an auto-accept, or
	// smind's own timeout. See
	// (removed 2026-12-09, see git history)
	PermissionResolvedByProviderCancellation PermissionResolution = "provider_cancellation"

	// PermissionResolvedByPolicyAllow is the permission policy engine
	// (ADR-0047 §2) allowing the request off a rule a human authored in
	// $SMIND_HOME/steward/policy.yaml: no human was asked, because the
	// human's standing decision already answered. PermissionRuleID carries
	// which rule.
	PermissionResolvedByPolicyAllow PermissionResolution = "policy_allow"

	// PermissionResolvedByPolicyDeny is the engine (or its compiled-in
	// floor) denying the request: no human was asked, because a rule or a
	// floor id a human cannot override already answered. PermissionRuleID
	// carries the rule or floor id.
	PermissionResolvedByPolicyDeny PermissionResolution = "policy_deny"

	// PermissionResolvedByGrant is a saved grant (a human's earlier "allow
	// always in this project" for this exact command) allowing the request:
	// no human was asked. PermissionRuleID carries "grant:<id>".
	PermissionResolvedByGrant PermissionResolution = "grant"

	// PermissionResolvedBySteward is the Steward seat answering an ask in
	// Steward Mode (#1334): the effects stayed inside the task worktree, the
	// Human was not asked, and the decision is in the policy audit and the
	// Inbox digest, where the Human can override it. PermissionRuleID is
	// "steward-allow" or "steward-deny".
	PermissionResolvedBySteward PermissionResolution = "steward"
)
