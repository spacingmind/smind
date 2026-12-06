package runs

import (
	"encoding/json"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/spacingmind/smind/internal/taskrunner"
)

// progressKind classifies a tool call for the no-progress loop detector.
type progressKind uint8

const (
	progressReadCommand progressKind = iota
	progressWrite
	progressDispatch
)

type toolCallTarget struct {
	key  string
	kind progressKind
	at   time.Time
}

const (
	// noProgressRepeatCount is how many identical read/command tool calls in a row
	// count as a busy-wait loop. Kept small so a real loop is caught quickly but a
	// single long-running command (one tool call) is never flagged.
	noProgressRepeatCount = 3
	// noProgressWindow is how many recent distinct tool calls the detector keeps.
	noProgressWindow = 8
)

// noProgressLoop reports whether a running run looks stuck in a busy-wait loop:
// the last noProgressRepeatCount distinct tool calls all targeted the same
// read/command (same tool name and input), with no file write and no child
// dispatch among them, and that repeat streak has lasted at least threshold.
// The duration is measured from the first call of the current repeat streak, or
// from the last progress event (a file write or a child dispatch), whichever is
// later -- never from the run start. A single long-running command is one tool
// call and is never a loop.
//
// "Meaningful progress" is a new tool target, a file write, or a child dispatch;
// repeating the same read/command is not. This is intentionally simple.
func noProgressLoop(recent []toolCallTarget, now time.Time, threshold time.Duration) bool {
	if threshold <= 0 || len(recent) < noProgressRepeatCount {
		return false
	}
	tail := recent[len(recent)-noProgressRepeatCount:]
	first := tail[0]
	if first.kind != progressReadCommand || first.key == "" {
		return false
	}
	for _, t := range tail[1:] {
		if t.kind != progressReadCommand || t.key != first.key {
			return false
		}
	}
	anchor := streakStart(recent)
	if p := lastProgressEventAt(recent); p.After(anchor) {
		anchor = p
	}
	return now.Sub(anchor) >= threshold
}

// streakStart returns the time of the first call in the current trailing
// repeat streak (the same read/command target as the last call).
func streakStart(recent []toolCallTarget) time.Time {
	last := recent[len(recent)-1]
	i := len(recent) - 1
	for i > 0 {
		prev := recent[i-1]
		if prev.kind != progressReadCommand || prev.key != last.key {
			break
		}
		i--
	}
	return recent[i].at
}

// lastProgressEventAt returns the time of the most recent file write or child
// dispatch in recent, or the zero time if there is none.
func lastProgressEventAt(recent []toolCallTarget) time.Time {
	var t time.Time
	for _, c := range recent {
		if c.kind == progressWrite || c.kind == progressDispatch {
			t = c.at
		}
	}
	return t
}

func noteToolProgressTarget(recent []toolCallTarget, e taskrunner.Event, now time.Time) []toolCallTarget {
	if e.Type != taskrunner.EventTypeToolCall || e.ToolCallID == "" {
		return recent
	}
	// Count each distinct tool call once (the first event seen for it).
	// record() also dedupes by toolCallID; this guard keeps the helper safe
	// when called directly.
	name := strings.ToLower(strings.TrimSpace(e.ToolName))
	if name == "" {
		return recent
	}
	kind := classifyProgressKind(name)
	key := name + "\x00" + toolInputKey(e.ToolInput)
	recent = append(recent, toolCallTarget{key: key, kind: kind, at: now})
	if len(recent) > noProgressWindow {
		recent = append([]toolCallTarget(nil), recent[len(recent)-noProgressWindow:]...)
	}
	return recent
}

func classifyProgressKind(name string) progressKind {
	if isChildDispatchTool(name) {
		return progressDispatch
	}
	if isWriteTool(name) {
		return progressWrite
	}
	return progressReadCommand
}

func isChildDispatchTool(name string) bool {
	name = strings.ToLower(strings.TrimSpace(name))
	if name == "" {
		return false
	}
	// MCP tool names arrive as mcp__<server>__<tool> or plain names.
	if strings.HasSuffix(name, "__task_send") || strings.HasSuffix(name, "__task_new") {
		return true
	}
	switch name {
	case "task_send", "task_new":
		return true
	}
	return false
}

