package main

import (
	"encoding/json"
	"fmt"
	"github.com/spacingmind/smind/internal/accounts"
	"github.com/spacingmind/smind/internal/auth"
	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/taskrunner"
	"github.com/spacingmind/smind/internal/workspace"
	"github.com/spacingmind/smind/internal/wsapi"
	"io"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func TestGrokNativeRunUsageCell(t *testing.T) {
	var r runSummaryRow
	if err := json.Unmarshal([]byte(`{"Provider":"grok-native","usage":{"inputTokens":30,"cachedInputTokens":60,"outputTokens":7}}`), &r); err != nil {
		t.Fatal(err)
	}
	if got := runUsageCell(r); got != "30/60/7 tok (in/cache/out)" {
		t.Fatalf("usage cell %q", got)
	}
}

// TestGrokNativeTaskRuns drives the runner, run storage, websocket run.list and
// CLI table through a fake executable. Nothing looks up the installed grok.
func TestGrokNativeTaskRuns(t *testing.T) {
	home := t.TempDir()
	t.Setenv("SMIND_HOME", home)
	st, err := store.Open(filepath.Join(home, "smind.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	wm := workspace.New(st)
	token, err := auth.LoadOrCreateToken(home)
	if err != nil {
		t.Fatal(err)
	}
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	runner := taskrunner.New(wm, taskrunner.WithGrokCommand([]string{self}), taskrunner.WithSessionStore(taskrunner.NewChatSessionStore(st)), taskrunner.WithProviderEnv(taskrunner.ProviderGrokNative, map[string]string{"SMIND_TEST_GROK_CLI": "1"}))
	api, err := wsapi.New(wm, accounts.New(st), runner, st, token)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(api.Close)
	srv := httptest.NewServer(api.Handler)
	t.Cleanup(srv.Close)
	writeTestConfig(t, home, srv.URL)
	client := dialTestClient(t, srv.URL)
	id := newTestRepoTask(t, client)
	profile, err := st.CreateAgentProfile(store.AgentProfile{Name: "fake-grok", Provider: "grok-native", Model: "grok-4.7", ThinkingLevel: "low", PermissionMode: "default"})
	if err != nil {
		t.Fatal(err)
	}
	code, out, stderr := sendCaptured(t, []string{"task", "send", strconv.FormatInt(id, 10), "fake prompt", "--profile", strconv.FormatInt(profile.ID, 10), "--detach"})
	if code != 0 {
		t.Fatalf("send: %d %s", code, stderr)
	}
	runID := strings.TrimSpace(out)
	waitForRunStatus(t, client, runID, "done")
	rows := listRuns(t, client)
	for _, row := range rows {
		if row.ID == runID {
			h, ok := taskrunner.NewChatSessionStore(st).Get(row.ChatID)
			if !ok || h.Provider != taskrunner.ProviderGrokNative || h.SessionID != "fake-grok-session" {
				t.Fatalf("durable session %+v %v", h, ok)
			}
		}
	}
	// Check durable counts as well as the CLI response, so dropping cached input
	// anywhere between the stream parser and run.list fails this scenario.
	usage, err := st.GetRunUsage(runID)
	if err != nil || usage.CachedInputTokens == nil || *usage.CachedInputTokens != 60 {
		t.Fatalf("persisted usage %+v %v", usage, err)
	}
	code, out, stderr = sendCaptured(t, []string{"task", "runs", strconv.FormatInt(id, 10)})
	if code != 0 || !strings.Contains(out, "30/60/7 tok (in/cache/out)") {
		t.Fatalf("runs: %d %s %s", code, out, stderr)
	}
}

func runFakeGrokCLI() {
	has := func(flag, value string) bool {
		for i, a := range os.Args {
			if a == flag && i+1 < len(os.Args) && os.Args[i+1] == value {
				return true
			}
		}
		return false
	}
	for flag, value := range map[string]string{"-p": "-", "--output-format": "stream-json", "--model": "grok-4.7", "--reasoning-effort": "low", "--permission-mode": "default"} {
		if !has(flag, value) {
			os.Exit(95)
		}
	}
	prompt, _ := io.ReadAll(os.Stdin)
	// The first prompt of a chat may start with the workspace snapshot (#1170).
	if !strings.HasSuffix(string(prompt), "fake prompt") {
		os.Exit(96)
	}
	fmt.Println(`{"type":"system","subtype":"init","session_id":"fake-grok-session","model":"grok-4.7"}`)
	fmt.Println(`{"type":"assistant","message":{"content":[{"type":"text","text":"fake reply"}]}}`)
	fmt.Println(`{"type":"result","subtype":"success","usage":{"inputTokens":30,"cacheReadTokens":60,"outputTokens":7}}`)
}
