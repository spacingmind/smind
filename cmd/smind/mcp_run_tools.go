package main

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/spacingmind/smind/internal/crash"
	"github.com/spacingmind/smind/internal/runhealth"
	"github.com/spacingmind/smind/internal/runs/failure"
	"github.com/spacingmind/smind/internal/wsclient"
)

// The three run-reading tools of ADR-0017's tool set. All of them share
// run.logs under the hood, exactly like their CLI counterparts
// (`task logs`/`task permissions`, cmd/smind/task.go), because run.logs is
// the daemon's single non-blocking source of both a run's transcript and
// its permission history -- there is no separate "pending permissions"
// RPC to wrap.

// registerMCPRunTools adds the run-reading tools, task_wait, and task_stop
// to the catalog.
func registerMCPRunTools(srv *mcp.Server, client *wsclient.Client) {
	mcp.AddTool(srv, &mcp.Tool{Name: "task_status", Annotations: readOnlyTool, Description: "Non-blocking run snapshot (last ~20 events + pending permission/question). Keys: runId, status, stopReason, stopNote, disposition, err, failureKind, window, resetAt, action, failureNote, baseSha, headSha, dirty, events, pendingPermission, pendingQuestion, host/globalId/costUsd/statusUnknown/note (host reads)."}, mcpTaskStatus(client))
	mcp.AddTool(srv, &mcp.Tool{Name: "task_logs", Annotations: readOnlyTool, Description: "Read a run's transcript (bounded tail + final/handoff by default; filter with tail/kinds/sinceSeq/maxChars/finalOnly). Keys: runId, status, stopReason, stopNote, disposition, err, failureKind, action, failureNote, events, host/nextCursor/hasMore."}, mcpTaskLogs(client))
	mcp.AddTool(srv, &mcp.Tool{Name: "task_permissions", Annotations: readOnlyTool, Description: "List still-pending permission requests (read-only). Keys: runId, pending[{requestId,summary,options,detail}], expired[{requestId,summary,expiredAt}]."}, mcpTaskPermissions(client))
	mcp.AddTool(srv, &mcp.Tool{Name: "task_wait", Annotations: readOnlyTool, Description: "Block until runId, runIds (2-16), or childrenOf reaches a wait-worthy state or timeout (default 120s; host max 25s, runId required). Keys: runId, status, state, stopReason, stopNote, disposition, err, failureKind, action, pendingPermissions, pendingQuestions, timedOut, message, sideEffects, host/nextCursor/events."}, mcpTaskWait(client))
	mcp.AddTool(srv, &mcp.Tool{Name: "run_health", Annotations: readOnlyTool, Description: "Running runs in your own tree (read-only): age, idle, rate-limit retries, verdicts RATE-LIMIT|STALE|OVERDUE."}, mcpRunHealth(client))
	mcp.AddTool(srv, &mcp.Tool{
		Name:        "inbox_list",
		Description: "Human inbox items (kinds?, states?, limit?; read-only).",
		InputSchema: map[string]any{"type": "object"},
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true},
	}, mcpInboxList(client))
	mcp.AddTool(srv, &mcp.Tool{
		Name:        "inbox_count",
		Description: "Human inbox counts (read-only).",
		InputSchema: map[string]any{"type": "object"},
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true},
	}, mcpInboxCount(client))
	mcp.AddTool(srv, &mcp.Tool{Name: "task_stop", Description: "Stop a running run. With host (and the remote taskId) it stops a run on a peer host."}, mcpTaskStop(client))
	mcp.AddTool(srv, &mcp.Tool{Name: "line_stop_pull", Description: "Pull line stop (reason, haltRuns).", InputSchema: map[string]any{"type": "object"}}, mcpLineStopPull(client))
	mcp.AddTool(srv, &mcp.Tool{Name: "line_stop_status", Annotations: readOnlyTool, Description: "Line stop status.", InputSchema: map[string]any{"type": "object"}}, mcpLineStopStatus(client))
}

// runIDInput is the shared argument shape of the run-reading tools.
type runIDInput struct {
	RunID string `json:"runId" jsonschema:"run id (from task_send)"`
}

// mcpRunLogs performs one run.logs call with the given tail (0 = full
// history), decoding into the CLI's own runLogsResult mirror -- shared by
// all three tools rather than re-decoded per tool.
func mcpRunLogs(ctx context.Context, client *wsclient.Client, tool string, runID string, tail int) (runLogsResult, error) {
	var result runLogsResult
	err := callWS(ctx, client, tool, "run.logs", map[string]any{"runId": runID, "tail": tail}, &result)
	if err == nil && result.Status == "interrupted" && result.SideEffects == "" {
		// run.logs does not carry the interrupted run's side-effects
		// classification; run.list's row does.
		if row, ok := fetchRunRowWith(ctx, client, runID); ok {
			result.SideEffects = row.SideEffects
		}
	}
	return result, err
}

// mcpStatusTail is how many trailing transcript entries task_status
// returns -- a snapshot, not the full history (that's task_logs).
const mcpStatusTail = 20

// mcpRunEvent is runLogEvent flattened for MCP output. The tool-call
// input/result and raw payload are arbitrary JSON, so they are declared
// `any`: the SDK infers an array schema for json.RawMessage ([]byte) and
// would reject the object-shaped values at output validation.
type mcpRunEvent struct {
	Type       string                   `json:"type"`
	Text       string                   `json:"text,omitempty"`
	StopReason string                   `json:"stopReason,omitempty"`
	RequestID  string                   `json:"requestId,omitempty"`
	Summary    string                   `json:"summary,omitempty"`
	Options    []permissionOptionParams `json:"options,omitempty"`
	OptionID   string                   `json:"optionId,omitempty"`
	Reason     string                   `json:"reason,omitempty"`
	ToolCallID string                   `json:"toolCallId,omitempty"`
	ToolName   string                   `json:"toolName,omitempty"`
	Title      string                   `json:"title,omitempty"`
	Status     string                   `json:"status,omitempty"`
	Input      any                      `json:"input,omitempty"`
	Result     any                      `json:"result,omitempty"`
	Kind       string                   `json:"kind,omitempty"`
	Payload    any                      `json:"payload,omitempty"`
	Detail     *permissionDetail        `json:"detail,omitempty"`
}

// rawJSONAny decodes raw into a generic value (nil when empty or invalid).
func rawJSONAny(raw json.RawMessage) any {
	if len(raw) == 0 {
		return nil
	}
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		return nil
	}
	return v
}

