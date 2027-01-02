package main

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/spacingmind/smind/internal/automation"
	"github.com/spacingmind/smind/internal/runs"
	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/taskrunner"
	"github.com/spacingmind/smind/internal/toolsets"
	"github.com/spacingmind/smind/internal/wsclient"
)

type scheduleEnv struct {
	*starterEnv
	cs    *mcp.ClientSession
	task  store.Task
	runID string
	eng   *automation.Engine
}

// newScheduleEnv starts an agent run in mode (held until release) with the real
// engine and starter, and an MCP session identified as that run.
func newScheduleEnv(t *testing.T, mode string) *scheduleEnv {
	t.Helper()
	e := newStarterEnv(t)
	// The daemon's limits are read from config.yaml under SMIND_HOME.
	t.Setenv("SMIND_HOME", t.TempDir())
	eng := automation.New(automation.Deps{Store: e.st, Starter: e.starter, Memory: automation.Memory{Home: t.TempDir()},
		Config: func() automation.Config { return automation.Config{Enabled: true, Limits: *e.lim} }})
	e.api.SetAutomations(eng)
	e.reg.SetOnAutomationDelivered(func(auditID, taskID int64, runID string) { _ = e.st.SetAutomationAuditTask(auditID, taskID, runID) })
	srv := httptest.NewServer(e.api.Handler)
	t.Cleanup(srv.Close)

	task, err := e.starter.wm.CreateTask(e.ws.ID, nil, "seat")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(*task.WorktreePath, "scenario"), []byte("hold"), 0o644); err != nil {
		t.Fatal(err)
	}
	runID, err := e.reg.Start(context.Background(), e.starter.wm, e.starter.runner, task.ID, 0, taskrunner.ProviderGLM, "seat",
		taskrunner.PermissionSettings{Mode: mode}, "")
	if err != nil {
		t.Fatal(err)
	}
	client, err := wsclient.Dial(context.Background(), strings.TrimPrefix(srv.URL, "http://"), "tok")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = client.Close() })
	if err := client.Call(context.Background(), "session.identify", map[string]any{"runId": runID}, nil); err != nil {
		t.Fatal(err)
	}
	t1, t2 := mcp.NewInMemoryTransports()
	if _, err := newMCPServer(client).Connect(context.Background(), t1, nil); err != nil {
		t.Fatal(err)
	}
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "v0"}, nil).Connect(context.Background(), t2, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cs.Close() })
	return &scheduleEnv{starterEnv: e, cs: cs, task: task, runID: runID, eng: eng}
}

// tool calls an MCP tool and returns its JSON result and error text.
func (e *scheduleEnv) tool(t *testing.T, name string, args map[string]any) (out map[string]any, errText string) {
	t.Helper()
	res, err := e.cs.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatal(err)
	}
	text := res.Content[0].(*mcp.TextContent).Text
	if res.IsError {
		return nil, text
	}
	if err := json.Unmarshal([]byte(text), &out); err != nil {
		t.Fatalf("%s: %v: %s", name, err, text)
	}
	return out, ""
}

func (e *scheduleEnv) must(t *testing.T, name string, args map[string]any) map[string]any {
	t.Helper()
	out, errText := e.tool(t, name, args)
	if errText != "" {
		t.Fatalf("%s: %s", name, errText)
	}
	return out
}

func TestMCPSchedule_CreateThenRunOnceStartsARun(t *testing.T) {
	e := newScheduleEnv(t, "default")
	sched := e.must(t, "schedule_create", map[string]any{"name": "nightly", "prompt": "say hi", "everyMinutes": 60})
	if sched["cron"] != "0 */1 * * *" || sched["state"] != "active" {
		t.Fatalf("schedule = %v", sched)
	}
	row := e.must(t, "schedule_run", map[string]any{"id": sched["id"]})
	if row["decision"] != store.AuditFire || row["runId"] == "" {
		t.Fatalf("run once = %v", row)
	}
	taskID := int64(row["taskId"].(float64))
	task, err := e.st.GetTask(taskID)
	if err != nil || task.WorkspaceID != e.ws.ID || taskID == e.task.ID {
		t.Fatalf("task = %+v, %v", task, err)
	}
	run, err := e.st.GetRun(row["runId"].(string))
	if err != nil || run.PermissionMode != "default" || run.Provider != string(taskrunner.ProviderGLM) {
		t.Fatalf("run = %+v, %v", run, err)
	}
	if logs := e.must(t, "schedule_logs", map[string]any{"id": sched["id"]}); len(logs["rows"].([]any)) != 1 {
		t.Fatalf("logs = %v", logs)
	}
}

func TestMCPSchedule_HeartbeatInAutoApprovingChatNeedsFullAuto(t *testing.T) {
	e := newScheduleEnv(t, "bypass_permissions")
	fullAuto := false
	e.reg.SetToolSwitch(func(id string) bool { return id != toolsets.FullAuto || fullAuto })
	args := map[string]any{"name": "beat", "prompt": "check ci", "everyMinutes": 5}
	for _, name := range []string{"heartbeat_create", "schedule_create"} {
		if _, errText := e.tool(t, name, args); !strings.Contains(errText, "smind tools enable full-auto") {
			t.Fatalf("%s with full-auto off: %q", name, errText)
		}
	}
	fullAuto = true
	beat := e.must(t, "heartbeat_create", args)
	if beat["kind"] != "heartbeat" {
		t.Fatalf("heartbeat = %v", beat)
	}
	// The chat is busy, so the prompt queues; it is delivered when the run ends.
	if row := e.must(t, "schedule_run", map[string]any{"id": beat["id"]}); row["decision"] != store.AuditFire || row["outcome"] != "" {
		t.Fatalf("run once = %v", row)
	}
	// Turned off while it waited: checked again, so it is not delivered.
	fullAuto = false
	if err := os.WriteFile(filepath.Join(*e.task.WorktreePath, "release"), []byte("go"), 0o644); err != nil {
		t.Fatal(err)
	}
	id := int64(beat["id"].(float64))
	waitCond(t, "queued heartbeat was not refused", func() bool {
		rows, _ := e.st.ListAutomationAudit(id, 10, 0)
		return len(rows) == 1 && rows[0].Outcome == "start_failed"
	})
	if n := len(e.reg.ListTaskHistory(e.task.ID)); n != 1 {
		t.Fatalf("runs = %d, want only the seat's", n)
	}
	// On again: the next firing runs in the chat.
	fullAuto = true
	// The seat run has ended, and with it its MCP connection: fire as the engine.
	if row, err := e.eng.Fire(context.Background(), id); err != nil || row.Decision != store.AuditFire || row.Outcome != "" {
		t.Fatalf("second run = %+v, %v", row, err)
	}
	waitCond(t, "heartbeat did not run", func() bool {
		for _, h := range e.reg.ListTaskHistory(e.task.ID) {
			if h.ID != e.runID && h.PermissionMode == "bypass_permissions" && h.Status != runs.StatusError {
				return true
			}
		}
		return false
	})
}
