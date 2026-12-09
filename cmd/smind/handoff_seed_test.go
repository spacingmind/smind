package main

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func TestHandoffSeed_CLIAndMCPOptOut(t *testing.T) {
	env := newMCPSession(t)
	client := dialTestClient(t, env.srvURL)
	taskID := newTestRepoTask(t, client)
	var task taskForTest
	if err := client.Call(context.Background(), "task.get", map[string]any{"id": taskID}, &task); err != nil {
		t.Fatal(err)
	}
	if task.WorktreePath == nil {
		t.Fatal("missing worktree")
	}
	if err := os.WriteFile(filepath.Join(*task.WorktreePath, "record-prompt-blocks"), nil, 0644); err != nil {
		t.Fatal(err)
	}
	if code := runTaskSend(t, taskID, 0); code != 0 {
		t.Fatalf("initial run: %d", code)
	}
	code, out := runCaptured(t, []string{"task", "chat", "new", strconv.FormatInt(taskID, 10), "CLI chat", "--no-seed"})
	if code != 0 || !strings.Contains(out, "CLI chat") || strings.Contains(out, "--no-seed") {
		t.Fatalf("CLI opt out: %d %s", code, out)
	}
	chats := listChatsForTask(t, client, taskID)
	var cliID int64
	for _, c := range chats {
		if c.Title == "CLI chat" {
			cliID = c.ID
		}
	}
	if cliID == 0 {
		t.Fatal("missing CLI chat")
	}
	if code := runTaskSend(t, taskID, cliID); code != 0 {
		t.Fatalf("CLI chat run: %d", code)
	}
	for _, optOut := range []bool{true, false} {
		var result struct {
			Chat chatForMCPTest `json:"chat"`
		}
		if callMCPTool(t, env.cs, "chat_new", map[string]any{"taskId": taskID, "noSeed": optOut}, &result) {
			t.Fatal("MCP chat_new failed")
		}
		if code := runTaskSend(t, taskID, result.Chat.ID); code != 0 {
			t.Fatalf("MCP chat run: %d", code)
		}
		data, err := os.ReadFile(filepath.Join(*task.WorktreePath, "prompt-blocks"))
		if err != nil {
			t.Fatal(err)
		}
		want := 0
		if !optOut {
			want = 1
		}
		if strings.Count(string(data), "Task handoff seed") != want {
			t.Fatalf("optOut %v wire input: %s", optOut, data)
		}
	}
	code, out = runCaptured(t, []string{"task", "handoff", "show", strconv.FormatInt(taskID, 10)})
	if code != 0 || strings.TrimSpace(out) != "null" {
		t.Fatalf("handoff show with no note: %d %s", code, out)
	}
}