// toMCPRunEvents converts run.logs events to their MCP shape; never nil.
func toMCPRunEvents(events []runLogEvent) []mcpRunEvent {
	out := make([]mcpRunEvent, 0, len(events))
	for _, e := range events {
		out = append(out, mcpRunEvent{
			Type: e.Type, Text: e.Text, StopReason: e.StopReason, RequestID: e.RequestID,
			Summary: e.Summary, Options: e.Options, OptionID: e.OptionID, Reason: e.Reason,
			ToolCallID: e.ToolCallID, ToolName: e.ToolName, Title: e.Title, Status: e.Status,
			Input: rawJSONAny(e.Input), Result: rawJSONAny(e.Result),
			Kind: e.Kind, Payload: rawJSONAny(e.Payload), Detail: e.Detail,
		})
	}
	return out
}

// taskStatusOutput is task_status's structured output.
type taskStatusOutput struct {
	RunID             string                `json:"runId"`
	Status            string                `json:"status"`
	StopReason        string                `json:"stopReason,omitempty"`
	StopNote          string                `json:"stopNote,omitempty"`
	Disposition       string                `json:"disposition,omitempty" jsonschema:"\"needs-continue\" when cut off at cap (not finished); else absent"`
	Err               string                `json:"err,omitempty"`
	FailureKind       string                `json:"failureKind,omitempty" jsonschema:"typed failure kind (e.g. rate_limited); see instructions"`
	Window            string                `json:"window,omitempty" jsonschema:"rate-limit window (e.g. 5h/weekly) when known"`
	ResetAt           string                `json:"resetAt,omitempty" jsonschema:"quota reset time RFC3339 UTC when known"`
	ResetInferred     bool                  `json:"resetInferred,omitempty" jsonschema:"true when resetAt is approximate"`
	Action            *failure.Action       `json:"action,omitempty" jsonschema:"next-step action {kind,target,label}; see instructions"`
	FailureNote       string                `json:"failureNote,omitempty" jsonschema:"one-line failure note (class/next step/what not to do)"`
	BaseSHA           string                `json:"baseSha,omitempty" jsonschema:"full commit SHA of the run's worktree when it started; omitted when unknown"`
	HeadSHA           string                `json:"headSha,omitempty" jsonschema:"full commit SHA of the run's worktree at its latest capture; omitted when unknown"`
	Dirty             *bool                 `json:"dirty,omitempty" jsonschema:"whether the run's worktree had uncommitted changes at its latest capture; omitted when unknown"`
	FallbackProfileID int64                 `json:"fallbackProfileId,omitempty" jsonschema:"fallback profile id for rate_limited (use on a NEW chat)"`
	Events            []mcpRunEvent         `json:"events"`
	PendingPermission *pendingPermissionOut `json:"pendingPermission,omitempty"`
	// PendingQuestion is the first still-pending agent question, the
	// task_status twin of task_wait's waiting_question.
	PendingQuestion *pendingQuestionOut `json:"pendingQuestion,omitempty"`
	Host            string              `json:"host,omitempty" jsonschema:"set for a host read: the peer host's alias"`
	GlobalID        string              `json:"globalId,omitempty" jsonschema:"<alias>:<taskId> (host reads)"`
	CostUSD         *float64            `json:"costUsd,omitempty" jsonschema:"set for a host read: the run's cost in USD when the peer reports one"`
	StatusUnknown   bool                `json:"statusUnknown,omitempty" jsonschema:"true when host could not observe run (NOT finished)"`
	Note            string              `json:"note,omitempty" jsonschema:"status_unknown guidance"`
}

// taskStatusInput is task_status's argument shape: runId, plus the optional
// host-read fields.
type taskStatusInput struct {
	RunID  string `json:"runId" jsonschema:"run id (from task_send)"`
	Host   any    `json:"host,omitempty" jsonschema:"optional peer host alias/id or {labels,any} selector (hop limit 1); see instructions. Omit for local."`
	TaskID int64  `json:"taskId,omitempty" jsonschema:"only with host: the peer's task id (the run id may be omitted to read the task's latest run)"`
}

// mcpTaskStatus wraps run.logs as a non-blocking snapshot: status, the
// last few transcript entries, and any still-pending permission request.
// For an orchestrator that wants to poll cheaply rather than block (the
// blocking shape, task_wait, is a later step of the plan).
func mcpTaskStatus(client *wsclient.Client) mcp.ToolHandlerFor[taskStatusInput, taskStatusOutput] {
	return func(ctx context.Context, _ *mcp.CallToolRequest, in taskStatusInput) (*mcp.CallToolResult, taskStatusOutput, error) {
		if mcpHostSet(in.Host) {
			out, err := remoteTaskStatus(ctx, client, in)
			return nil, out, err
		}
		result, err := mcpRunLogs(ctx, client, "task_status", in.RunID, 0)
		if err != nil {
			return nil, taskStatusOutput{}, err
		}
		return nil, buildTaskStatusOutput(result), nil
	}
}

// buildTaskStatusOutput derives task_status's output from one run.logs
// snapshot: status, the stop note, the trailing events and the first
// still-pending permission.
func buildTaskStatusOutput(result runLogsResult) taskStatusOutput {
	out := taskStatusOutput{
		RunID:         result.RunID,
		Status:        result.Status,
		StopReason:    result.StopReason,
		StopNote:      stopNote(result.StopReason),
		Disposition:   result.Disposition,
		Err:           result.Err,
		FailureKind:   result.FailureKind,
		Window:        result.Window,
		ResetAt:       result.ResetAt,
		ResetInferred: result.ResetInferred, Action: result.Action, FailureNote: failureNote(result),
		BaseSHA: result.BaseSHA,
		HeadSHA: result.HeadSHA,
		Dirty:   result.Dirty,

		FallbackProfileID: result.FallbackProfileID,
	}
	events := result.Events
	if len(events) > mcpStatusTail {
		events = events[len(events)-mcpStatusTail:]
	}
	out.Events = toMCPRunEvents(events)
	if pending := pendingPermissionsFrom(result); len(pending) > 0 {
		out.PendingPermission = &pending[0]
	}
	if pendingQ := pendingQuestionsFrom(result); len(pendingQ) > 0 {
		out.PendingQuestion = &pendingQ[0]
	}
	return out
}

