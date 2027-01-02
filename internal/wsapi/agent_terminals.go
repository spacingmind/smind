package wsapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"regexp"
	"strings"
	"sync"

	"github.com/spacingmind/smind/internal/config"
	"github.com/spacingmind/smind/internal/permpolicy"
	"github.com/spacingmind/smind/internal/runs"
	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/taskrunner"
	"github.com/spacingmind/smind/internal/terminal"
	"github.com/spacingmind/smind/internal/toolsets"
	"github.com/spacingmind/smind/internal/workspace"
)

// agentTerminal.* and agentScript.* (#1776). A run-scoped caller needs the
// terminals set on, reaches only its own task tree, and only sessions an agent
// opened; a terminal a person opened is never readable or writable. A person
// (an unscoped connection) has none of these limits.
type agentTerminals struct {
	wm    *workspace.Manager
	db    *store.Store
	runs  *runs.Registry
	terms *terminal.Registry
	// startMu makes "start unless running" and the port pick one step.
	startMu sync.Mutex
}

func addAgentTerminalMethods(hs map[string]handlerFunc, h *agentTerminals) {
	hs["agentTerminal.create"] = h.create
	hs["agentTerminal.list"] = h.list
	hs["agentTerminal.read"] = h.read
	hs["agentTerminal.send"] = h.send
	hs["agentTerminal.close"] = h.close
	hs["agentScript.list"] = h.scriptList
	hs["agentScript.start"] = h.scriptStart
	hs["agentScript.stop"] = h.scriptStop
}

// sessionEnv marks a session an agent opened as an agent run, so the CLI
// refuses its human-only commands there.
func sessionEnv(t store.Task, byAgent bool) []string {
	env := workspace.TaskEnv(t)
	if byAgent {
		env = append(env, taskrunner.AgentRunEnv+"=1")
	}
	return env
}

// floorHit refuses typed text that the floor would not let a Bash command run
// unasked. A drift guard, not a sandbox: split or indirect input gets past it.
func floorHit(text, worktree, runID string) error {
	home, _ := os.UserHomeDir()
	smindHome := config.Dir()
	if h, ok := permpolicy.ContractCommandFloor(permpolicy.Request{Tool: "Bash", Command: text, Cwd: worktree, Worktree: worktree, RunID: runID, Home: home, SmindHome: smindHome}); ok {
		return forbidden("agentTerminal.send: refused, " + h.Reason + "; run it with your own shell tool, which can ask")
	}
	return nil
}

// closeAgentAndScriptTerminals ends what would outlive an archived task: its
// dev scripts and the terminals agents opened. A person's own shells stay.
func closeAgentAndScriptTerminals(terms *terminal.Registry, taskID int64) {
	if terms == nil {
		return
	}
	for _, s := range terms.List(taskID) {
		if s.Script != "" || s.ByAgent {
			_ = terms.Close(s.ID)
		}
	}
}

type agentTerminalParams struct {
	TaskID     int64    `json:"taskId"`
	TerminalID string   `json:"terminalId"`
	Title      string   `json:"title"`
	Name       string   `json:"name"`
	Text       string   `json:"text"`
	Keys       []string `json:"keys"`
	Lines      int      `json:"lines"`
}

// params decodes the request and applies the set switch.
func (h *agentTerminals) params(rc *requestContext, method string, raw json.RawMessage) (agentTerminalParams, error) {
	var p agentTerminalParams
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &p); err != nil {
			return p, &rpcCodeError{code: codeInvalid, msg: method + ": invalid params: " + err.Error()}
		}
	}
	if rc.runScoped && !h.runs.ToolOn(toolsets.Terminals) {
		return p, forbidden(method + ": the terminals tool set is off")
	}
	return p, nil
}

// task resolves the target task (an agent's own by default) and checks it is
// inside the caller's tree.
func (h *agentTerminals) task(rc *requestContext, method string, id int64) (store.Task, error) {
	ident, scoped := rc.ident, rc.runScoped
	if id == 0 && scoped {
		id = ident.taskID
	}
	if scoped && !taskInSubtree(h.db, ident.taskID, id) {
		return store.Task{}, forbidden(method + ": an agent reaches only its own task and the tasks below it")
	}
	t, err := h.wm.GetTask(id)
	if err != nil {
		return store.Task{}, fmt.Errorf("%s: %w", method, err)
	}
	return t, nil
}

