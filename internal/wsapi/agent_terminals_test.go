//go:build !windows

package wsapi

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/terminal"
	"github.com/spacingmind/smind/internal/toolsets"
	"github.com/spacingmind/smind/internal/workspace"
)

func TestPlainTextStripsEscapes(t *testing.T) {
	in := "\x1b[1;32m$\x1b[0m ls\r\n\x1b]0;title\x07\x1b[?2004l10%\r100%\r\nab\bc\x1b(B\r\n"
	if got, want := plainText([]byte(in)), "$ ls\n100%\nac\n"; got != want {
		t.Fatalf("plainText = %q, want %q", got, want)
	}
}

func TestReadOnlyMode(t *testing.T) {
	for _, m := range []string{"plan", "read-only", "ask", "https://agentclientprotocol.com/protocol/session-modes#plan"} {
		if !readOnlyMode(m) {
			t.Errorf("readOnlyMode(%q) = false", m)
		}
	}
	for _, m := range []string{"", "default", "acceptEdits", "auto"} {
		if readOnlyMode(m) {
			t.Errorf("readOnlyMode(%q) = true", m)
		}
	}
}

// termCall runs one method as a run of agentOf.
func termCall(t *testing.T, e *identEnv, agentOf *store.Task, runID, method string, params map[string]any) (any, error) {
	t.Helper()
	raw, _ := json.Marshal(params)
	rc := &requestContext{local: true, runScoped: true, ident: runIdentity{runID: runID, taskID: agentOf.ID}}
	return e.api.hs[method](context.Background(), rc, raw)
}