// taskLogsInput is task_logs's argument shape (wrapping run.logs).
type taskLogsInput struct {
	RunID     string   `json:"runId" jsonschema:"id of the run whose transcript to read"`
	Tail      int      `json:"tail,omitempty" jsonschema:"last N events (default 60 when unfiltered)"`
	Kinds     []string `json:"kinds,omitempty" jsonschema:"filter: final,tool,permission,question,text,user,thinking,raw or type names"`
	SinceSeq  int      `json:"sinceSeq,omitempty" jsonschema:"skip first N events before filtering"`
	MaxChars  int      `json:"maxChars,omitempty" jsonschema:"cap returned chars (default 16000; 0=no cap)"`
	FinalOnly bool     `json:"finalOnly,omitempty" jsonschema:"only final reply + handoff block"`
	Host      any      `json:"host,omitempty" jsonschema:"optional peer host alias/id or {labels,any} selector (hop limit 1); see instructions. Omit for local."`
	// TaskID and Cursor apply to host reads only.
	TaskID int64 `json:"taskId,omitempty" jsonschema:"REQUIRED with host: the peer's task id (the peer lists activity per task)"`
	Cursor int64 `json:"cursor,omitempty" jsonschema:"only with host: continue the peer's activity from this cursor"`
}

// taskLogsOutput is task_logs's structured output: the run's current
// status plus its full (or tailed) transcript. events is empty rather
// than null for an eventless run.
type taskLogsOutput struct {
	RunID      string `json:"runId"`
	Status     string `json:"status"`
	StopReason string `json:"stopReason,omitempty"`
	StopNote   string `json:"stopNote,omitempty"`
	// Disposition is "needs-continue" for a run cut off at a cap; see taskStatusOutput.
	Disposition   string          `json:"disposition,omitempty"`
	Err           string          `json:"err,omitempty"`
	FailureKind   string          `json:"failureKind,omitempty" jsonschema:"typed failure kind (e.g. rate_limited); see instructions"`
	Window        string          `json:"window,omitempty" jsonschema:"rate-limit window (e.g. 5h/weekly) when known"`
	ResetAt       string          `json:"resetAt,omitempty" jsonschema:"quota reset time RFC3339 UTC when known"`
	ResetInferred bool            `json:"resetInferred,omitempty" jsonschema:"true when resetAt is approximate"`
	Action        *failure.Action `json:"action,omitempty" jsonschema:"next-step action {kind,target,label}; see instructions"`
	FailureNote   string          `json:"failureNote,omitempty" jsonschema:"one-line failure note (class/next step/what not to do)"`
	Events        []mcpRunEvent   `json:"events"`
	// Host, NextCursor and HasMore are set for a host read only.
	Host       string `json:"host,omitempty"`
	NextCursor int64  `json:"nextCursor,omitempty"`
	HasMore    bool   `json:"hasMore,omitempty"`
	// HistorySource, SkeletonReason and OwnedByHost are set on a host read
	// whose owner stores the run only as a summary: the full history is on
	// OwnedByHost (this daemon's registry alias) and is rebuilt only there.
	HistorySource  string `json:"historySource,omitempty"`
	SkeletonReason string `json:"skeletonReason,omitempty"`
	OwnedByHost    string `json:"ownedByHost,omitempty"`
}

const (
	defaultTaskLogsTail     = 60
	defaultTaskLogsMaxChars = 16000
)

func taskLogsKindMatch(kind string, kinds []string) bool {
	if len(kinds) == 0 {
		return true
	}
	for _, k := range kinds {
		switch k {
		case "final":
			if kind == "text" || kind == "done" {
				return true
			}
		case "tool":
			if kind == "tool_call" {
				return true
			}
		case "permission":
			if kind == "permission_request" || kind == "permission_resolved" {
				return true
			}
		case "question":
			if kind == "question_request" || kind == "question_resolved" {
				return true
			}
		default:
			if kind == k {
				return true
			}
		}
	}
	return false
}

func eventTextSize(e mcpRunEvent) int {
	n := len(e.Text) + len(e.Summary) + len(e.Title) + len(e.ToolName) + len(e.Reason) + len(e.StopReason)
	if e.Input != nil {
		if b, err := json.Marshal(e.Input); err == nil {
			n += len(b)
		}
	}
	if e.Result != nil {
		if b, err := json.Marshal(e.Result); err == nil {
			n += len(b)
		}
	}
	if e.Payload != nil {
		if b, err := json.Marshal(e.Payload); err == nil {
			n += len(b)
		}
	}
	return n
}

func truncateString(s string, max int) string {
	if max <= 0 || len(s) <= max {
		return s
	}
	if max <= 3 {
		return s[:max]
	}
	return s[:max-3] + "..."
}

func capEventText(e mcpRunEvent, budget int) (mcpRunEvent, int) {
	// Budget is applied to the largest text-bearing fields; keep structure.
	if budget <= 0 {
		return e, 0
	}
	for _, p := range []*string{&e.Text, &e.Summary} {
		if len(*p) > budget {
			*p = truncateString(*p, budget)
			return e, 0
		}
		budget -= len(*p)
	}
	// For input/result/payload, cap by re-marshaling when oversized.
	for _, field := range []*any{&e.Input, &e.Result, &e.Payload} {
		if *field == nil {
			continue
		}
		b, err := json.Marshal(*field)
		if err != nil || len(b) <= budget {
			if err == nil {
				budget -= len(b)
			}
			continue
		}
		s := truncateString(string(b), budget)
		*field = s
		budget = 0
	}
	return e, budget
}

func looksLikeHandoffBlock(text string) bool {
	// Peer handoff protocol: final message starts with one fenced json block
	// containing "status". Be tolerant of leading whitespace.
	s := strings.TrimSpace(text)
	if !strings.HasPrefix(s, "```json") && !strings.HasPrefix(s, "```") {
		// also accept if block appears anywhere
		if !strings.Contains(text, "```json") {
			return false
		}
	}
	return strings.Contains(text, `"status"`) && (strings.Contains(text, `"done"`) || strings.Contains(text, `"blocked"`) || strings.Contains(text, `"failed"`))
}

func isFinalTextEvent(e mcpRunEvent) bool {
	return e.Type == "text" && strings.TrimSpace(e.Text) != ""
}

