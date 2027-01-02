package wsapi

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/ghctx"
)

// forgeStub answers gh for PR 7 of o/r and counts the `pr view` calls: the
// accept-time fetch is the only one a prompt may cause.
type forgeStub struct {
	views atomic.Int32
	fail  error
}

func (f *forgeStub) run(_ context.Context, _ string, args ...string) (string, error) {
	switch {
	case args[0] == "repo":
		return `{"nameWithOwner":"o/r"}`, nil
	case f.fail != nil:
		return "", f.fail
	case args[0] == "pr" && args[1] == "view":
		f.views.Add(1)
		return `{"number":7,"title":"Fix queue delivery","url":"https://github.com/o/r/pull/7","state":"OPEN","body":"BODY-SENTINEL steps to reproduce","baseRefName":"develop","headRefName":"fix/queue"}`, nil
	}
	return "", errors.New("unexpected gh call")
}

// newForgeEnv is an attachment env whose gh runs the stub; the TTL is a
// nanosecond so the client's cache can never hide a second fetch.
func newForgeEnv(t *testing.T, scenario string, stub *forgeStub) *attachEnv {
	t.Helper()
	e := newAttachEnv(t, scenario, true)
	e.api.SetGithubClient(ghctx.New(ghctx.WithRunner(stub.run), ghctx.WithTTL(time.Nanosecond)))
	return e
}

func prReq(extra map[string]any) map[string]any {
	r := map[string]any{"kind": "pr", "number": 7}
	for k, v := range extra {
		r[k] = v
	}
	return r
}

// TestForgeAttach_FailureRejectsRequest: a forge failure rejects the whole
// request with the typed forge code and the fixed message (no argv, no
// stderr), and leaves no run, no queue row and no file.
func TestForgeAttach_FailureRejectsRequest(t *testing.T) {
	t.Parallel()
	stub := &forgeStub{fail: errors.New("To get started with GitHub CLI, please run:  gh auth login")}
	e := newForgeEnv(t, "", stub)
	env := e.start(t, map[string]any{"attachments": []any{fileReq("a.txt", "x"), prReq(nil)}})
	if env.Error == nil || env.Error.Code != "forge_unauthenticated" {
		t.Fatalf("error = %+v, want forge_unauthenticated", env.Error)
	}
	if !strings.Contains(env.Error.Message, "attachment 2") || strings.Contains(env.Error.Message, "view") {
		t.Fatalf("message = %q: want the attachment named and no argv", env.Error.Message)
	}
	if e.runCount(t) != 0 {
		t.Fatal("a run was created")
	}
	if dirs := e.setDirs(t); len(dirs) != 0 {
		t.Fatalf("store dir not empty: %v", dirs)
	}
}

func TestForgeAttach_OtherForgeRejected(t *testing.T) {
	t.Parallel()
	stub := &forgeStub{}
	e := newForgeEnv(t, "", stub)
	env := e.start(t, map[string]any{"attachments": []any{prReq(map[string]any{"forge": "gitlab"})}})
	if env.Error == nil || env.Error.Code != "invalid_attachment" || !strings.Contains(env.Error.Message, "unsupported forge") {
		t.Fatalf("error = %+v", env.Error)
	}
	if stub.views.Load() != 0 {
		t.Fatal("gh ran for an unsupported forge")
	}
}

// TestForgeAttach_NoRefetchOnQueuedDelivery: a prompt queued behind a busy
// chat keeps its snapshot; delivery makes no second fetch.
func TestForgeAttach_NoRefetchOnQueuedDelivery(t *testing.T) {
	t.Parallel()
	stub := &forgeStub{}
	e := newForgeEnv(t, "hang", stub)
	hang := e.startOK(t, nil)
	var out struct {
		Queued      bool  `json:"queued"`
		QueueItemID int64 `json:"queueItemId"`
	}
	e.mustCall(t, "run.start", map[string]any{
		"taskId": e.task.ID, "provider": "glm", "prompt": "describe it", "whenBusy": "queue",
		"attachments": []any{prReq(nil)},
	}, &out)
	if !out.Queued {
		t.Fatalf("second prompt was not queued: %+v", out)
	}
	if n := stub.views.Load(); n != 1 {
		t.Fatalf("pr view ran %d times at accept, want 1", n)
	}
	e.call(t, "run.stop", map[string]any{"runId": hang})
	deadline := time.Now().Add(10 * time.Second)
	for e.runCount(t) < 2 {
		if time.Now().After(deadline) {
			t.Fatal("the queued prompt was not delivered")
		}
		time.Sleep(20 * time.Millisecond)
	}
	runs, _ := e.listRuns(t)
	var delivered *listedRun
	for i := range runs {
		if runs[i].ID != hang {
			delivered = &runs[i]
		}
	}
	if delivered == nil || len(delivered.Attachments) != 1 || delivered.Attachments[0].Title != "Fix queue delivery" {
		t.Fatalf("delivered run = %+v", delivered)
	}
	if n := stub.views.Load(); n != 1 {
		t.Fatalf("pr view ran %d times after delivery, want still 1", n)
	}
	e.call(t, "run.stop", map[string]any{"runId": delivered.ID})
}
