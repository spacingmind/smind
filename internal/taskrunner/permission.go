package taskrunner

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	claudecode "github.com/spacingmind/claude-agent-sdk-go"
	"github.com/spacingmind/smind/internal/acp"
	"github.com/spacingmind/smind/internal/codex"
)

// PermissionOption is one choice offered to a PermissionDecider, unifying
// both providers' genuinely different permission-request shapes (ACP's
// options list, Claude Code's synthesized allow/deny pair -- see
// acpDeciderAdapter/claudeDeciderAdapter) into one provider-agnostic shape.
type PermissionOption struct {
	// ID is opaque to callers of PermissionDecider: it's ACP's own
	// optionId for a GLM (or other ACP) turn, or a synthesized "allow"/
	// "deny" for a Claude Code native turn. Whatever ID a Decide call
	// returns must be one of the IDs it was offered.
	ID string

	// Label is a short human-readable name for this option (ACP's
	// PermissionOption.Name, or a fixed "Allow"/"Deny" for Claude Code).
	Label string

	// Kind categorizes Label per ACP's PermissionOptionKind:
	// "allow_once" | "allow_always" | "reject_once" | "reject_always".
	Kind string
}

// PermissionDecider decides a pending permission request raised mid-turn by
// any provider, blocking until an answer is available -- this is
// precisely what "the agent is waiting for a human" means, so a slow or
// never-returning Decide call is expected, not a bug (see RunPrompt's ctx
// cancellation for how a caller aborts it). Implementations that need to
// know which run's event stream to push the request onto (e.g. a
// human-in-the-loop UI) construct a PermissionDecider per call, closing
// over that context; internal/runs.Registry is today's only such
// implementation.
//
// smind never decides on its own that a request is safe (ADR-0019): what
// reaches a PermissionDecider is exactly what the provider's own permission
// mode chose to escalate.
//
// When no PermissionDecider is supplied to RunPrompt, each provider falls
// back to its own Runner-level acp.PermissionPolicy/claudecode.PermissionPolicy
// default (see WithACPPermissionPolicy/WithClaudeCodePermissionPolicy),
// which in turn default to acp.AutoApprovePolicy/claudecode.AutoDenyPolicy
// if never set at all.
type PermissionDecider interface {
	Decide(ctx context.Context, summary string, options []PermissionOption) (optionID string, err error)
}

// acpDeciderAdapter adapts a PermissionDecider to acp.PermissionPolicy: ACP's
// own request/response already is an options-list-in, optionId-out shape,
// so this is a direct translation with no synthesized options needed.
type acpDeciderAdapter struct {
	gitless bool
	decider PermissionDecider
	// cwd is the run's worktree, used to resolve a relative write path when
	// summarizing a file write; empty falls back to the process cwd.
	cwd string
}

func (a acpDeciderAdapter) Decide(ctx context.Context, req acp.RequestPermissionParams) (string, error) {
	opts := make([]PermissionOption, len(req.Options))
	for i, o := range req.Options {
		opts[i] = PermissionOption{ID: o.OptionID, Label: o.Name, Kind: string(o.Kind)}
	}
	summary := summarizeACPToolCallIn(a.cwd, req.ToolCall)
	// detail is the structured counterpart of the summary's write
	// description (path, sizes, overwrite flags, capped diff/preview).
	detail := buildPermissionDetailForTask(a.cwd, req.ToolCall, a.gitless)
	if detail != nil && detail.GitRule != nil {
		// A git rule is per call: never offer a standing allow/reject.
		opts = stripStandingOptions(opts)
	}
	if dd, ok := a.decider.(DetailedPermissionDecider); ok {
		return dd.DecideDetailed(ctx, summary, detail, opts)
	}
	return a.decider.Decide(ctx, summary, opts)
}

// stripStandingOptions drops allow_always/reject_always options, keeping
// order. If that would leave nothing it returns opts unchanged.
func stripStandingOptions(opts []PermissionOption) []PermissionOption {
	kept := make([]PermissionOption, 0, len(opts))
	for _, o := range opts {
		if o.Kind != "allow_always" && o.Kind != "reject_always" {
			kept = append(kept, o)
		}
	}
	if len(kept) == 0 {
		return opts
	}
	return kept
}

