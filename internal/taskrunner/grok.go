package taskrunner

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"github.com/spacingmind/smind/internal/crash"
	"io"
	"os"
	"os/exec"
	"strings"
	"time"
)

// grokStreamEvent is the read-only stream-json format (not streaming-json,
// streaming-messages-json, or ACP). Do not enable partial messages: Grok also
// emits whole messages and would duplicate assistant text.
type grokStreamEvent struct {
	Type      string `json:"type"`
	Subtype   string `json:"subtype"`
	SessionID string `json:"session_id"`
	Model     string `json:"model"`
	Text      string `json:"text"`
	IsError   bool   `json:"is_error"`
	Message   struct {
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
	} `json:"message"`
	CallID   string `json:"call_id"`
	ToolCall struct {
		Function struct {
			Name      string                     `json:"name"`
			Arguments string                     `json:"arguments"`
			Result    map[string]json.RawMessage `json:"result"`
		} `json:"function"`
	} `json:"tool_call"`
	Usage *grokStreamUsage `json:"usage"`
}

// Counts are per headless invocation, including a resumed session. inputTokens
// is uncached input; cacheReadTokens is reported separately. Pointers preserve
// the distinction between zero and absent. Never infer usage from text.
type grokStreamUsage struct {
	Input       *int64 `json:"inputTokens"`
	CachedInput *int64 `json:"cacheReadTokens"`
	CacheWrite  *int64 `json:"cacheWriteTokens"`
	Output      *int64 `json:"outputTokens"`
	Reasoning   *int64 `json:"reasoningTokens"`
}

// WithGrokCommand overrides the grok executable (primarily for fake CLI tests).
func WithGrokCommand(command []string) Option {
	copied := append([]string(nil), command...)
	return func(r *Runner) { r.grokCommand = copied }
}