// workTask is task for opening something: it needs a live worktree.
func (h *agentTerminals) workTask(rc *requestContext, method string, id int64) (store.Task, error) {
	t, err := h.task(rc, method, id)
	if err != nil {
		return t, err
	}
	if t.Status == "archived" || t.WorktreePath == nil {
		return t, fmt.Errorf("%s: task %d has no worktree", method, t.ID)
	}
	return t, nil
}

// mayType refuses a run in a read-only or plan mode. Providers prompt for an
// MCP call in some modes and not in others, so the daemon does not rely on it.
func (h *agentTerminals) mayType(rc *requestContext, method string) error {
	ident, scoped := rc.ident, rc.runScoped
	if !scoped {
		return nil
	}
	st, err := h.runs.State(ident.runID)
	if err != nil {
		return forbidden(method + ": your run has ended")
	}
	if readOnlyMode(st.PermissionMode) {
		return forbidden(fmt.Sprintf("%s: not available to a run in %q mode", method, st.PermissionMode))
	}
	return nil
}

// readOnlyMode matches the ids providers use for modes that do not run
// commands; some ACP agents use a URL ending in the name.
func readOnlyMode(mode string) bool {
	mode = strings.ToLower(mode[strings.LastIndexAny(mode, "#/")+1:])
	switch mode {
	case "plan", "read-only", "readonly", "read_only", "ask":
		return true
	}
	return false
}

// reachable is the session with id if the caller may read and type into it.
func (h *agentTerminals) reachable(rc *requestContext, method, id string) ([]byte, terminal.SessionStatus, error) {
	out, st, err := h.terms.Output(id)
	ident, scoped := rc.ident, rc.runScoped
	if scoped && (errors.Is(err, terminal.ErrNotFound) || (err == nil && (!st.ByAgent || !taskInSubtree(h.db, ident.taskID, st.TaskID)))) {
		return nil, st, forbidden(method + ": not a terminal an agent opened in your task tree")
	}
	if err != nil {
		return nil, st, fmt.Errorf("%s: %w", method, err)
	}
	return out, st, nil
}

type agentTerminalView struct {
	TerminalID string `json:"terminalId"`
	TaskID     int64  `json:"taskId"`
	Title      string `json:"title,omitempty"`
	Running    bool   `json:"running"`
	Port       int    `json:"port,omitempty"`
}

func terminalView(s terminal.SessionStatus) agentTerminalView {
	return agentTerminalView{TerminalID: s.ID, TaskID: s.TaskID, Title: s.Title, Running: s.Status == terminal.StatusRunning, Port: s.Port}
}

func (h *agentTerminals) create(_ context.Context, rc *requestContext, raw json.RawMessage) (any, error) {
	const method = "agentTerminal.create"
	p, err := h.params(rc, method, raw)
	if err != nil {
		return nil, err
	}
	if err := h.mayType(rc, method); err != nil {
		return nil, err
	}
	t, err := h.workTask(rc, method, p.TaskID)
	if err != nil {
		return nil, err
	}
	scoped := rc.runScoped
	id, err := h.terms.Spawn(t.ID, *t.WorktreePath, nil, terminal.Info{Title: p.Title, ByAgent: scoped}, sessionEnv(t, scoped)...)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", method, err)
	}
	return terminalCreateResult{TerminalID: id}, nil
}

func (h *agentTerminals) list(_ context.Context, rc *requestContext, raw json.RawMessage) (any, error) {
	const method = "agentTerminal.list"
	p, err := h.params(rc, method, raw)
	if err != nil {
		return nil, err
	}
	t, err := h.task(rc, method, p.TaskID)
	if err != nil {
		return nil, err
	}
	scoped := rc.runScoped
	out := []agentTerminalView{}
	for _, s := range h.terms.List(t.ID) {
		if !scoped || s.ByAgent {
			out = append(out, terminalView(s))
		}
	}
	return map[string]any{"terminals": out}, nil
}

const (
	defaultReadLines = 100
	maxReadLines     = 1000
	maxReadBytes     = 64 * 1024
)