// DetailedPermissionDecider is an optional extension of PermissionDecider: a
// decider that implements it also receives the PermissionDetail derived from
// the tool call (nil when none). Only the ACP adapter supplies detail; the
// Claude/Codex adapters call plain Decide.
type DetailedPermissionDecider interface {
	DecideDetailed(ctx context.Context, summary string, detail *PermissionDetail, options []PermissionOption) (string, error)
}

// DenyReasonDecider is an optional extension of DetailedPermissionDecider:
// it also returns why it denied. denyReason is non-empty only when the decider
// itself denied for a stated reason (the policy floor id, ADR-0047); the
// Claude adapter appends it to the deny message the model sees.
type DenyReasonDecider interface {
	DecideDetailedWithReason(ctx context.Context, summary string, detail *PermissionDetail, options []PermissionOption) (optionID, denyReason string, err error)
}

// summarizeACPToolCall builds a human-readable summary of the tool call a
// session/request_permission is asking about, from ACP's raw ToolCallUpdate
// JSON. It prefers Title (the field agents populate for exactly this
// purpose, per ACP's ToolCallUpdate); ToolCallID is the fallback for an
// agent that omits it, so a request is never presented with no context at
// all.
func summarizeACPToolCall(raw json.RawMessage) string {
	return summarizeACPToolCallIn("", raw)
}

// summarizeACPToolCallIn is summarizeACPToolCall plus, for a file write,
// its size and old -> new line counts (see describeWrite). The write detail
// comes from an ACP diff content block when the agent sent one, else from a
// rawInput carrying the path and new content.
func summarizeACPToolCallIn(cwd string, raw json.RawMessage) string {
	var tc struct {
		Title      string `json:"title"`
		ToolCallID string `json:"toolCallId"`
		Content    []struct {
			Type    string  `json:"type"`
			Path    string  `json:"path"`
			OldText *string `json:"oldText"`
			NewText string  `json:"newText"`
		} `json:"content"`
		RawInput map[string]any `json:"rawInput"`
	}
	if err := json.Unmarshal(raw, &tc); err != nil {
		return "tool call"
	}
	summary := ""
	switch {
	case tc.Title != "":
		summary = tc.Title
		if cmd, ok := tc.RawInput["command"].(string); ok {
			summary = elideCommandInText(summary, cmd)
		}
	case tc.ToolCallID != "":
		summary = fmt.Sprintf("tool call %s", tc.ToolCallID)
	default:
		return "tool call"
	}
	for _, c := range tc.Content {
		if c.Type == "diff" {
			old := ""
			if c.OldText != nil {
				old = *c.OldText
			}
			return fmt.Sprintf("%s (%s)", summary, describeWrite(cwd, c.Path, c.NewText, c.OldText != nil, old))
		}
	}
	if content, ok := tc.RawInput["content"].(string); ok {
		return fmt.Sprintf("%s (%s)", summary, describeWrite(cwd, writeInputPath(tc.RawInput), content, false, ""))
	}
	return summary
}

// Synthesized PermissionOption IDs for Claude Code native turns, whose own
// wire protocol has no options list -- just a tool name/input to allow or
// deny (see claudeDeciderAdapter).
const (
	claudeOptionAllow = "allow"
	claudeOptionDeny  = "deny"
)

// claudeFixedDenyMessage is surfaced to the model as the reason for a
// human-denied tool use. A custom per-decision deny message is out of scope
// for this pass (see (removed 2026-12-09, see git history)'s Decisions).
const claudeFixedDenyMessage = "denied by human reviewer"

// TimeoutReasonPrefix starts the deny reason of a permission request that
// expired with no answer (#1206). A decider returns it as denyReason so an
// adapter that can carry a message tells the agent "timed out", never
// "denied by human reviewer": nobody denied it.
const TimeoutReasonPrefix = "permission request timed out"

// TimeoutReason is the deny reason for a request that went unanswered for wait.
func TimeoutReason(wait time.Duration) string {
	return fmt.Sprintf("%s: nobody answered within %s, so it was not approved; this is a timeout, not a human denial. Do not treat it as a refusal; retry later or ask the human to run it", TimeoutReasonPrefix, wait.Round(time.Second))
}

// IsTimeoutReason reports whether reason came from TimeoutReason.
func IsTimeoutReason(reason string) bool { return strings.HasPrefix(reason, TimeoutReasonPrefix) }

