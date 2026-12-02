package main

import (
	"encoding/json"
	"github.com/spacingmind/smind/internal/accounts"
	"github.com/spacingmind/smind/internal/auth"
	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/taskrunner"
	"github.com/spacingmind/smind/internal/workspace"
	"github.com/spacingmind/smind/internal/wsapi"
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
	code, out, stderr := sendCaptured(t, []string{"task", "send", strconv.FormatInt(id, 10), "grok-native", "fake prompt", "--detach"})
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
