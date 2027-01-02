package wsapi

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"time"

	"github.com/gorilla/websocket"
)

// emptyListResult sends each request sequentially on ws and asserts, for the
// response to id, that the RAW result bytes start with want and are never
// "null". Assertions deliberately compare the raw json.RawMessage rather
// than decoding into a Go slice -- a typed decode accepts null and leaves a
// nil slice indistinguishable from an empty one, which is exactly how this
// bug class stayed invisible to the existing Go suite.
func emptyListResult(t *testing.T, ws *websocket.Conn, id, method string, params any, want string) {
	t.Helper()
	sendRequest(t, ws, id, method, params)
	resp := readEnvelopeFor(t, ws, id, 5*time.Second)
	if resp.Error != nil {
		t.Fatalf("%s: error = %v, want empty-success result", method, resp.Error)
	}
	got := strings.TrimSpace(string(resp.Result))
	if got == "null" {
		t.Fatalf("%s: raw result = null, want %q", method, want)
	}
	if !strings.HasPrefix(got, want) {
		t.Fatalf("%s: raw result = %s, want prefix %q", method, got, want)
	}
}

// TestServer_EmptyTaskListResultsAreArrays covers the two list RPCs whose
// empty case inherently requires an existing task (the handler resolves the
// task's worktree first): task.files with a clean worktree, and file.list
// on an empty directory inside the worktree.
func TestServer_EmptyTaskListResultsAreArrays(t *testing.T) {
	t.Parallel()

	wm, db := newTestWorkspaceManager(t)
	srv := newTestWSServer(t, wm, newTestRunner(wm), db, "tok")
	ws := dialWS(t, srv, "tok")

	task := newTestTask(t, wm, "")
	if err := os.Mkdir(filepath.Join(*task.WorktreePath, "empty-dir"), 0o755); err != nil {
		t.Fatalf("mkdir empty-dir: %v", err)
	}

	emptyListResult(t, ws, "1", "task.files", map[string]any{"taskId": task.ID}, `{"files":[]}`)
	emptyListResult(t, ws, "2", "file.list", map[string]any{"taskId": task.ID, "path": "empty-dir"}, "[]")
}
