package runs

import (
	"encoding/json"
	"strings"
	"testing"
)

// TestListFiltered_PendingPermission pins run.list's pending-permission flag
// (#1371): the web attention resync reads it from the list instead of
// fetching a whole run.logs per running run just to find an unanswered
// request. The flag must be true exactly while a request is open, and ride
// the wire under the name the web client reads.
func TestListFiltered_PendingPermission(t *testing.T) {
	t.Parallel()
	e := newQueuedTestEnv(t, "hang")
	id := e.startRun(t, "waiting on a permission")
	t.Cleanup(func() { _ = e.reg.Stop(id) })

	pendingFlag := func() bool {
		for _, r := range e.reg.ListFiltered(0, 0, "") {
			if r.ID == id {
				return r.PendingPermission
			}
		}
		t.Fatalf("run %s missing from ListFiltered", id)
		return false
	}
	if pendingFlag() {
		t.Fatalf("run %s reports a pending permission before one was requested", id)
	}

	e.reg.mu.Lock()
	r := e.reg.runs[id]
	e.reg.mu.Unlock()
	r.mu.Lock()
	r.pendingPermissions["perm-1"] = &pendingPermission{ch: make(chan permissionAnswer, 1)}
	r.mu.Unlock()

	if !pendingFlag() {
		t.Fatalf("run %s does not report its open permission request", id)
	}
	// The wire name the web client reads (web/packages/ui/src/lib/types.ts).
	var row RunSummary
	for _, r := range e.reg.ListFiltered(0, 0, "") {
		if r.ID == id {
			row = r
		}
	}
	b, err := json.Marshal(row)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), `"PendingPermission":true`) {
		t.Fatalf("run.list row JSON = %s, want \"PendingPermission\":true", b)
	}

	r.mu.Lock()
	delete(r.pendingPermissions, "perm-1")
	r.mu.Unlock()
	if pendingFlag() {
		t.Fatalf("run %s still reports a pending permission after the request was answered", id)
	}
}
