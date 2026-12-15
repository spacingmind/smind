package runs

import (
	"encoding/json"

	"github.com/spacingmind/smind/internal/taskrunner"
)

// persistedEvent is the JSON shape written to run_events.event_data: exactly
// Event, minus Raw. Raw is documented on taskrunner.Event as backend-native
// debug-only data (an acp.SessionUpdate, a claudecode.Message, ...) -- not
// meaningful to persist, and not guaranteed to survive a JSON round-trip for
// every provider.
//
// New fields (added by (removed 2026-12-09, see git history)) are
// additive: a row persisted before that change decodes with them absent
// (hence zero-valued), and this shape needs no store schema migration --
// event_data is already a free-form JSON column.
type persistedEvent struct {
	Type                 taskrunner.EventType            `json:"type"`
	Text                 string                          `json:"text,omitempty"`
	StopReason           string                          `json:"stopReason,omitempty"`
	PermissionRequestID  string                          `json:"permissionRequestId,omitempty"`
	PermissionSummary    string                          `json:"permissionSummary,omitempty"`
	PermissionOptions    []taskrunner.PermissionOption   `json:"permissionOptions,omitempty"`
	PermissionOptionID   string                          `json:"permissionOptionId,omitempty"`
	PermissionResolution taskrunner.PermissionResolution `json:"permissionResolution,omitempty"`
	PermissionRuleID     string                          `json:"permissionRuleId,omitempty"`
	PermissionActor      string                          `json:"permissionActor,omitempty"`
	PermissionDetail     *taskrunner.PermissionDetail    `json:"permissionDetail,omitempty"`
	ToolCallID           string                          `json:"toolCallId,omitempty"`
	ToolName             string                          `json:"toolName,omitempty"`
	ToolTitle            string                          `json:"toolTitle,omitempty"`
	ToolStatus           string                          `json:"toolStatus,omitempty"`
	ToolInput            json.RawMessage                 `json:"toolInput,omitempty"`
	ToolResult           json.RawMessage                 `json:"toolResult,omitempty"`
	RawKind              string                          `json:"rawKind,omitempty"`
	RawPayload           json.RawMessage                 `json:"rawPayload,omitempty"`
	Usage                *taskrunner.Usage               `json:"usage,omitempty"`
	McpServers           []taskrunner.McpServerState     `json:"mcpServers,omitempty"`
	Question             *taskrunner.QuestionEvent       `json:"question,omitempty"`
	Steer                *taskrunner.SteerEvent          `json:"steer,omitempty"`

	// V is 2 on a row the finalizer collapsed to skeleton form (ADR-0053);
	// absent on every other row. Skel then describes what was moved out.
	V    int       `json:"v,omitempty"`
	Skel *skelInfo `json:"skel,omitempty"`
}

func encodeEvent(e Event) (string, error) {
	b, err := json.Marshal(persistedEvent{
		Type:                 e.Type,
		Text:                 e.Text,
		StopReason:           e.StopReason,
		PermissionRequestID:  e.PermissionRequestID,
		PermissionSummary:    e.PermissionSummary,
		PermissionOptions:    e.PermissionOptions,
		PermissionOptionID:   e.PermissionOptionID,
		PermissionResolution: e.PermissionResolution,
		PermissionRuleID:     e.PermissionRuleID,
		PermissionActor:      e.PermissionActor,
		PermissionDetail:     e.PermissionDetail,
		ToolCallID:           e.ToolCallID,
		ToolName:             e.ToolName,
		ToolTitle:            e.ToolTitle,
		ToolStatus:           e.ToolStatus,
		ToolInput:            e.ToolInput,
		ToolResult:           e.ToolResult,
		RawKind:              e.RawKind,
		RawPayload:           e.RawPayload,
		Usage:                e.Usage,
		McpServers:           e.McpServers,
		Question:             e.Question,
		Steer:                e.Steer,
	})
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// DecodeStoredEvent decodes one persisted run_events.event_data payload
// (EncodeEvent's inverse).
// EncodeStoredEvent is encodeEvent for packages that synthesise stored rows.
func EncodeStoredEvent(e taskrunner.Event) (string, error) { return encodeEvent(e) }

func DecodeStoredEvent(data string) (taskrunner.Event, error) { return decodeEvent(data) }

func decodeEvent(data string) (Event, error) {
	var p persistedEvent
	if err := json.Unmarshal([]byte(data), &p); err != nil {
		return Event{}, err
	}
	return Event{
		Type:                 p.Type,
		Text:                 p.Text,
		StopReason:           p.StopReason,
		PermissionRequestID:  p.PermissionRequestID,
		PermissionSummary:    p.PermissionSummary,
		PermissionOptions:    p.PermissionOptions,
		PermissionOptionID:   p.PermissionOptionID,
		PermissionResolution: p.PermissionResolution,
		PermissionRuleID:     p.PermissionRuleID,
		PermissionActor:      p.PermissionActor,
		PermissionDetail:     p.PermissionDetail,
		ToolCallID:           p.ToolCallID,
		ToolName:             p.ToolName,
		ToolTitle:            p.ToolTitle,
		ToolStatus:           p.ToolStatus,
		ToolInput:            p.ToolInput,
		ToolResult:           p.ToolResult,
		RawKind:              p.RawKind,
		RawPayload:           p.RawPayload,
		Usage:                p.Usage,
		McpServers:           p.McpServers,
		Question:             p.Question,
		Steer:                p.Steer,
	}, nil
}