func selectFinalAndHandoff(events []mcpRunEvent) []mcpRunEvent {
	var final *mcpRunEvent
	var handoff *mcpRunEvent
	for i := range events {
		e := events[i]
		if isFinalTextEvent(e) {
			cp := e
			final = &cp
		}
		if (e.Type == "text" || e.Type == "user_message" || e.Type == "session_note") && looksLikeHandoffBlock(e.Text) {
			cp := e
			handoff = &cp
		}
	}
	var out []mcpRunEvent
	seen := map[*mcpRunEvent]bool{}
	// Preserve order: if handoff appears before final in source, emit in source order.
	// Simpler: emit by scanning again.
	if final == nil && handoff == nil {
		// fallback: last non-empty text-ish event
		for i := len(events) - 1; i >= 0; i-- {
			if strings.TrimSpace(events[i].Text) != "" || events[i].Summary != "" {
				return []mcpRunEvent{events[i]}
			}
		}
		return []mcpRunEvent{}
	}
	for i := range events {
		e := events[i]
		if handoff != nil && e.Type == handoff.Type && e.Text == handoff.Text && e.Summary == handoff.Summary && !seen[handoff] {
			out = append(out, e)
			seen[handoff] = true
			continue
		}
		if final != nil && e.Type == final.Type && e.Text == final.Text && e.Summary == final.Summary && !seen[final] {
			out = append(out, e)
			seen[final] = true
			continue
		}
	}
	_ = seen
	// If somehow dedupe logic missed (shouldn't), ensure both present.
	if handoff != nil && !containsEvent(out, *handoff) {
		out = append(out, *handoff)
	}
	if final != nil && !containsEvent(out, *final) {
		out = append(out, *final)
	}
	return out
}

func containsEvent(events []mcpRunEvent, want mcpRunEvent) bool {
	for _, e := range events {
		if e.Type == want.Type && e.Text == want.Text && e.Summary == want.Summary && e.ToolCallID == want.ToolCallID {
			return true
		}
	}
	return false
}

// joinTextChunks merges neighbouring text events. A reply arrives in pieces and
// is stored whole only a moment after the run ends.
func joinTextChunks(events []mcpRunEvent) []mcpRunEvent {
	out := make([]mcpRunEvent, 0, len(events))
	for _, e := range events {
		if n := len(out); n > 0 && e.Type == "text" && out[n-1].Type == "text" {
			out[n-1].Text += e.Text
			continue
		}
		out = append(out, e)
	}
	return out
}

func shapeTaskLogEvents(events []mcpRunEvent, in taskLogsInput) []mcpRunEvent {
	// sinceSeq: skip first N
	if in.SinceSeq > 0 {
		if in.SinceSeq >= len(events) {
			events = []mcpRunEvent{}
		} else {
			events = events[in.SinceSeq:]
		}
	}
	events = joinTextChunks(events)

	// filter kinds
	if len(in.Kinds) > 0 {
		filtered := make([]mcpRunEvent, 0, len(events))
		for _, e := range events {
			if taskLogsKindMatch(e.Type, in.Kinds) {
				filtered = append(filtered, e)
			}
		}
		events = filtered
	}

	if in.FinalOnly {
		events = selectFinalAndHandoff(events)
	} else {
		// default bounding: when caller didn't ask for explicit tail/kinds/sinceSeq/finalOnly
		// apply a default tail. If tail was explicitly given, honor it.
		tail := in.Tail
		if tail <= 0 && len(in.Kinds) == 0 && in.SinceSeq == 0 {
			tail = defaultTaskLogsTail
		}
		if tail > 0 && len(events) > tail {
			kept := append([]mcpRunEvent(nil), events[len(events)-tail:]...)
			// ensure final reply and handoff block are present in default mode
			if in.Tail <= 0 && len(in.Kinds) == 0 && in.SinceSeq == 0 {
				for _, e := range selectFinalAndHandoff(events) {
					if !containsEvent(kept, e) {
						kept = append(kept, e)
					}
				}
			}
			events = kept
		}
	}

	maxChars := in.MaxChars
	if maxChars == 0 && !in.hasExplicitMaxChars() {
		maxChars = defaultTaskLogsMaxChars
	}
	if maxChars > 0 {
		// Apply from end (keep most recent/final).
		// Simple approach: accumulate from end, then keep that suffix.
		total := 0
		start := len(events)
		for i := len(events) - 1; i >= 0; i-- {
			n := eventTextSize(events[i])
			if total+n > maxChars && start != len(events) {
				// stop, but always keep at least the last event
				break
			}
			total += n
			start = i
			if total >= maxChars {
				break
			}
		}
		if start > 0 && start < len(events) {
			events = events[start:]
		}
		// If still too big (single huge event), truncate its text fields.
		if len(events) == 1 && eventTextSize(events[0]) > maxChars {
			events[0], _ = capEventText(events[0], maxChars)
		}
	}
	if events == nil {
		events = []mcpRunEvent{}
	}
	return events
}

func (in taskLogsInput) hasExplicitMaxChars() bool {
	// We can't distinguish "omitted" from "0" with plain int; treat 0 as default.
	// A negative value means "no cap".
	return in.MaxChars != 0
}

// mcpTaskLogs wraps run.logs: transcript plus the run's current status.
// Default is a bounded tail plus the final reply and any handoff block (not
// the whole transcript). New shaping params (kinds/sinceSeq/maxChars/finalOnly)
// are applied client-side over the full log; tail remains supported.
func mcpTaskLogs(client *wsclient.Client) mcp.ToolHandlerFor[taskLogsInput, taskLogsOutput] {
	return func(ctx context.Context, _ *mcp.CallToolRequest, in taskLogsInput) (*mcp.CallToolResult, taskLogsOutput, error) {
		if mcpHostSet(in.Host) {
			out, err := remoteTaskLogs(ctx, client, in)
			return nil, out, err
		}
		// Fetch full history when we need to shape client-side; otherwise
		// keep the old server-side tail fast path.
		fetchTail := in.Tail
		needsFull := in.FinalOnly || len(in.Kinds) > 0 || in.SinceSeq > 0 || in.MaxChars != 0 || in.Tail <= 0
		if needsFull {
			fetchTail = 0
		}
		result, err := mcpRunLogs(ctx, client, "task_logs", in.RunID, fetchTail)
		if err != nil {
			return nil, taskLogsOutput{}, err
		}
		if result.Events == nil {
			result.Events = []runLogEvent{}
		}
		events := toMCPRunEvents(result.Events)
		events = shapeTaskLogEvents(events, in)
		return nil, taskLogsOutput{
			RunID: result.RunID, Status: result.Status,
			StopReason: result.StopReason, StopNote: stopNote(result.StopReason), Disposition: result.Disposition, Err: result.Err,
			FailureKind: result.FailureKind, Window: result.Window, ResetAt: result.ResetAt, ResetInferred: result.ResetInferred, Action: result.Action, FailureNote: failureNote(result), Events: events,
		}, nil
	}
}

