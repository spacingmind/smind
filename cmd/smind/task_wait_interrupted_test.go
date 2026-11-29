package main

import (
	"bytes"
	"context"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/spacingmind/smind/internal/accounts"
	"github.com/spacingmind/smind/internal/auth"
	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/taskrunner"
	"github.com/spacingmind/smind/internal/workspace"
	"github.com/spacingmind/smind/internal/wsapi"
)

// interruptedRun seeds a run row the way a crash leaves it (running), marks
// it interrupted with the given side effects through the store's own
// MarkRunningRunsInterrupted (what runs.New calls at boot), then "restarts"
// the daemon: a second wsapi daemon over the same store, whose registry
// rehydrates the row, and points $SMIND_HOME/config.yaml and env's MCP
// session at it. Returns the run id and the restarted daemon's URL.
func interruptedRun(t *testing.T, env *mcpTestEnv, sideEffects string) (string, *mcpTestEnv) {
	t.Helper()
	base := startTestRun(t, env.srvURL, "glm")
	v, ok := testDaemonStores.Load(env.srvURL)
	if !ok {
		t.Fatal("no store registered for the test daemon")
	}
	st := v.(*store.Store)
	b, err := st.GetRun(base)
	if err != nil {
		t.Fatalf("GetRun: %v", err)
	}
	runID := "interrupted-" + sideEffects + "-run"
	if _, err := st.CreateRun(store.Run{ID: runID, TaskID: b.TaskID, ChatID: b.ChatID, Provider: b.Provider, Prompt: "x", Status: "running", StartedAt: time.Now()}); err != nil {
		t.Fatalf("CreateRun: %v", err)
	}
	if _, err := st.MarkRunningRunsInterrupted("interrupted",
		func(int64) string { return "daemon_restart" },
		func(string) string { return sideEffects }); err != nil {
		t.Fatalf("MarkRunningRunsInterrupted: %v", err)
	}

	home := os.Getenv("SMIND_HOME")
	token, err := auth.LoadOrCreateToken(home)
	if err != nil {
		t.Fatalf("LoadOrCreateToken: %v", err)
	}
	wm := workspace.New(st)
	api, err := wsapi.New(wm, accounts.New(st), taskrunner.New(wm), st, token)
	if err != nil {
		t.Fatalf("wsapi.New: %v", err)
	}
	t.Cleanup(api.Close)
	srv := httptest.NewServer(api.Handler)
	t.Cleanup(srv.Close)
	writeTestConfig(t, home, srv.URL)

	client := dialTestClient(t, srv.URL)
	t1, t2 := mcp.NewInMemoryTransports()
	if _, err := newMCPServer(client).Connect(context.Background(), t1, nil); err != nil {
		t.Fatalf("server.Connect: %v", err)
	}
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "v0"}, nil).Connect(context.Background(), t2, nil)
	if err != nil {
		t.Fatalf("client.Connect: %v", err)
	}
	t.Cleanup(func() { _ = cs.Close() })
	return runID, &mcpTestEnv{cs: cs, srvURL: srv.URL}
}

func Test_task_wait_returns_for_an_interrupted_run(t *testing.T) {
	t.Run("mcp some", func(t *testing.T) {
		env := newMCPSession(t)
		runID, env := interruptedRun(t, env, "some")
		var out taskWaitOutput
		if isErr := callMCPTool(t, env.cs, "task_wait", map[string]any{"runId": runID, "timeoutSeconds": 5}, &out); isErr {
			t.Fatal("task_wait returned an error result")
		}
		if out.State != "interrupted" || out.Status != "interrupted" || out.TimedOut {
			t.Fatalf("task_wait = %+v, want state/status interrupted, not timed out", out)
		}
		for _, want := range []string{"daemon_restart", "not finished", interruptedMayHaveChanged} {
			if !strings.Contains(out.Message, want) {
				t.Errorf("message %q missing %q", out.Message, want)
			}
		}
	})
	for _, fx := range []string{"none", ""} {
		t.Run("mcp "+fx, func(t *testing.T) {
			env := newMCPSession(t)
			runID, env := interruptedRun(t, env, fx)
			var out taskWaitOutput
			if isErr := callMCPTool(t, env.cs, "task_wait", map[string]any{"runId": runID, "timeoutSeconds": 5}, &out); isErr {
				t.Fatal("task_wait returned an error result")
			}
			if out.State != "interrupted" || out.TimedOut {
				t.Fatalf("task_wait = %+v, want state interrupted", out)
			}
			if !strings.Contains(out.Message, "daemon_restart") || !strings.Contains(out.Message, "not finished") ||
				!strings.Contains(out.Message, "task_send") || strings.Contains(out.Message, "may have changed") {
				t.Errorf("message = %q", out.Message)
			}
		})
	}
	t.Run("stale requests are ignored", func(t *testing.T) {
		r := staleRequestRun("interrupted")
		if got := pendingPermissionsFrom(r); len(got) != 0 {
			t.Errorf("pending permissions for an interrupted run = %+v", got)
		}
		if got := pendingQuestionsFrom(r); len(got) != 0 {
			t.Errorf("pending questions for an interrupted run = %+v", got)
		}
	})
	t.Run("cli", func(t *testing.T) {
		env := newMCPSession(t)
		runID, env := interruptedRun(t, env, "some")
		var stdout, stderr bytes.Buffer
		if code := runTaskWait([]string{runID}, &stdout, &stderr); code != 1 {
			t.Fatalf("exit = %d, want 1; stdout %q stderr %q", code, stdout.String(), stderr.String())
		}
		all := stdout.String() + stderr.String()
		for _, want := range []string{"run " + runID + ": interrupted (daemon_restart)", interruptedMayHaveChanged} {
			if !strings.Contains(stderr.String(), want) {
				t.Errorf("stderr %q missing %q (stdout %q)", stderr.String(), want, all)
			}
		}
	})
	t.Run("cli pending questions", func(t *testing.T) {
		env := newMCPSession(t)
		runID, env := interruptedRun(t, env, "some")
		client := dialTestClient(t, env.srvURL)
		got, err := fetchPendingQuestions(t.Context(), client, runID)
		if err != nil || len(got) != 0 {
			t.Fatalf("fetchPendingQuestions = %v, %v", got, err)
		}
	})
}
