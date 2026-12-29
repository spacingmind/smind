package main

import (
	"context"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// TestMCPTools_TaskNewWithPromptStartsRun: one call creates the task and
// starts the run, with no profile.
func TestMCPTools_TaskNewWithPromptStartsRun(t *testing.T) {
	env := newMCPSession(t)
	client := dialTestClient(t, env.srvURL)
	wsID := createTestWorkspace(t, client)

	var out taskNewOutput
	if isErr := callMCPTool(t, env.cs, "task_new", map[string]any{
		"workspaceId": wsID, "title": "one call", "provider": "glm", "prompt": "hello there",
	}, &out); isErr {
		t.Fatal("task_new with a prompt returned an error result")
	}
	if out.RunID == "" || out.ChatID == 0 || out.Task["ID"] == nil {
		t.Fatalf("task_new output = %+v, want task, chatId and runId", out)
	}
	waitForRunStatus(t, client, out.RunID, "done")
}

// TestMCPTools_TaskNewStartFailureNamesTheTask: a refused start (here an
// unknown provider) leaves the task and names it.
func TestMCPTools_TaskNewStartFailureNamesTheTask(t *testing.T) {
	env := newMCPSession(t)
	client := dialTestClient(t, env.srvURL)
	wsID := createTestWorkspace(t, client)

	res, err := env.cs.CallTool(context.Background(), &mcp.CallToolParams{
		Name: "task_new",
		Arguments: map[string]any{
			"workspaceId": wsID, "title": "refused", "provider": "nope", "prompt": "hi",
		},
	})
	if err != nil {
		t.Fatalf("CallTool(task_new) error = %v", err)
	}
	if !res.IsError {
		t.Fatal("task_new with an unknown provider: IsError = false, want task_send's refusal")
	}
	var tasks []struct {
		ID int64 `json:"ID"`
	}
	if err := client.Call(context.Background(), "task.list", map[string]any{"workspaceId": wsID}, &tasks); err != nil {
		t.Fatalf("task.list: %v", err)
	}
	if len(tasks) != 1 {
		t.Fatalf("tasks = %+v, want the one created task", tasks)
	}
	msg := mcpToolErrorText(res)
	for _, want := range []string{"was created", "taskId", "unknown provider"} {
		if !strings.Contains(msg, want) {
			t.Fatalf("error text = %q, want it to contain %q", msg, want)
		}
	}
}