func (h *agentTerminals) read(_ context.Context, rc *requestContext, raw json.RawMessage) (any, error) {
	const method = "agentTerminal.read"
	p, err := h.params(rc, method, raw)
	if err != nil {
		return nil, err
	}
	out, st, err := h.reachable(rc, method, p.TerminalID)
	if err != nil {
		return nil, err
	}
	n := p.Lines
	if n <= 0 {
		n = defaultReadLines
	}
	return map[string]any{"text": lastLines(plainText(out), min(n, maxReadLines)), "running": st.Status == terminal.StatusRunning}, nil
}

// escapeSeq matches CSI, OSC and the other string sequences, and two- or
// three-byte escapes.
var escapeSeq = regexp.MustCompile("\x1b(?:\\[[\\x30-\\x3f]*[\\x20-\\x2f]*[\\x40-\\x7e]|[\\]P^_][^\x07\x1b]*(?:\x07|\x1b\\\\)?|[\\x20-\\x2f]*[\\x30-\\x7e])")

// plainText is terminal output as a reader would see it, roughly: no escape
// sequences or control characters, and a line redrawn with CR or backspace
// keeps its last form. Cursor movement is not replayed.
func plainText(b []byte) string {
	lines := strings.Split(escapeSeq.ReplaceAllString(strings.ToValidUTF8(string(b), ""), ""), "\n")
	for i, line := range lines {
		line = strings.TrimRight(line, "\r")
		line = line[strings.LastIndexByte(line, '\r')+1:]
		out := make([]rune, 0, len(line))
		for _, r := range line {
			switch {
			case r == '\b':
				if len(out) > 0 {
					out = out[:len(out)-1]
				}
			case r == '\t' || r >= 0x20 && r != 0x7f:
				out = append(out, r)
			}
		}
		lines[i] = string(out)
	}
	return strings.Join(lines, "\n")
}

func lastLines(s string, n int) string {
	lines := strings.Split(strings.TrimRight(s, "\n "), "\n")
	s = strings.Join(lines[max(0, len(lines)-n):], "\n")
	if len(s) > maxReadBytes {
		s = strings.ToValidUTF8(s[len(s)-maxReadBytes:], "")
	}
	return s
}

var terminalKeys = map[string]string{
	"enter": "\r", "tab": "\t", "escape": "\x1b", "backspace": "\x7f",
	"up": "\x1b[A", "down": "\x1b[B", "right": "\x1b[C", "left": "\x1b[D",
	"ctrl-c": "\x03", "ctrl-d": "\x04", "ctrl-l": "\x0c", "ctrl-u": "\x15", "ctrl-z": "\x1a",
}

func (h *agentTerminals) send(_ context.Context, rc *requestContext, raw json.RawMessage) (any, error) {
	const method = "agentTerminal.send"
	p, err := h.params(rc, method, raw)
	if err != nil {
		return nil, err
	}
	if err := h.mayType(rc, method); err != nil {
		return nil, err
	}
	_, st, err := h.reachable(rc, method, p.TerminalID)
	if err != nil {
		return nil, err
	}
	if rc.runScoped && p.Text != "" {
		t, err := h.workTask(rc, method, st.TaskID)
		if err != nil {
			return nil, err
		}
		if err := floorHit(p.Text, *t.WorktreePath, rc.ident.runID); err != nil {
			return nil, err
		}
	}
	data := p.Text
	for _, k := range p.Keys {
		seq, ok := terminalKeys[strings.ToLower(k)]
		if !ok {
			return nil, &rpcCodeError{code: codeInvalid, msg: fmt.Sprintf("%s: unknown key %q", method, k)}
		}
		data += seq
	}
	if data == "" {
		return nil, &rpcCodeError{code: codeInvalid, msg: method + ": text or keys is required"}
	}
	if err := h.terms.Write(p.TerminalID, []byte(data)); err != nil {
		return nil, fmt.Errorf("%s: %w", method, err)
	}
	return struct{}{}, nil
}

func (h *agentTerminals) close(_ context.Context, rc *requestContext, raw json.RawMessage) (any, error) {
	const method = "agentTerminal.close"
	p, err := h.params(rc, method, raw)
	if err != nil {
		return nil, err
	}
	if _, _, err := h.reachable(rc, method, p.TerminalID); err != nil {
		return nil, err
	}
	if err := h.terms.Close(p.TerminalID); err != nil {
		return nil, fmt.Errorf("%s: %w", method, err)
	}
	return struct{}{}, nil
}
