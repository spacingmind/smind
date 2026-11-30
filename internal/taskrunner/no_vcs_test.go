package taskrunner

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/workspace"

	claudecode "github.com/spacingmind/claude-agent-sdk-go"
	"github.com/spacingmind/smind/internal/acp"
)

func Test_gitless_approval_decoration_spawns_no_git(t *testing.T) {
	bin := t.TempDir()
	marker := filepath.Join(bin, "called")
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte("#!/bin/sh\necho git >> \""+marker+"\"\nexit 1\n"), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	dir := t.TempDir()
	// An agent may have created .git; the task flag still wins.
	if err := os.Mkdir(filepath.Join(dir, ".git"), 0755); err != nil {
		t.Fatal(err)
	}
	for _, provider := range []string{"acp", "claude"} {
		t.Run(provider, func(t *testing.T) {
			d := &detailRecordingDecider{}
			if provider == "acp" {
				_, err := (acpDeciderAdapter{decider: d, cwd: dir, gitless: true}).Decide(context.Background(), acp.RequestPermissionParams{ToolCall: json.RawMessage(`{"kind":"execute","rawInput":{"command":"git commit -m test"}}`)})
				if err != nil {
					t.Fatal(err)
				}
			} else {
				_, _, _, _, _, err := (claudeDeciderAdapter{decider: d, cwd: dir, gitless: true}).Decide(context.Background(), claudecode.CanUseToolRequest{ToolName: "Bash", Input: map[string]any{"command": "git commit -m test"}})
				if err != nil {
					t.Fatal(err)
				}
			}
			if d.gotDetail == nil || d.gotDetail.GitRule == nil {
				t.Fatalf("permission classification lost: %+v", d.gotDetail)
			}
		})
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatalf("git ran: %v", err)
	}
}

func Test_gitless_run_permission_decoration_spawns_no_git(t *testing.T) {
	for _, inplace := range []bool{true, false} {
		t.Run(strconv.FormatBool(inplace), func(t *testing.T) {
			st, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
			if err != nil {
				t.Fatal(err)
			}
			defer st.Close()
			wm := workspace.New(st)
			vcs := store.VcsNone
			if inplace {
				vcs = store.VcsGit
			}
			dir := t.TempDir()
			ws, err := st.CreateWorkspaceWithVcs(dir, "folder", "", vcs)
			if err != nil {
				t.Fatal(err)
			}
			task, err := st.CreateTask(store.Task{WorkspaceID: ws.ID, Title: "folder", Status: "created", InPlace: inplace, WorktreePath: &dir})
			if err != nil {
				t.Fatal(err)
			}
			chat, err := wm.CreateChat(task.ID, "chat")
			if err != nil {
				t.Fatal(err)
			}
			if err = os.Mkdir(filepath.Join(dir, ".git"), 0755); err != nil {
				t.Fatal(err)
			}
			if err = os.WriteFile(filepath.Join(dir, "scenario"), []byte("permission-git-commit"), 0644); err != nil {
				t.Fatal(err)
			}
			bin := t.TempDir()
			marker := filepath.Join(bin, "called")
			if err = os.WriteFile(filepath.Join(bin, "git"), []byte("#!/bin/sh\necho git >> \""+marker+"\"\nexit 1\n"), 0755); err != nil {
				t.Fatal(err)
			}
			t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
			r := glmRunner(wm)
			decider := &detailStubDecider{stubDecider: stubDecider{optionID: "deny-1"}}
			events := make(chan Event)
			result := make(chan error, 1)
			go func() {
				result <- r.RunPrompt(context.Background(), task.ID, chat.ID, ProviderGLM, "hi", decider, PermissionSettings{}, "", "", events)
			}()
			drainEvents(events)
			if err := <-result; err != nil {
				t.Fatal(err)
			}
			if decider.detail == nil || decider.detail.GitRule == nil {
				t.Fatalf("permission classification lost: %+v", decider.detail)
			}
			if _, err := os.Stat(marker); !os.IsNotExist(err) {
				t.Fatalf("git ran: %v", err)
			}
		})
	}
}