// claudeDeciderAdapter adapts a PermissionDecider to claudecode.PermissionPolicy.
// Claude Code's can_use_tool request has no options list, only a tool
// name/input to allow or deny, so this synthesizes the two-option shape
// PermissionDecider expects and translates the chosen option back into the
// real (allow, updatedInput, denyMessage, updatedPermissions, interrupt, err)
// tuple Claude Code's protocol expects. updatedPermissions/interrupt are
// always the zero value (nil / false): letting a human edit permission
// rules or interrupt the turn from this UI is out of scope for this pass
// (see (removed 2026-12-09, see git history)'s Decisions) -- a plain
// allow/deny is all PermissionDecider's two-option shape can express.
type claudeDeciderAdapter struct {
	gitless bool
	decider PermissionDecider
	// cwd is the run's worktree, used to resolve a relative Write path.
	cwd string
}

func (a claudeDeciderAdapter) Decide(ctx context.Context, req claudecode.CanUseToolRequest) (bool, map[string]any, string, []claudecode.PermissionUpdate, bool, error) {
	if req.ToolName == claudeAskUserQuestionTool {
		if qd, ok := a.decider.(QuestionDecider); ok {
			return a.decideQuestion(ctx, qd, req)
		}
	}
	opts := []PermissionOption{
		{ID: claudeOptionAllow, Label: "Allow", Kind: "allow_once"},
		{ID: claudeOptionDeny, Label: "Deny", Kind: "reject_once"},
	}
	summary := fmt.Sprintf("run %s", req.ToolName)
	if content, ok := req.Input["content"].(string); ok && req.ToolName == "Write" {
		path := writeInputPath(req.Input)
		summary = fmt.Sprintf("run Write %s (%s)", path, describeWrite(a.cwd, path, content, false, ""))
	}

	var optionID, denyReason string
	var err error
	if rd, ok := a.decider.(DenyReasonDecider); ok {
		optionID, denyReason, err = rd.DecideDetailedWithReason(ctx, summary, claudeBashDetailForTask(a.cwd, req, a.gitless), opts)
	} else if detail := claudeBashDetailForTask(a.cwd, req, a.gitless); detail != nil {
		// The command is what a human approving a Bash call must see; the
		// summary alone says only "run Bash".
		if dd, ok := a.decider.(DetailedPermissionDecider); ok {
			optionID, err = dd.DecideDetailed(ctx, summary, detail, opts)
		} else {
			optionID, err = a.decider.Decide(ctx, summary, opts)
		}
	} else {
		optionID, err = a.decider.Decide(ctx, summary, opts)
	}
	if err != nil {
		return false, nil, "", nil, false, err
	}
	if optionID == claudeOptionAllow {
		return true, req.Input, "", nil, false, nil
	}
	if optionID == claudeOptionDeny && IsTimeoutReason(denyReason) {
		return false, nil, denyReason, nil, false, nil
	}
	if optionID == claudeOptionDeny && denyReason != "" {
		return false, nil, claudeFixedDenyMessage + ": " + denyReason, nil, false, nil
	}
	return false, nil, claudeFixedDenyMessage, nil, false, nil
}

// claudeBashDetail is the structured detail of a Bash can_use_tool request:
// the same execute shape ACP execute tool calls produce (command, capped), so
// the CLI, MCP and web render it the way they do for GLM. nil for any other
// tool or a request without a command string.
func claudeBashDetail(cwd string, req claudecode.CanUseToolRequest) *PermissionDetail {
	return claudeBashDetailForTask(cwd, req, false)
}

func claudeBashDetailForTask(cwd string, req claudecode.CanUseToolRequest, gitless bool) *PermissionDetail {
	cmd, ok := req.Input["command"].(string)
	if !ok || req.ToolName != "Bash" {
		return typedTextDetail(req.ToolName, req.Input)
	}
	d := &PermissionDetail{Kind: "execute"}
	d.setExecuteCommand(cmd)
	d.GitRule = gitRuleInfoForTask(cwd, cmd, gitless)
	return d
}

// Synthesized PermissionOption IDs for Codex-native turns, whose wire
// protocol (like Claude Code's) has no options list -- just a request to
// accept or decline (see codex.PermissionPolicy's doc comment).
const (
	codexOptionAccept  = "accept"
	codexOptionDecline = "decline"
)

