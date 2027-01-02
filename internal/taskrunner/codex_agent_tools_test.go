package taskrunner

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

// #1776: a codex-native run gets smind's agent tools through the thread config.
func TestRunPrompt_CodexGetsAgentTools(t *testing.T) {
	t.Parallel()
	wm, task := newTestTask(t, "")
	env := map[string]string{"SMIND_RUN_ID": "run-42"}
	ctx := policyCtx(&McpPolicy{Additive: true, Orchestration: true, Env: env})
	events := make(chan Event)
	done := make(chan error, 1)
	go func() {
		done <- codexRunner(wm).RunPrompt(ctx, task.ID, task.ID, ProviderCodexNative, "hi", denyAllDecider{}, PermissionSettings{}, "", "", events)
	}()
	got := drainEvents(events)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(*task.WorktreePath, "thread-config"))
	if err != nil {
		t.Fatal(err)
	}
	var wire struct {
		Config struct {
			Servers map[string]struct {
				Env  map[string]string `json:"env"`
				Args []string          `json:"args"`
			} `json:"mcp_servers"`
		} `json:"config"`
	}
	if err := json.Unmarshal(raw, &wire); err != nil {
		t.Fatal(err)
	}
	entry := wire.Config.Servers["smind"]
	if !reflect.DeepEqual(entry.Env, env) || !reflect.DeepEqual(entry.Args, []string{"mcp", "serve"}) {
		t.Fatalf("thread config servers = %+v, want the smind entry", wire.Config.Servers)
	}
	for _, ev := range got {
		for _, s := range ev.McpServers {
			if s.Name == "smind" && s.Status == McpStatusActive {
				return
			}
		}
	}
	t.Fatalf("the run did not report smind active: %+v", got)
}