// pendingPermissionOut is one still-unresolved permission request, the
// MCP shape of the pendingPermission cmdTaskPermissions derives today.
type pendingPermissionOut struct {
	RequestID string                   `json:"requestId"`
	Summary   string                   `json:"summary"`
	Options   []permissionOptionParams `json:"options"`
	// Detail says what a write/edit/execute will do (ACP only), omitted when
	// the provider supplied none.
	Detail *permissionDetail `json:"detail,omitempty"`
}

// pendingPermissionsFrom derives the still-pending permission requests
// from a run.logs result -- every permission_request whose requestId never
// shows up on a later permission_resolved entry -- the same read-through
// logic fetchPendingPermissions (cmd/smind/task.go) implements for the
// CLI. Read-only by construction: nothing here can resolve a request.
func pendingPermissionsFrom(result runLogsResult) []pendingPermissionOut {
	// A finished run has nothing left to approve: a request left unresolved
	// by a stop or crash must not make a driver wait on a dead run.
	if isTerminalRunStatus(result.Status) {
		return nil
	}
	resolved := map[string]bool{}
	for _, e := range result.Events {
		if e.Type == "permission_resolved" {
			resolved[e.RequestID] = true
		}
	}
	var pending []pendingPermissionOut
	for _, e := range result.Events {
		if e.Type == "permission_request" && !resolved[e.RequestID] {
			pending = append(pending, pendingPermissionOut{
				RequestID: e.RequestID, Summary: e.Summary, Options: e.Options, Detail: e.Detail,
			})
		}
	}
	return pending
}

// pendingQuestionOut is one still-pending agent question (ADR-0055): the
// request id plus the question texts, capped, for the orchestrator to
// relay to the human. Read-only: a human answers via `smind task answer`
// or the web UI -- there is no tool that answers.
type pendingQuestionOut struct {
	RequestID string   `json:"requestId"`
	Questions []string `json:"questions"`
}

// pendingQuestionsFrom derives the still-pending question requests from a
// run.logs result -- every question_request whose requestId never shows up
// on a later question_resolved entry -- mirroring pendingPermissionsFrom.
func pendingQuestionsFrom(result runLogsResult) []pendingQuestionOut {
	// A finished run has nothing left to answer: a question left unresolved
	// by a stop or crash must not make a driver wait on a dead run.
	if isTerminalRunStatus(result.Status) {
		return nil
	}
	resolved := map[string]bool{}
	for _, e := range result.Events {
		if e.Type == "question_resolved" {
			resolved[e.RequestID] = true
		}
	}
	var pending []pendingQuestionOut
	for _, e := range result.Events {
		if e.Type != "question_request" || resolved[e.RequestID] {
			continue
		}
		var texts []string
		if e.Question != nil {
			for _, q := range e.Question.Questions {
				texts = append(texts, capRunes(q.Text, 200))
			}
		}
		pending = append(pending, pendingQuestionOut{RequestID: e.RequestID, Questions: texts})
	}
	return pending
}

// capRunes cuts s to at most max runes, marking a cut with an ellipsis.
func capRunes(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max-1]) + "…"
}

// mcpTaskPermissions wraps the same run.logs read the CLI's
// `task permissions` does: {runId} -> the run's still-pending permission
// requests. Deliberately read-only (ADR-0017 resolved decision 1): the
// orchestrator surfaces these to the human, who approves via
// `smind task approve` or the web UI -- there is no task_approve tool.
// taskPermissionsOutput is task_permissions's structured output: the
// run's still-pending permission requests, empty rather than null.
type taskPermissionsOutput struct {
	RunID   string                 `json:"runId"`
	Pending []pendingPermissionOut `json:"pending"`
	// Expired lists requests that expired unanswered (a timeout, never a
	// human denial), so a seat that keeps timing out is visible (#1206).
	Expired []expiredPermission `json:"expired"`
}

func mcpTaskPermissions(client *wsclient.Client) mcp.ToolHandlerFor[runIDInput, taskPermissionsOutput] {
	return func(ctx context.Context, _ *mcp.CallToolRequest, in runIDInput) (*mcp.CallToolResult, taskPermissionsOutput, error) {
		result, err := mcpRunLogs(ctx, client, "task_permissions", in.RunID, 0)
		if err != nil {
			return nil, taskPermissionsOutput{}, err
		}
		pending := pendingPermissionsFrom(result)
		if pending == nil {
			pending = []pendingPermissionOut{}
		}
		expired := expiredPermissionsFrom(result)
		if expired == nil {
			expired = []expiredPermission{}
		}
		return nil, taskPermissionsOutput{RunID: in.RunID, Pending: pending, Expired: expired}, nil
	}
}

// mcpWaitDefaultTimeout is task_wait's default timeout (ADR-0017 resolved
// decision 4): a timeout is not a failure, so this only bounds how long one
// tool call blocks -- the orchestrator is expected to re-issue task_wait
// with the same runId when it sees timedOut: true.
const mcpWaitDefaultTimeout = 120 * time.Second

// mcpWaitPollMin/Max bound the backoff task_wait polls run.logs with,
// instead of a new wsapi RPC or a busy loop (ADR-0017's "Surfacing
// long-running runs" section): fast enough at first to catch a quick
// permission request without materially overshooting a short timeout, capped
// well below any timeout a caller is likely to use.
const (
	mcpWaitPollMin = 50 * time.Millisecond
	mcpWaitPollMax = 500 * time.Millisecond
)

// isTerminalRunStatus reports whether status is one of run.logs's terminal
// statuses (internal/runs.StatusDone/StatusError/StatusStopped's wire
// values) -- the set task_wait blocks for, mirrored from printRunLogs's own
// switch over the same statuses.
func isTerminalRunStatus(status string) bool {
	switch status {
	case "done", "error", "stopped", "interrupted":
		return true
	default:
		return false
	}
}