// codexDeciderAdapter adapts a PermissionDecider to codex.PermissionPolicy.
// Codex's approval-request kinds (command execution, file change, MCP tool
// call) have no options list, only a request to accept or decline, so this
// synthesizes the same two-option shape claudeDeciderAdapter does for
// Claude Code's can_use_tool request.
type codexDeciderAdapter struct {
	decider PermissionDecider
}

func (a codexDeciderAdapter) DecideCommandExecution(ctx context.Context, req codex.CommandExecutionApprovalRequest) (bool, error) {
	summary := fmt.Sprintf("run %s", elideCommandInText(req.Command, req.Command))
	// Text only: codex's own sandbox policy decides what it escalates.
	if r := ClassifyGitCommand(req.Command); r != nil && (r.Class == GitClassAlwaysAsk || r.Class == GitClassUnparsedGit) {
		summary += " [" + r.Label + "]"
	}
	return a.decide(ctx, summary)
}

func (a codexDeciderAdapter) DecideFileChange(ctx context.Context, req codex.FileChangeApprovalRequest) (bool, error) {
	summary := "change files"
	if req.Reason != "" {
		summary = req.Reason
	}
	return a.decide(ctx, summary)
}

// DecideMcpToolCall names the tool the way Claude Code does, so the same rules
// and card apply to it.
func (a codexDeciderAdapter) DecideMcpToolCall(ctx context.Context, req codex.McpToolCallApprovalRequest) (bool, error) {
	name := fmt.Sprintf("mcp__%s__%s", req.Server, req.Tool)
	return a.decideDetailed(ctx, "run "+name, typedTextDetail(name, req.Input))
}

// typedTextDetail shows what an agent is about to type into a terminal: the
// tool's name alone does not say what would run. nil for any other tool.
func typedTextDetail(tool string, input map[string]any) *PermissionDetail {
	if tool != "mcp__smind__terminal_send" {
		return nil
	}
	text, _ := input["text"].(string)
	keys, _ := input["keys"].([]any)
	for _, k := range keys {
		text += fmt.Sprintf(" <%v>", k)
	}
	d := &PermissionDetail{Kind: "mcp", PolicyTool: tool}
	d.Command, d.Truncated = capBytes(text, detailCommandMaxBytes)
	return d
}

func (a codexDeciderAdapter) decide(ctx context.Context, summary string) (bool, error) {
	return a.decideDetailed(ctx, summary, nil)
}

func (a codexDeciderAdapter) decideDetailed(ctx context.Context, summary string, detail *PermissionDetail) (bool, error) {
	opts := []PermissionOption{
		{ID: codexOptionAccept, Label: "Accept", Kind: "allow_once"},
		{ID: codexOptionDecline, Label: "Decline", Kind: "reject_once"},
	}
	var optionID string
	var err error
	if dd, ok := a.decider.(DetailedPermissionDecider); ok && detail != nil {
		optionID, err = dd.DecideDetailed(ctx, summary, detail, opts)
	} else {
		optionID, err = a.decider.Decide(ctx, summary, opts)
	}
	if err != nil {
		return false, err
	}
	return optionID == codexOptionAccept, nil
}

// claudeAskUserQuestionTool is Claude Code's "ask the human" tool (ADR-0055).
const claudeAskUserQuestionTool = "AskUserQuestion"

// decideQuestion handles an AskUserQuestion can_use_tool request: the input
// becomes a QuestionRequest a human answers, an answer is returned as an
// allow whose updatedInput carries the answers, and a decline (a human's, a
// timeout, a refusal) as a deny whose message the model reads. A request that
// cannot be shown is declined whole, never auto-answered (ADR-0055 §1, §5).
func (a claudeDeciderAdapter) decideQuestion(ctx context.Context, qd QuestionDecider, req claudecode.CanUseToolRequest) (bool, map[string]any, string, []claudecode.PermissionUpdate, bool, error) {
	qr, err := ParseClaudeAskUserQuestion(req.Input)
	if err != nil {
		return false, nil, ClaudeDeclineMessage(QuestionNoteBadForm), nil, false, nil
	}
	out, err := qd.DecideQuestion(ctx, qr)
	if err != nil {
		return false, nil, "", nil, false, err
	}
	if out.Answer.Action == QuestionActionAnswer {
		return true, ClaudeAnswersInput(req.Input, qr, out.Answer), "", nil, false, nil
	}
	return false, nil, ClaudeDeclineMessage(out.Answer.Note), nil, false, nil
}