func (r *Runner) runGrokNative(ctx context.Context, provider Provider, chatID, workspaceID int64, dir string, taskEnv []string, prompt string, perm PermissionSettings, level ThinkingLevel, model string, events chan<- Event) error {
	spec, _ := r.providerRegistry().Get(string(provider))
	if err := ValidatePermissionSettings(infoFromSpec(spec), perm); err != nil {
		return err
	}
	mode := perm.Mode
	if mode == "" {
		mode = spec.DefaultMode
	}
	command := spec.Command
	if r.grokCommand != nil {
		command = r.grokCommand
	}
	if len(command) == 0 {
		return fmt.Errorf("grok-native: no CLI command")
	}
	args := append([]string(nil), command[1:]...)
	args = append(args, "-p", "-", "--output-format", "stream-json", "--permission-mode", mode)
	if perm.AutoAccept {
		args = append(args, "--always-approve")
	}
	if c := RunContractFrom(ctx); c.Instructions != "" {
		args = append(args, "--system-prompt", c.Instructions)
	}
	if model != "" {
		args = append(args, "--model", model)
	}
	if level != "" {
		args = append(args, "--reasoning-effort", string(level))
	}
	if h, ok := r.sessionStore.Get(chatID); ok && h.Provider == provider && h.SessionID != "" {
		args = append(args, "--resume", h.SessionID)
	}
	if m := RunContractFrom(ctx).Mcp; m != nil && !m.BrowserOnly {
		r.sendSessionNote(ctx, events, "orchestration tools cannot be added or removed for grok-native runs: the seat's tool policy is not enforced")
	}
	rows, err := r.mcpRowsForDelivery(ctx, workspaceID, false, 0)
	if err != nil {
		return fmt.Errorf("grok-native MCP servers: %w", err)
	}
	if len(rows) > 0 {
		select {
		case events <- Event{Type: EventTypeMcpServers, McpServers: codexMcpStates(rows)}:
		case <-ctx.Done():
		}
	}
	env, err := r.launchEnvEntries(provider)
	if err != nil {
		return err
	}
	argv := memScopeFrom(ctx).Wrap(append([]string{command[0]}, args...))
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), scratchEnvFrom(ctx)...)
	cmd.Env = append(cmd.Env, taskEnv...)
	cmd.Env = append(cmd.Env, env...)
	prompt, _ = r.attachmentsFor(ctx, provider, prompt, false, events)
	cmd.Stdin = strings.NewReader(prompt)
	// Wait concurrently with reading: WaitDelay can then bound descendants that
	// inherit stdout/stderr even after the CLI has exited. Our own pipe closes
	// only once exec has drained output, preserving the final result.
	cmd.Stderr = io.Discard
	cmd.WaitDelay = 2 * time.Second
	stdout, writer := io.Pipe()
	cmd.Stdout = writer
	defer stdout.Close()
	if err = cmd.Start(); err != nil {
		writer.Close()
		return fmt.Errorf("grok-native start: %w", err)
	}
	waited := make(chan error, 1)
	crash.Go("taskrunner.grok.wait", func() {
		waitErr := fmt.Errorf("grok-native: CLI wait interrupted")
		defer func() { writer.Close(); waited <- waitErr }()
		waitErr = cmd.Wait()
	})
	send := func(e Event) {
		select {
		case events <- e:
		case <-ctx.Done():
		}
	}
	send(Event{Type: EventTypePermissionModeChanged, Text: mode})
	scan := bufio.NewScanner(stdout)
	scan.Buffer(make([]byte, 64*1024), 8*1024*1024)
	var result *grokStreamEvent
	var streamErr error
	reportedModel := ""
	for scan.Scan() {
		var e grokStreamEvent
		if err = json.Unmarshal(scan.Bytes(), &e); err != nil {
			streamErr = fmt.Errorf("grok-native: malformed stream event")
			break
		}
		if result != nil {
			streamErr = fmt.Errorf("grok-native: event after terminal result")
			break
		}
		if e.SessionID != "" {
			r.keepSessionHandle(chatID, provider, e.SessionID)
		}
		switch e.Type {
		case "system":
			if e.Model != "" && e.Model != "unknown" {
				reportedModel = e.Model
			}
		case "assistant":
			for _, b := range e.Message.Content {
				if b.Type == "text" {
					send(Event{Type: EventTypeText, Text: b.Text})
				}
			}
		case "thinking":
			if e.Subtype == "delta" {
				send(Event{Type: EventTypeThinking, Text: e.Text})
			}
		case "tool_call":
			f := e.ToolCall.Function
			out := Event{Type: EventTypeToolCall, ToolCallID: e.CallID, ToolName: f.Name, ToolStatus: ToolStatusRunning}
			if json.Valid([]byte(f.Arguments)) {
				out.ToolInput = json.RawMessage(f.Arguments)
			}
			if e.Subtype == "completed" {
				out.ToolStatus = ToolStatusSuccess
				if b, ok := f.Result["error"]; ok {
					out.ToolStatus = ToolStatusFailure
					out.ToolResult = b
				} else if b, ok := f.Result["success"]; ok {
					out.ToolResult = b
				}
			}
			send(out)
		case "result":
			result = &e
		}
	}
	if streamErr == nil && scan.Err() != nil {
		streamErr = fmt.Errorf("grok-native: read stream: %w", scan.Err())
	}
	if streamErr != nil {
		stdout.Close()
		_ = cmd.Process.Kill()
	}
	waitErr := <-waited
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if streamErr != nil {
		return streamErr
	}
	if waitErr != nil {
		// Do not surface raw stderr: the CLI can echo prompts and credentials.
		return fmt.Errorf("grok-native: CLI failed: %w", waitErr)
	}
	if result == nil {
		return fmt.Errorf("grok-native: CLI exited without a result")
	}
	if result.IsError || strings.HasPrefix(result.Subtype, "error") {
		return fmt.Errorf("grok-native: CLI reported an unsuccessful result")
	}
	u := Usage{Source: UsageSourceNotReported}
	if result.Usage != nil {
		g := result.Usage
		u = Usage{Source: UsageSourceGrokResult, Input: g.Input, CachedInput: g.CachedInput, CacheWrite: g.CacheWrite, Output: g.Output, Reasoning: g.Reasoning}
		if reportedModel != "" {
			u.Model = &reportedModel
		}
	}
	r.sendUsage(ctx, events, u)
	send(Event{Type: EventTypeDone, StopReason: "end_turn"})
	return nil
}