func isWriteTool(name string) bool {
	name = strings.ToLower(strings.TrimSpace(name))
	switch name {
	case "write", "edit", "multiedit", "apply_patch", "patch", "notebookedit",
		"create", "delete", "move", "rename", "mkdir":
		return true
	}
	// Common MCP-prefixed write-like names (best effort; keep simple).
	if strings.HasSuffix(name, "__write") || strings.HasSuffix(name, "__edit") ||
		strings.HasSuffix(name, "__apply_patch") || strings.HasSuffix(name, "__patch") {
		return true
	}
	return false
}

// toolInputKey normalizes a tool input for equality checks. It keeps the
// meaningful payload (command/path) but bounds size so a huge input does not
// bloat memory.
func toolInputKey(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	// Try to extract common fields that identify the target.
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err == nil {
		// Prefer the most specific target-like fields.
		for _, k := range []string{"command", "cmd", "file_path", "path", "filePath", "query", "pattern", "url", "prompt"} {
			if v, ok := m[k]; ok {
				if s, ok := v.(string); ok && s != "" {
					return k + "=" + clipProgress(s, 512)
				}
			}
		}
	}
	s := string(raw)
	return clipProgress(s, 512)
}

func clipProgress(s string, max int) string {
	if len(s) <= max {
		return s
	}
	// Cut at a rune boundary.
	for max > 0 && !utf8.RuneStart(s[max]) {
		max--
	}
	return s[:max]
}

// waitingDecision reports whether a finished run's final assistant text signals
// that the turn ended waiting for a decision rather than completing work:
// either a leading fenced JSON handoff with status "blocked", or a trailing
// question. It is intentionally conservative and only applies to done runs.
func waitingDecision(events []Event) bool {
	text := strings.TrimSpace(lastAssistantText(events))
	if text == "" {
		return false
	}
	if blocked, ok := leadingHandoffBlocked(text); ok {
		return blocked
	}
	return hasTrailingQuestion(text)
}

func lastAssistantText(events []Event) string {
	// Prefer the last text event; fall back to concatenating text events.
	last := ""
	for _, e := range events {
		if e.Type == taskrunner.EventTypeText && strings.TrimSpace(e.Text) != "" {
			last = e.Text
		}
	}
	return last
}

// leadingHandoffBlocked reports whether text starts with a fenced json block
// whose status is "blocked". The bool is false, false when there is no valid
// leading handoff block.
func leadingHandoffBlocked(text string) (blocked bool, ok bool) {
	pre, block, _, found := splitJSONBlock(text)
	if !found {
		return false, false
	}
	// Only treat it as a handoff when the block is at the start (allowing
	// whitespace / a short preamble is not intended; keep strict).
	if strings.TrimSpace(pre) != "" {
		return false, false
	}
	// Extract the JSON body from the fence.
	body := block
	body = strings.TrimPrefix(body, "```json")
	body = strings.TrimSuffix(body, "```")
	body = strings.TrimSpace(body)
	var v struct {
		Status string `json:"status"`
	}
	if err := json.Unmarshal([]byte(body), &v); err != nil {
		return false, false
	}
	status := strings.ToLower(strings.TrimSpace(v.Status))
	if status == "" {
		return false, false
	}
	return status == "blocked", true
}

func hasTrailingQuestion(text string) bool {
	// Ignore trailing whitespace and closing fences/quotes.
	s := strings.TrimRightFunc(text, unicode.IsSpace)
	s = strings.TrimRight(s, "`\"'")
	s = strings.TrimRightFunc(s, unicode.IsSpace)
	if s == "" {
		return false
	}
	r, _ := utf8.DecodeLastRuneInString(s)
	return r == '?'
}

func isOrchestratorWake(prompt, origin string) bool {
	if strings.EqualFold(strings.TrimSpace(origin), "orchestrator") {
		return true
	}
	return strings.Contains(prompt, "[child event]")
}

func hasChildDispatch(events []Event) bool {
	for _, e := range events {
		if e.Type != taskrunner.EventTypeToolCall {
			continue
		}
		if classifyProgressKind(strings.ToLower(strings.TrimSpace(e.ToolName))) == progressDispatch {
			return true
		}
	}
	return false
}