// mcpWaitMaxRunIDs bounds task_wait's runIds (wait-any) list.
const mcpWaitMaxRunIDs = 16

// taskWaitInput is task_wait's argument shape: either runId (wait on one
// run), runIds (wait for the first of 2-16 runs), or childrenOf (wait for
// the first of a task's direct live children's running runs) -- never more
// than one of the three.
type taskWaitInput struct {
	RunID               string   `json:"runId,omitempty" jsonschema:"run id to wait on (or use runIds/childrenOf)"`
	ChildrenOf          int64    `json:"childrenOf,omitempty" jsonschema:"taskId whose direct live children's running runs to wait for (resolved via the task tree); use this instead of runId/runIds"`
	RunIDs              []string `json:"runIds,omitempty" jsonschema:"2-16 run ids (wait-any)"`
	IgnorePermissionIDs []string `json:"ignorePermissionIds,omitempty" jsonschema:"request ids already surfaced; wait continues past them"`
	TimeoutSeconds      int      `json:"timeoutSeconds,omitempty" jsonschema:"seconds before timedOut (default 120; host default/cap 25)"`
	Host                any      `json:"host,omitempty" jsonschema:"optional peer host alias/id or {labels,any} selector (hop limit 1); see instructions. Omit for local."`
	Cursor              int64    `json:"cursor,omitempty" jsonschema:"only with host: continue the remote run's events from this cursor (the nextCursor of the previous wait)"`
}

// taskWaitOutput is task_wait's structured output: the run's status once it
// stopped waiting, for one of three reasons -- terminal status reached,
// permission pending, or the timeout elapsed (timedOut). For wait-any,
// runId names the run that triggered the return (empty on timeout).
type taskWaitOutput struct {
	RunID             string                `json:"runId"`
	Status            string                `json:"status"`
	StopReason        string                `json:"stopReason,omitempty"`
	Err               string                `json:"err,omitempty"`
	FailureKind       string                `json:"failureKind,omitempty" jsonschema:"typed failure kind (e.g. rate_limited); see instructions"`
	Window            string                `json:"window,omitempty" jsonschema:"rate-limit window (e.g. 5h/weekly) when known"`
	ResetAt           string                `json:"resetAt,omitempty" jsonschema:"quota reset time RFC3339 UTC when known"`
	ResetInferred     bool                  `json:"resetInferred,omitempty" jsonschema:"true when resetAt is approximate"`
	Action            *failure.Action       `json:"action,omitempty" jsonschema:"next-step action {kind,target,label}; see instructions"`
	FailureNote       string                `json:"failureNote,omitempty" jsonschema:"one-line failure note (class/next step/what not to do)"`
	PendingPermission *pendingPermissionOut `json:"pendingPermission,omitempty"`
	TimedOut          bool                  `json:"timedOut"`
	StopNote          string                `json:"stopNote,omitempty"`
	SideEffects       string                `json:"sideEffects,omitempty" jsonschema:"for an interrupted run: some = it may have changed things (ran commands or used the browser), none = it did not; absent when unknown"`
	// Disposition is "needs-continue" when the run ended done at a turn,
	// token or budget cap: state is still "done" (no new status), but the
	// work is not finished. It is also set on an error run that is resumable
	// (cli_exited, or rate_limited past its reset, with a stored session).
	// Absent otherwise.
	Disposition string `json:"disposition,omitempty"`
	// State is the unambiguous summary of why task_wait returned:
	// waiting_permission | waiting_question | running | done | error |
	// stopped | interrupted | timed_out. Only done/error/stopped/interrupted
	// mean the run ended; interrupted (the daemon restarted) is NOT finished.
	State string `json:"state"`
	// PendingPermissions lists every pending request that ended the wait
	// (not ignored via ignorePermissionIds), in order; PendingPermission is
	// just the first.
	PendingPermissions []pendingPermissionOut `json:"pendingPermissions,omitempty"`
	// PendingQuestions lists every pending question that ended the wait
	// (not ignored via ignorePermissionIds), in order.
	PendingQuestions  []pendingQuestionOut `json:"pendingQuestions,omitempty"`
	Message           string               `json:"message,omitempty"`
	FallbackProfileID int64                `json:"fallbackProfileId,omitempty" jsonschema:"fallback profile id for rate_limited (use on a NEW chat)"`
	// Set for a host wait only; Events/NextCursor let the next wait resume.
	Host              string        `json:"host,omitempty"`
	NextCursor        int64         `json:"nextCursor,omitempty"`
	Done              bool          `json:"done,omitempty"`
	WaitingPermission bool          `json:"waitingPermission,omitempty"`
	Events            []mcpRunEvent `json:"events,omitempty"`
}

