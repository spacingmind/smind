package main

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/spacingmind/smind/internal/store"
)

func TestMCPProfileList_ShowsWorkspaceAvailabilityAndReason(t *testing.T) {
	home := t.TempDir()
	t.Setenv("SMIND_HOME", home)
	srvURL := newConfigOptionTestEnv(t, home, "sleep")
	writeTestConfig(t, home, srvURL)

	client := dialTestClient(t, srvURL)

	var ws store.Workspace
	if err := client.Call(context.Background(), "workspace.create", map[string]any{"path": t.TempDir(), "title": "w", "routingPolicy": "hard"}, &ws); err != nil {
		t.Fatalf("workspace.create: %v", err)
	}
	var task store.Task
	if err := client.Call(context.Background(), "task.create", map[string]any{"workspaceId": ws.ID, "title": "t"}, &task); err != nil {
		t.Fatalf("task.create: %v", err)
	}
	var prof struct {
		ID int64 `json:"ID"`
	}
	if err := client.Call(context.Background(), "profile.create", map[string]any{"name": "oc-free", "provider": "glm", "trainsOnData": true}, &prof); err != nil {
		t.Fatalf("profile.create: %v", err)
	}
	// start a run so we can identify as it
	var run struct {
		RunID string `json:"runId"`
	}
	if err := client.Call(context.Background(), "run.start", map[string]any{"taskId": task.ID, "provider": "glm", "prompt": "sleep"}, &run); err != nil {
		t.Fatalf("run.start: %v", err)
	}
	t.Cleanup(func() { _ = client.Call(context.Background(), "run.stop", map[string]any{"runId": run.RunID}, nil) })

	// identify a separate client as this run (run-scoped MCP-like caller)
	rc := dialTestClient(t, srvURL)
	if err := rc.Call(context.Background(), "session.identify", map[string]any{"runId": run.RunID}, nil); err != nil {
		t.Fatalf("session.identify: %v", err)
	}
	var raw json.RawMessage
	if err := rc.Call(context.Background(), "profile.list", nil, &raw); err != nil {
		t.Fatalf("profile.list: %v", err)
	}
	var profiles []map[string]any
	if err := json.Unmarshal(raw, &profiles); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, p := range profiles {
		if id, _ := p["ID"].(float64); int64(id) == prof.ID {
			found = true
			avail, ok := p["available"].(bool)
			if !ok || avail {
				t.Fatalf("available = %v, want false", p["available"])
			}
			reason, _ := p["reason"].(string)
			if reason == "" {
				t.Fatalf("reason missing: %+v", p)
			}
		}
	}
	if !found {
		t.Fatalf("profile %d not found in %+v", prof.ID, profiles)
	}
}
