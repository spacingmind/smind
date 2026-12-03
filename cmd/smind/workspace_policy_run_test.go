package main

import (
	"context"
	"strconv"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/spacingmind/smind/internal/store"
)

func TestRunStart_TrainsOnDataRefusedOutsideOpenSource(t *testing.T) {
	t.Run("mcp_task_send", func(t *testing.T) {
		env := newMCPSessionWithAgentArgs(t)
		client := dialTestClient(t, env.srvURL)
		var ws store.Workspace
		if err := client.Call(context.Background(), "workspace.create", map[string]any{"path": t.TempDir(), "title": "w", "routingPolicy": "hard"}, &ws); err != nil {
			t.Fatal(err)
		}
		var task store.Task
		if err := client.Call(context.Background(), "task.create", map[string]any{"workspaceId": ws.ID, "title": "t"}, &task); err != nil {
			t.Fatal(err)
		}
		var prof struct {
			ID int64 `json:"ID"`
		}
		if err := client.Call(context.Background(), "profile.create", map[string]any{"name": "oc-free", "provider": "glm", "trainsOnData": true}, &prof); err != nil {
			t.Fatal(err)
		}

		res, err := env.cs.CallTool(context.Background(), &mcp.CallToolParams{Name: "task_send", Arguments: map[string]any{
			"taskId": task.ID, "provider": "glm", "prompt": "hi", "profileId": prof.ID,
		}})
		if err != nil {
			if !strings.Contains(err.Error(), "workspace_policy") && !strings.Contains(err.Error(), "trains on request data") {
				t.Fatalf("err = %v", err)
			}
			return
		}
		if !res.IsError {
			t.Fatalf("expected error, got %+v", res)
		}
		msg := ""
		for _, c := range res.Content {
			if tc, ok := c.(*mcp.TextContent); ok {
				msg += tc.Text
			}
		}
		if !strings.Contains(msg, "workspace_policy") && !strings.Contains(msg, "trains on request data") {
			t.Fatalf("msg = %q", msg)
		}
	})

	t.Run("cli_task_send", func(t *testing.T) {
		home := t.TempDir()
		t.Setenv("SMIND_HOME", home)
		srvURL := newConfigOptionTestEnv(t, home, "short-claude")
		writeTestConfig(t, home, srvURL)
		client := dialTestClient(t, srvURL)
		var ws store.Workspace
		if err := client.Call(context.Background(), "workspace.create", map[string]any{"path": t.TempDir(), "title": "W", "routingPolicy": "hard"}, &ws); err != nil {
			t.Fatal(err)
		}
		var task store.Task
		if err := client.Call(context.Background(), "task.create", map[string]any{"workspaceId": ws.ID, "title": "t"}, &task); err != nil {
			t.Fatal(err)
		}
		var prof struct {
			ID int64 `json:"ID"`
		}
		if err := client.Call(context.Background(), "profile.create", map[string]any{"name": "oc-free-cli", "provider": "glm", "permissionMode": "default", "trainsOnData": true}, &prof); err != nil {
			t.Fatal(err)
		}
		var code int
		out := captureStderr(t, func() {
			code = run([]string{"task", "send", strconv.FormatInt(task.ID, 10), "hello", "--profile", strconv.FormatInt(prof.ID, 10), "--detach"})
		})
		if code == 0 {
			t.Fatalf("expected failure, out=%q", out)
		}
		if !strings.Contains(out, "workspace_policy") && !strings.Contains(out, "trains on request data") {
			t.Fatalf("out = %q", out)
		}
	})
}
