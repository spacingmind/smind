package codex

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/spacingmind/smind/internal/acp"
)

// ADR-0055 §4 (Codex native): when a profile opts in via WithAgentQuestions,
// initialize advertises capabilities.experimentalApi and the client handles
// item/tool/requestUserInput and mcpServer/elicitation/request.

// UserInputOption is one choice in an item/tool/requestUserInput question.
type UserInputOption struct {
	Label       string `json:"label"`
	Description string `json:"description,omitempty"`
}

// UserInputQuestion is one question in an item/tool/requestUserInput request.
type UserInputQuestion struct {
	ID       string            `json:"id"`
	Header   string            `json:"header,omitempty"`
	Question string            `json:"question"`
	IsOther  bool              `json:"isOther,omitempty"`
	IsSecret bool              `json:"isSecret,omitempty"`
	Options  []UserInputOption `json:"options,omitempty"`
}

// UserInputRequest is the decoded item/tool/requestUserInput params.
type UserInputRequest struct {
	ThreadID   string              `json:"threadId,omitempty"`
	TurnID     string              `json:"turnId,omitempty"`
	ItemID     string              `json:"itemId,omitempty"`
	IsBlocking *bool               `json:"isBlocking,omitempty"`
	Questions  []UserInputQuestion `json:"questions"`
	Raw        json.RawMessage     `json:"-"`
}

// Blocking reports whether the agent is waiting on the answer (true when
// isBlocking is omitted or true; false when explicitly false).
func (r UserInputRequest) Blocking() bool {
	return r.IsBlocking == nil || *r.IsBlocking
}

// UserInputAnswer is the per-question answer object: {answers: [string]}.
type UserInputAnswer struct {
	Answers []string `json:"answers"`
}

// UserInputResponse is the response to item/tool/requestUserInput:
// {answers: {<questionId>: {answers: [string]}}}.
type UserInputResponse struct {
	Answers map[string]UserInputAnswer `json:"answers"`
}

// DeclineError is returned by QuestionPolicy.DecideUserInput when a blocking
// question is declined (by human, timeout, secret refusal, or policy). The
// client encodes it as the documented JSON-RPC error fallback carrying Note.
type DeclineError struct {
	Note string
}

func (e *DeclineError) Error() string {
	if e.Note == "" {
		return "user declined to answer"
	}
	return e.Note
}

// QuestionPolicy decides Codex agent-initiated questions
// (item/tool/requestUserInput and mcpServer/elicitation/request).
type QuestionPolicy interface {
	DecideUserInput(ctx context.Context, req UserInputRequest) (UserInputResponse, error)
	DecideMcpElicitation(ctx context.Context, req acp.ElicitationRequest) (acp.ElicitationResponse, error)
}

// WithAgentQuestions installs p and makes Initialize advertise
// capabilities.experimentalApi = true (ADR-0055 D4). When p is nil, no
// capability is advertised and question methods fail with method-not-found.
func WithAgentQuestions(p QuestionPolicy) Option {
	return func(c *Client) { c.questionPolicy = p }
}

func (c *Client) handleRequestUserInput(ctx context.Context, raw json.RawMessage) (any, *RPCError) {
	p := c.questionPolicy
	if p == nil {
		return nil, &RPCError{Code: ErrCodeMethodNotFound, Message: "method not found: item/tool/requestUserInput"}
	}
	var req UserInputRequest
	if err := json.Unmarshal(raw, &req); err != nil {
		return nil, &RPCError{Code: ErrCodeInvalidParams, Message: "item/tool/requestUserInput: " + err.Error()}
	}
	req.Raw = raw

	resp, err := p.DecideUserInput(ctx, req)
	// Non-blocking requests (isBlocking: false): the model continues without
	// waiting, so always respond immediately with empty answers even if the
	// policy declined or recorded non_blocking.
	if !req.Blocking() {
		return UserInputResponse{Answers: map[string]UserInputAnswer{}}, nil
	}
	if err != nil {
		var dec *DeclineError
		if errors.As(err, &dec) {
			note := strings.TrimSpace(dec.Note)
			if note == "" {
				note = "The user declined to answer."
			}
			return nil, &RPCError{Code: ErrCodeRequestDeclined, Message: note}
		}
		return nil, &RPCError{Code: ErrCodeInternalError, Message: "item/tool/requestUserInput: " + err.Error()}
	}
	if resp.Answers == nil {
		resp.Answers = map[string]UserInputAnswer{}
	}
	return resp, nil
}

type mcpElicitationResult struct {
	Action  string         `json:"action"`
	Content map[string]any `json:"content,omitempty"`
}

func mcpToolCallApprovalResult(accept bool) any {
	if !accept {
		return map[string]any{"action": acp.ElicitationDecline, "content": nil}
	}
	return map[string]any{"action": acp.ElicitationAccept, "content": map[string]any{}}
}

// mcpToolCallApproval reads the approval Codex asks for before an MCP tool call.
// It comes as an elicitation with no fields to fill in, marked in _meta.
func mcpToolCallApproval(raw json.RawMessage) (McpToolCallApprovalRequest, bool) {
	var p struct {
		ServerName string `json:"serverName"`
		Meta       struct {
			Kind string `json:"codex_approval_kind"`
			Tool string `json:"tool_name"`
			// Input is for display; a shape that is not an object is ignored.
			Input json.RawMessage `json:"tool_params"`
		} `json:"_meta"`
	}
	if err := json.Unmarshal(raw, &p); err != nil || p.Meta.Kind != "mcp_tool_call" || p.ServerName == "" || p.Meta.Tool == "" {
		return McpToolCallApprovalRequest{}, false
	}
	req := McpToolCallApprovalRequest{Server: p.ServerName, Tool: p.Meta.Tool}
	_ = json.Unmarshal(p.Meta.Input, &req.Input)
	return req, true
}

func (c *Client) handleMcpElicitation(ctx context.Context, raw json.RawMessage) (any, *RPCError) {
	if req, ok := mcpToolCallApproval(raw); ok {
		accept, err := c.policy.DecideMcpToolCall(ctx, req)
		if err != nil {
			return nil, &RPCError{Code: ErrCodeInternalError, Message: "mcpServer/elicitation/request: " + err.Error()}
		}
		return mcpToolCallApprovalResult(accept), nil
	}
	p := c.questionPolicy
	if p == nil {
		return nil, &RPCError{Code: ErrCodeMethodNotFound, Message: "method not found: mcpServer/elicitation/request"}
	}
	req, err := acp.DecodeElicitation(raw)
	if err != nil {
		return nil, &RPCError{Code: ErrCodeInvalidParams, Message: "mcpServer/elicitation/request: " + err.Error()}
	}
	// Only form mode is supported; url mode is declined with the documented
	// JSON-RPC error fallback without invoking the policy (ADR-0055 §4, §7).
	if req.Mode != "form" {
		return nil, &RPCError{Code: ErrCodeRequestDeclined, Message: "URL-mode elicitation is not supported."}
	}
	resp, err := p.DecideMcpElicitation(ctx, req)
	if err != nil {
		return nil, &RPCError{Code: ErrCodeInternalError, Message: "mcpServer/elicitation/request: " + err.Error()}
	}
	switch resp.Action {
	case acp.ElicitationAccept, acp.ElicitationDecline, acp.ElicitationCancel:
	default:
		return nil, &RPCError{Code: ErrCodeInternalError, Message: "mcpServer/elicitation/request: policy returned action " + resp.Action}
	}
	out := mcpElicitationResult{Action: resp.Action}
	if resp.Action == acp.ElicitationAccept {
		out.Content = resp.Content
	}
	return out, nil
}