// buildTaskWaitOutput derives task_wait's output from one run.logs snapshot.
// ignore holds request ids the caller already surfaced (they do not count as
// waiting); timedOut marks the deadline having passed with the run going.
func buildTaskWaitOutput(result runLogsResult, ignore map[string]bool, timedOut bool) taskWaitOutput {
	out := taskWaitOutput{RunID: result.RunID, Status: result.Status, StopReason: result.StopReason, StopNote: stopNote(result.StopReason), SideEffects: result.SideEffects, Disposition: result.Disposition, Err: result.Err,
		FailureKind: result.FailureKind, Window: result.Window, ResetAt: result.ResetAt, ResetInferred: result.ResetInferred, Action: result.Action, FailureNote: failureNote(result), FallbackProfileID: result.FallbackProfileID}
	var fresh []pendingPermissionOut
	for _, p := range pendingPermissionsFrom(result) {
		if !ignore[p.RequestID] {
			fresh = append(fresh, p)
		}
	}
	if len(fresh) > 0 {
		out.PendingPermission = &fresh[0]
		out.PendingPermissions = fresh
		out.State = "waiting_permission"
		out.Message = "Run " + result.RunID + " is waiting for a permission decision: a human must approve or deny this via `smind task approve` / `smind task deny` or the sMind web UI. This is NOT completion; surface it to the human, then call task_wait again with the same runId (ignorePermissionIds listing the request ids you surfaced)."
		return out
	}
	var freshQuestions []pendingQuestionOut
	for _, q := range pendingQuestionsFrom(result) {
		if !ignore[q.RequestID] {
			freshQuestions = append(freshQuestions, q)
		}
	}
	if len(freshQuestions) > 0 {
		out.PendingQuestions = freshQuestions
		out.State = "waiting_question"
		out.Message = "Run " + result.RunID + " is waiting for a HUMAN to answer an agent question (`smind task answer " + result.RunID + " <requestId>` or the sMind UI). You cannot answer it. This is NOT completion."
		return out
	}
	switch {
	case isTerminalRunStatus(result.Status):
		out.State = result.Status
		if out.State != "done" && out.State != "stopped" && out.State != "interrupted" {
			out.State = "error"
		}
		if result.Status == "interrupted" {
			out.Message = "Run " + result.RunID + " was interrupted (" + result.StopReason + "): the run is not finished. "
			if result.SideEffects == "some" {
				out.Message += interruptedMayHaveChanged
			} else {
				out.Message += "It can be continued with task_send (a follow-up prompt such as \"continue\" on the same task)."
			}
		} else if result.Disposition == "needs-continue" && result.Status == "error" {
			out.Message = "Run " + result.RunID + " failed in a resumable way (" + result.FailureKind + "): the agent's session is stored. Send a follow-up prompt such as \"Continue from where you left off\" with task_send on the same task (and the run's chatId from run_list if it is not the default chat) to resume it."
		} else if result.Status == "error" && failureNote(result) != "" {
			out.Message = failureNote(result)
		} else if result.Disposition == "needs-continue" {
			out.Message = "Run " + result.RunID + " ended at a cap (" + result.StopReason + "): its status is done but the work is NOT finished. Send a follow-up prompt such as \"continue\" with task_send on the same task (and the run's chatId from run_list if it is not the default chat) to resume it; do not treat this as complete."
		}
	case timedOut:
		out.TimedOut = true
		out.State = "timed_out"
	default:
		out.State = "running"
	}
	return out
}

// mcpTaskWait implements ADR-0017's one genuinely new capability: block
// until runId reaches a terminal status, a permission request goes pending,
// or the timeout elapses -- client-side in this process via bounded,
// backed-off run.logs polling, not a new wsapi method (matching the
// reasoning that led to run.attach's own event-stream API rather than a
// run.wait RPC). With runIds it waits for the first of several runs.
func mcpTaskWait(client *wsclient.Client) mcp.ToolHandlerFor[taskWaitInput, taskWaitOutput] {
	return func(ctx context.Context, _ *mcp.CallToolRequest, in taskWaitInput) (*mcp.CallToolResult, taskWaitOutput, error) {
		if mcpHostSet(in.Host) {
			out, err := remoteTaskWait(ctx, client, in)
			return nil, out, err
		}
		if in.ChildrenOf != 0 {
			if in.RunID != "" || len(in.RunIDs) > 0 {
				return nil, taskWaitOutput{}, fmt.Errorf("task_wait: childrenOf is exclusive: do not pass runId or runIds with it")
			}
			out, err := taskWaitChildrenOf(ctx, client, in)
			return nil, out, err
		}
		timeout := mcpWaitDefaultTimeout
		if in.TimeoutSeconds > 0 {
			timeout = time.Duration(in.TimeoutSeconds) * time.Second
		}
		deadline := time.Now().Add(timeout)
		ignore := make(map[string]bool, len(in.IgnorePermissionIDs))
		for _, id := range in.IgnorePermissionIDs {
			ignore[id] = true
		}

		if len(in.RunIDs) == 0 {
			out, err := mcpWaitOneRun(ctx, client, in.RunID, deadline, ignore)
			return nil, out, err
		}
		if in.RunID != "" {
			return nil, taskWaitOutput{}, fmt.Errorf("task_wait: pass runId or runIds, not both")
		}
		if err := validateWaitRunIDs(in.RunIDs); err != nil {
			return nil, taskWaitOutput{}, err
		}
		out, err := mcpWaitAnyRun(ctx, client, in.RunIDs, deadline, ignore)
		return nil, out, err
	}
}

// validateWaitRunIDs enforces wait-any's 2-16 distinct ids.
func validateWaitRunIDs(ids []string) error {
	if len(ids) < 2 || len(ids) > mcpWaitMaxRunIDs {
		return fmt.Errorf("task_wait: runIds must list 2-%d runs, got %d (use runId for a single run)", mcpWaitMaxRunIDs, len(ids))
	}
	seen := make(map[string]bool, len(ids))
	for _, id := range ids {
		if id == "" {
			return fmt.Errorf("task_wait: runIds must not contain an empty id")
		}
		if seen[id] {
			return fmt.Errorf("task_wait: runIds contains duplicate %q", id)
		}
		seen[id] = true
	}
	return nil
}

// mcpWaitAnyRun waits on every run concurrently (one goroutine each, over
// the shared per-run wait logic) and returns the first that is terminal or
// has a pending permission, cancelling and joining the rest before
// returning so no goroutine outlives the call. If every run times out the
// result is {timedOut: true} with no runId.
func mcpWaitAnyRun(ctx context.Context, client *wsclient.Client, runIDs []string, deadline time.Time, ignore map[string]bool) (taskWaitOutput, error) {
	ctx, cancel := context.WithCancel(ctx)
	var wg sync.WaitGroup
	defer func() {
		cancel()
		wg.Wait()
	}()

	type result struct {
		out taskWaitOutput
		err error
	}
	results := make(chan result, len(runIDs))
	for _, id := range runIDs {
		wg.Add(1)
		crash.GoFatal("smind.mcpWaitRuns", func() {
			defer wg.Done()
			out, err := mcpWaitOneRun(ctx, client, id, deadline, ignore)
			results <- result{out, err}
		})
	}
	for range runIDs {
		r := <-results
		if r.err != nil {
			return taskWaitOutput{}, r.err
		}
		if !r.out.TimedOut {
			return r.out, nil
		}
	}
	return taskWaitOutput{TimedOut: true, State: "timed_out"}, nil
}

// mcpWaitOneRun is the per-run wait: poll run.logs with backoff until the
// run is terminal, has a pending permission request, or deadline passes
// (TimedOut).
func mcpWaitOneRun(ctx context.Context, client *wsclient.Client, runID string, deadline time.Time, ignore map[string]bool) (taskWaitOutput, error) {
	interval := mcpWaitPollMin
	for {
		result, err := mcpRunLogs(ctx, client, "task_wait", runID, 0)
		if err != nil {
			return taskWaitOutput{}, err
		}
		remaining := time.Until(deadline)
		if out := buildTaskWaitOutput(result, ignore, remaining <= 0); out.State != "running" {
			return out, nil
		}
		sleep := interval
		if sleep > remaining {
			sleep = remaining
		}
		select {
		case <-ctx.Done():
			return taskWaitOutput{}, ctx.Err()
		case <-time.After(sleep):
		}
		if interval *= 2; interval > mcpWaitPollMax {
			interval = mcpWaitPollMax
		}
	}
}

