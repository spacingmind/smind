package wsapi

import (
	"os"
	"testing"
	"time"
)

// TestServer_File_PathTraversal_Rejected proves the wire-level handlers
// actually reject a sandbox-escaping path -- not just internal/files'
// own unit tests -- for all three methods.
func TestServer_File_PathTraversal_Rejected(t *testing.T) {
	t.Parallel()
	wm, db := newTestWorkspaceManager(t)
	task := newTestTask(t, wm, "")
	runner := newTestRunner(wm)
	srv := newTestWSServer(t, wm, runner, db, "tok")
	ws := dialWS(t, srv, "tok")

	sendRequest(t, ws, "list", "file.list", map[string]any{"taskId": task.ID, "path": "../../../../../../etc"})
	listResp := readEnvelopeFor(t, ws, "list", 5*time.Second)
	if listResp.Error == nil {
		t.Fatal("file.list(../../../../../../etc) error = nil, want a rejection")
	}

	sendRequest(t, ws, "read", "file.read", map[string]any{"taskId": task.ID, "path": "../../../../../../etc/passwd"})
	readResp := readEnvelopeFor(t, ws, "read", 5*time.Second)
	if readResp.Error == nil {
		t.Fatal("file.read(../../../../../../etc/passwd) error = nil, want a rejection")
	}

	sendRequest(t, ws, "write", "file.write", map[string]any{
		"taskId": task.ID, "path": "/etc/smind-should-not-exist", "content": "pwned",
	})
	writeResp := readEnvelopeFor(t, ws, "write", 5*time.Second)
	if writeResp.Error == nil {
		t.Fatal("file.write(/etc/smind-should-not-exist) error = nil, want a rejection")
	}
	if _, err := os.Stat("/etc/smind-should-not-exist"); err == nil {
		t.Fatal("file.write escaped the sandbox and actually created /etc/smind-should-not-exist")
	}
}

// TestServer_File_ArchivedTask_Errors proves file.list errors clearly
// (rather than panicking or silently succeeding on a stale root) once a
// task's worktree directory has actually been removed from disk by
// archiving it -- ArchiveTask leaves the DB row's WorktreePath as-is (see
// store.ArchiveTask) but runs `git worktree remove --force`, so the
// directory files.List would resolve against is simply gone.
func TestServer_File_ArchivedTask_Errors(t *testing.T) {
	t.Parallel()
	wm, db := newTestWorkspaceManager(t)
	task := newTestTask(t, wm, "")
	runner := newTestRunner(wm)
	srv := newTestWSServer(t, wm, runner, db, "tok")
	ws := dialWS(t, srv, "tok")

	if _, err := wm.ArchiveTask(task.ID); err != nil {
		t.Fatalf("ArchiveTask() error = %v", err)
	}

	sendRequest(t, ws, "list", "file.list", map[string]any{"taskId": task.ID})
	listResp := readEnvelopeFor(t, ws, "list", 5*time.Second)
	if listResp.Error == nil {
		t.Fatal("file.list on an archived task's worktree: error = nil, want an error")
	}
}