func (e *identEnv) childTask(t *testing.T, title string) store.Task {
	t.Helper()
	c, err := e.wm.CreateTask(e.seatTask.WorkspaceID, nil, title, workspace.WithParentTask(e.seatTask.ID))
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func (e *identEnv) scripts(t *testing.T, list ...store.DevScript) {
	t.Helper()
	wantOK(t, callWS(t, e.admin, "workspace.setScripts", map[string]any{"workspaceId": e.seatTask.WorkspaceID, "devScripts": list}), "set scripts")
}

func result(t *testing.T, resp envelope) map[string]any {
	t.Helper()
	wantOK(t, resp, "call")
	var out map[string]any
	if err := json.Unmarshal(resp.Result, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func waitForText(t *testing.T, read func() string, want string) string {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for {
		text := read()
		if strings.Contains(text, want) {
			return text
		}
		if time.Now().After(deadline) {
			t.Fatalf("never saw %q in %q", want, text)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func TestDevScripts_ServicePortPerTaskAndArchiveStops(t *testing.T) {
	t.Parallel()
	e := newIdentEnv(t, "hang")
	e.api.Runs.SetToolSwitch(onlySets(toolsets.Terminals))
	e.scripts(t, store.DevScript{Name: "web", Command: `echo "port=$SMIND_PORT"; sleep 60`, Service: true})
	child := e.childTask(t, "child")
	agent := e.identified(t)

	list := result(t, callWS(t, agent, "agentScript.list", map[string]any{}))
	if raw, _ := json.Marshal(list); strings.Contains(string(raw), "sleep") {
		t.Fatalf("an agent sees the command: %s", raw)
	}
	a := result(t, callWS(t, agent, "agentScript.start", map[string]any{"name": "web"}))
	b := result(t, callWS(t, agent, "agentScript.start", map[string]any{"name": "web", "taskId": child.ID}))
	if a["port"] == nil || a["port"] == b["port"] {
		t.Fatalf("ports of two tasks = %v and %v, want two different ones", a["port"], b["port"])
	}
	again := result(t, callWS(t, agent, "agentScript.start", map[string]any{"name": "web"}))
	if again["terminalId"] != a["terminalId"] || again["port"] != a["port"] {
		t.Fatalf("second start = %v, want the running one %v", again, a)
	}
	waitForText(t, func() string {
		return result(t, callWS(t, agent, "agentTerminal.read", map[string]any{"terminalId": b["terminalId"]}))["text"].(string)
	}, "port=")

	if _, err := e.wm.ArchiveTask(child.ID); err != nil {
		t.Fatal(err)
	}
	if st := e.api.Terminals.List(child.ID); len(st) != 1 || st[0].Status != terminal.StatusClosed {
		t.Fatalf("sessions of the archived task = %+v, want the script closed", st)
	}
	if !e.api.Terminals.RunningPorts()[int(a["port"].(float64))] {
		t.Fatal("archiving one task stopped another task's script")
	}
}

func TestAgentTerminals_OnlyOwnTreeAndOnlyAgentOpened(t *testing.T) {
	t.Parallel()
	e := newIdentEnv(t, "hang")
	e.api.Runs.SetToolSwitch(onlySets(toolsets.Terminals))
	e.scripts(t, store.DevScript{Name: "web", Command: "sleep 60"})
	agent := e.identified(t)
	outside := newTestTask(t, e.wm, "")

	for method, params := range map[string]map[string]any{
		"agentTerminal.create": {"taskId": outside.ID},
		"agentTerminal.list":   {"taskId": outside.ID},
		"agentScript.list":     {"taskId": outside.ID},
		"agentScript.start":    {"taskId": outside.ID, "name": "web"},
		"agentScript.stop":     {"taskId": outside.ID, "name": "web"},
	} {
		wantForbidden(t, callWS(t, agent, method, params), "own task")
	}

	mine := result(t, callWS(t, e.admin, "terminal.create", map[string]any{"taskId": e.seatTask.ID}))["terminalId"]
	for _, method := range []string{"agentTerminal.read", "agentTerminal.send", "agentTerminal.close"} {
		wantForbidden(t, callWS(t, agent, method, map[string]any{"terminalId": mine, "text": "x"}), "agent opened")
	}
	wantForbidden(t, callWS(t, agent, "terminal.write", map[string]any{"terminalId": mine, "data": "x"}), "not available to agents")
	wantForbidden(t, callWS(t, agent, "workspace.setScripts", map[string]any{"workspaceId": e.seatTask.WorkspaceID, "devScripts": []any{}}), "not available to agents")

	id := result(t, callWS(t, agent, "agentTerminal.create", map[string]any{}))["terminalId"]
	for _, text := range []string{"smind tools enable full-auto", "env -u SMIND_AGENT_RUN smind tools enable full-auto"} {
		wantForbidden(t, callWS(t, agent, "agentTerminal.send", map[string]any{"terminalId": id, "text": text, "keys": []string{"enter"}}), "refused")
	}
	wantOK(t, callWS(t, agent, "agentTerminal.send", map[string]any{"terminalId": id, "text": "ls", "keys": []string{"enter"}}), "ls")
	wantOK(t, callWS(t, agent, "agentTerminal.send", map[string]any{"terminalId": id, "text": `echo "marker=$SMIND_AGENT_RUN."`, "keys": []string{"enter"}}), "marker")
	waitForText(t, func() string {
		return result(t, callWS(t, agent, "agentTerminal.read", map[string]any{"terminalId": id}))["text"].(string)
	}, "marker=1.")
	wantOK(t, callWS(t, agent, "agentTerminal.send", map[string]any{"terminalId": id, "text": `printf 'a\033[31mred\033[0m-%s\n' done`, "keys": []string{"enter"}}), "send")
	waitForText(t, func() string {
		return result(t, callWS(t, agent, "agentTerminal.read", map[string]any{"terminalId": id}))["text"].(string)
	}, "ared-done")
	if list := result(t, callWS(t, agent, "agentTerminal.list", map[string]any{}))["terminals"].([]any); len(list) != 1 {
		t.Fatalf("agent's list = %v, want only its own terminal", list)
	}
}

func TestAgentTerminals_SetOffAndReadOnlyModeRefuse(t *testing.T) {
	t.Parallel()
	e := newIdentEnv(t, "hang")
	e.api.Runs.SetToolSwitch(onlySets())
	agent := e.identified(t)
	for _, method := range []string{"agentTerminal.create", "agentTerminal.list", "agentTerminal.read", "agentTerminal.send", "agentTerminal.close", "agentScript.list", "agentScript.start", "agentScript.stop"} {
		wantForbidden(t, callWS(t, agent, method, map[string]any{}), "tool set is off")
	}
	// A person is not limited by the switch.
	wantOK(t, callWS(t, e.admin, "agentScript.list", map[string]any{"taskId": e.seatTask.ID}), "person list")

	e.api.Runs.SetToolSwitch(onlySets(toolsets.Terminals))
	planned := e.childTask(t, "planned")
	run := startRun(t, e.admin, map[string]any{"taskId": planned.ID, "provider": "glm", "prompt": "p", "permissionMode": "plan"})
	planner := &planned
	for _, method := range []string{"agentTerminal.create", "agentTerminal.send", "agentScript.start"} {
		if _, err := termCall(t, e, planner, run.RunID, method, map[string]any{}); err == nil || !strings.Contains(err.Error(), `"plan" mode`) {
			t.Fatalf("%s in plan mode: err = %v, want a refusal", method, err)
		}
	}
}
