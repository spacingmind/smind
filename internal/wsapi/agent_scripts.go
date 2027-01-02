package wsapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"slices"

	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/terminal"
)

// Dev scripts (#1776): named commands from the workspace, started as terminals
// in a task's worktree. There is no method here that writes one: that is
// workspace.setScripts, which agents cannot call.

// agentScriptView never carries the command, like the setup scripts.
type agentScriptView struct {
	Name    string `json:"name"`
	Service bool   `json:"service"`
	Running bool   `json:"running"`
	Port    int    `json:"port,omitempty"`
	// TerminalID is left out for an agent when a person started the script.
	TerminalID string `json:"terminalId,omitempty"`
}

// running is taskID's live session for the script name.
func (h *agentTerminals) running(taskID int64, name string) (terminal.SessionStatus, bool) {
	list := h.terms.List(taskID)
	i := slices.IndexFunc(list, func(s terminal.SessionStatus) bool {
		return s.Script == name && s.Status == terminal.StatusRunning
	})
	if i < 0 {
		return terminal.SessionStatus{}, false
	}
	return list[i], true
}

func (h *agentTerminals) view(rc *requestContext, taskID int64, s store.DevScript) agentScriptView {
	v := agentScriptView{Name: s.Name, Service: s.Service}
	if st, ok := h.running(taskID, s.Name); ok {
		v.Running, v.Port = true, st.Port
		if !rc.runScoped || st.ByAgent {
			v.TerminalID = st.ID
		}
	}
	return v
}

func (h *agentTerminals) scripts(method string, t store.Task) ([]store.DevScript, error) {
	ws, err := h.wm.GetWorkspace(t.WorkspaceID)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", method, err)
	}
	return ws.DevScripts, nil
}

func (h *agentTerminals) scriptList(_ context.Context, rc *requestContext, raw json.RawMessage) (any, error) {
	const method = "agentScript.list"
	p, err := h.params(rc, method, raw)
	if err != nil {
		return nil, err
	}
	t, err := h.task(rc, method, p.TaskID)
	if err != nil {
		return nil, err
	}
	list, err := h.scripts(method, t)
	if err != nil {
		return nil, err
	}
	out := []agentScriptView{}
	for _, s := range list {
		out = append(out, h.view(rc, t.ID, s))
	}
	return map[string]any{"scripts": out}, nil
}

func (h *agentTerminals) scriptStart(_ context.Context, rc *requestContext, raw json.RawMessage) (any, error) {
	const method = "agentScript.start"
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
	// A script runs the repository's own code, so a fork PR's task waits for a
	// person, as its setup script does.
	if scoped && t.UntrustedSource {
		return nil, forbidden(method + ": this task comes from an untrusted source; a person starts its scripts")
	}
	list, err := h.scripts(method, t)
	if err != nil {
		return nil, err
	}
	i := slices.IndexFunc(list, func(s store.DevScript) bool { return s.Name == p.Name })
	if i < 0 {
		return nil, fmt.Errorf("%s: the workspace has no script %q", method, p.Name)
	}
	script := list[i]

	h.startMu.Lock()
	defer h.startMu.Unlock()
	if _, ok := h.running(t.ID, script.Name); ok {
		return h.view(rc, t.ID, script), nil
	}
	sh, err := h.wm.ScriptShell()
	if err != nil {
		return nil, fmt.Errorf("%s: %w", method, err)
	}
	info := terminal.Info{Title: script.Name, Script: script.Name, ByAgent: scoped}
	env := sessionEnv(t, scoped)
	if script.Service {
		if info.Port, err = h.freePort(); err != nil {
			return nil, fmt.Errorf("%s: %w", method, err)
		}
		// Last wins, so this replaces the task's own SMIND_PORT.
		env = append(env, fmt.Sprintf("SMIND_PORT=%d", info.Port))
	}
	if _, err := h.terms.Spawn(t.ID, *t.WorktreePath, []string{sh, "-c", script.Command}, info, env...); err != nil {
		return nil, fmt.Errorf("%s: %w", method, err)
	}
	return h.view(rc, t.ID, script), nil
}

// freePort asks the system for a port no task and no running service holds.
func (h *agentTerminals) freePort() (int, error) {
	taken, err := h.db.ListLivePorts()
	if err != nil {
		return 0, err
	}
	services := h.terms.RunningPorts()
	for range 20 {
		l, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			return 0, err
		}
		port := l.Addr().(*net.TCPAddr).Port
		_ = l.Close()
		if !taken[port] && !services[port] {
			return port, nil
		}
	}
	return 0, fmt.Errorf("no free port")
}

func (h *agentTerminals) scriptStop(_ context.Context, rc *requestContext, raw json.RawMessage) (any, error) {
	const method = "agentScript.stop"
	p, err := h.params(rc, method, raw)
	if err != nil {
		return nil, err
	}
	t, err := h.task(rc, method, p.TaskID)
	if err != nil {
		return nil, err
	}
	st, ok := h.running(t.ID, p.Name)
	if ok {
		if err := h.terms.Close(st.ID); err != nil {
			return nil, fmt.Errorf("%s: %w", method, err)
		}
	}
	return map[string]any{"stopped": ok}, nil
}