// taskStopInput is task_stop's argument shape: runId, plus the optional host
// fields. runId is checked in the handler because host mode may omit it.
type taskStopInput struct {
	RunID  string `json:"runId,omitempty" jsonschema:"id of the run (returned by task_send); required without host"`
	Host   any    `json:"host,omitempty" jsonschema:"optional peer host alias/id or {labels,any} selector (hop limit 1); see instructions. Omit for local."`
	TaskID int64  `json:"taskId,omitempty" jsonschema:"only with host: the peer's task id (required with host; runId may be omitted to stop the task's running run)"`
}

// taskStopOutput is task_stop's structured output.
type taskStopOutput struct {
	RunID   string `json:"runId"`
	Stopped bool   `json:"stopped"`
	// Set for a host stop only.
	Host     string `json:"host,omitempty"`
	GlobalID string `json:"globalId,omitempty"`
}

// mcpTaskStop wraps run.stop: {runId} -> {runId, stopped: true} once the
// daemon has accepted the stop request.
func mcpTaskStop(client *wsclient.Client) mcp.ToolHandlerFor[taskStopInput, taskStopOutput] {
	return func(ctx context.Context, _ *mcp.CallToolRequest, in taskStopInput) (*mcp.CallToolResult, taskStopOutput, error) {
		if mcpHostSet(in.Host) {
			out, err := remoteTaskStop(ctx, client, in)
			return nil, out, err
		}
		if in.RunID == "" {
			return nil, taskStopOutput{}, fmt.Errorf("task_stop: runId is required")
		}
		if err := callWS(ctx, client, "task_stop", "run.stop", map[string]any{"runId": in.RunID}, nil); err != nil {
			return nil, taskStopOutput{}, err
		}
		return nil, taskStopOutput{RunID: in.RunID, Stopped: true}, nil
	}
}

// runHealthInput is run_health's argument shape (wrapping run.health).
type runHealthInput struct {
	StaleMinutes   int `json:"staleMinutes,omitempty" jsonschema:"stale minutes (default 15)"`
	OverdueMinutes int `json:"overdueMinutes,omitempty" jsonschema:"one overdue age, minutes"`
}

// runHealthMCPReport is run_health's MCP view: the run rows only. The
// provider-host connectivity is daemon-wide (not scoped to a seat's tree, and
// a seat reads it from a network failure's action); the MCP catalog is
// byte-capped (#1224), so the full report stays on `smind run health`,
// run.health and the footer Host popover.
type runHealthMCPReport struct {
	Runs []runhealth.Row `json:"runs"`
}

// mcpRunHealth wraps run.health: the daemon scopes the rows to the calling
// seat's own task and its descendants.
func mcpRunHealth(client *wsclient.Client) mcp.ToolHandlerFor[runHealthInput, runHealthMCPReport] {
	return func(ctx context.Context, _ *mcp.CallToolRequest, in runHealthInput) (*mcp.CallToolResult, runHealthMCPReport, error) {
		params := map[string]any{}
		if in.StaleMinutes != 0 {
			params["staleMinutes"] = in.StaleMinutes
		}
		if in.OverdueMinutes != 0 {
			params["overdueMinutes"] = in.OverdueMinutes
		}
		var out runhealth.Report
		if err := callWS(ctx, client, "run_health", "run.health", params, &out); err != nil {
			return nil, runHealthMCPReport{}, err
		}
		if out.Runs == nil {
			out.Runs = []runhealth.Row{}
		}
		return nil, runHealthMCPReport{Runs: out.Runs}, nil
	}
}

// inboxListInput is inbox_list's argument shape (wrapping inbox.list).
type inboxListInput struct {
	Kinds  []string `json:"kinds,omitempty"`
	States []string `json:"states,omitempty"`
	Limit  int      `json:"limit,omitempty"`
}

// inboxListOutput is inbox_list's structured output shape (used in tests).
type inboxListOutput struct {
	Items []map[string]any `json:"items"`
}

// mcpInboxList wraps inbox.list (read-only; daemon admits only seats with
// orchestrationTools). Reads never mark items seen or poke the consumer.
func mcpInboxList(client *wsclient.Client) mcp.ToolHandlerFor[inboxListInput, map[string]any] {
	return func(ctx context.Context, _ *mcp.CallToolRequest, in inboxListInput) (*mcp.CallToolResult, map[string]any, error) {
		params := map[string]any{}
		if len(in.Kinds) > 0 {
			params["kinds"] = in.Kinds
		}
		if len(in.States) > 0 {
			params["states"] = in.States
		}
		if in.Limit != 0 {
			params["limit"] = in.Limit
		}
		var out inboxListOutput
		if err := callWS(ctx, client, "inbox_list", "inbox.list", params, &out); err != nil {
			return nil, nil, err
		}
		if out.Items == nil {
			out.Items = []map[string]any{}
		}
		return nil, map[string]any{"items": out.Items}, nil
	}
}

type inboxCountInput struct{}

// inboxCountOutput is inbox_count's structured output shape (used in tests).
type inboxCountOutput struct {
	Total  int            `json:"total"`
	Unseen int            `json:"unseen"`
	ByKind map[string]int `json:"byKind"`
}

// mcpInboxCount wraps inbox.count (read-only; daemon admits only seats with
// orchestrationTools).
func mcpInboxCount(client *wsclient.Client) mcp.ToolHandlerFor[inboxCountInput, map[string]any] {
	return func(ctx context.Context, _ *mcp.CallToolRequest, _ inboxCountInput) (*mcp.CallToolResult, map[string]any, error) {
		var out inboxCountOutput
		if err := callWS(ctx, client, "inbox_count", "inbox.count", map[string]any{}, &out); err != nil {
			return nil, nil, err
		}
		if out.ByKind == nil {
			out.ByKind = map[string]int{}
		}
		return nil, map[string]any{"total": out.Total, "unseen": out.Unseen, "byKind": out.ByKind}, nil
	}
}
