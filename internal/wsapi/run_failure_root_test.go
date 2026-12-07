package wsapi

import (
	"encoding/json"
	"testing"
	"time"
)

// AC: a root task's limit-kind failure (plan_window_exhausted) reaches the
// inbox as exactly one run_failed item, and reading the inbox again does not
// add a second one.
func TestRootFailure_LimitKind_ReachesInbox(t *testing.T) {
	t.Parallel()
	wm, db := newTestWorkspaceManager(t)
	task := newTestTask(t, wm, "quota-error")
	if task.ParentTaskID != nil {
		t.Fatalf("test task has a parent: %v", *task.ParentTaskID)
	}
	srv := newTestWSServer(t, wm, newTestRunner(wm), db, "tok")
	ec := newEventConn(t, dialWS(t, srv, "tok"))
	ec.subscribe("sub", TopicRunStatus)
	sendRequest(t, ec.ws, "start", "run.start", map[string]any{"taskId": task.ID, "provider": "glm", "prompt": "hi"})
	var started runStartResult
	if err := json.Unmarshal(ec.nextResponse("start", 15*time.Second).Result, &started); err != nil {
		t.Fatal(err)
	}
	for {
		var p runStatusPayload
		decodePayload(t, ec.nextEvent(15*time.Second), &p)
		if p.RunID == started.RunID && p.Status != "running" {
			break
		}
	}
	for i := 0; i < 2; i++ {
		sendRequest(t, ec.ws, "inbox", "inbox.list", map[string]any{})
		var out struct {
			Items []struct {
				Key       string `json:"key"`
				Kind      string `json:"kind"`
				Attention string `json:"attention"`
			} `json:"items"`
		}
		resp := ec.nextResponse("inbox", 5*time.Second)
		if err := json.Unmarshal(resp.Result, &out); err != nil {
			t.Fatalf("%v (%s)", err, resp.Result)
		}
		n := 0
		for _, it := range out.Items {
			if it.Kind == "run_failed" {
				n++
				if it.Key != "runfail:"+started.RunID {
					t.Fatalf("read %d: item key = %q, want runfail:%s", i, it.Key, started.RunID)
				}
			}
		}
		if n != 1 {
			t.Fatalf("read %d: run_failed items = %d, want exactly 1 (%+v)", i, n, out.Items)
		}
	}
}
