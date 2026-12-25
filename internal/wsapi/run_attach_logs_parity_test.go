package wsapi

import (
	"encoding/json"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/runs"
	"github.com/spacingmind/smind/internal/testutil"
)

// A session note recorded on a live run reaches a client that follows the run
// with run.attach (#1722), and run.attach and run.logs list the same rows for
// the same run: same order, same type, same text.
func TestServer_RunAttachAndLogsListTheSameRows_SessionNote(t *testing.T) {
	testutil.Integration(t)
	t.Parallel()
	wm, db := newTestWorkspaceManager(t)
	task := newTestTask(t, wm, "permission")
	runner := newTestRunner(wm)
	api, err := New(wm, newTestAccountsRegistry(t), runner, db, "tok")
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	t.Cleanup(api.Close)
	srv := httptest.NewServer(api.Handler)
	t.Cleanup(srv.Close)

	starter := dialWS(t, srv, "tok")
	sendRequest(t, starter, "1", "task.prompt", map[string]any{
		"taskId": task.ID, "provider": "glm", "prompt": "hi",
	})
	// The run is held on a permission request, so it is live while the note lands.
	permEnv := readEnvelopeFor(t, starter, "1", 5*time.Second)
	var req permissionRequestParams
	if err := json.Unmarshal(permEnv.Params, &req); err != nil {
		t.Fatalf("decode permission_request params: %v", err)
	}
	sendRequest(t, starter, "list", "run.list", nil)
	var summaries []runs.RunSummary
	if err := json.Unmarshal(readEnvelopeFor(t, starter, "list", 5*time.Second).Result, &summaries); err != nil || len(summaries) != 1 {
		t.Fatalf("run.list = %+v, %v", summaries, err)
	}
	runID := summaries[0].ID

	const note = "glm does not support resuming a session: prior context is not available this turn"
	if err := api.Runs.NoteRunEvent(runID, note); err != nil {
		t.Fatalf("NoteRunEvent: %v", err)
	}

	attacher := dialWS(t, srv, "tok")
	sendRequest(t, attacher, "attach", "run.attach", map[string]any{"runId": runID})
	// Answer once the attach has replayed the held history, so the run ends.
	answered := false
	var attached []runLogEvent
	deadline := time.Now().Add(5 * time.Second)
	for {
		env := readEnvelopeFor(t, attacher, "attach", time.Until(deadline))
		if env.Event == "" {
			if env.Error != nil {
				t.Fatalf("run.attach error = %s", env.Error.Message)
			}
			break
		}
		attached = append(attached, liveEventAsLogRow(t, env.Event, env.Params))
		if env.Event == "permission_request" && !answered {
			answered = true
			sendRequest(t, starter, "respond", "run.respondPermission", map[string]any{
				"runId": runID, "requestId": req.RequestID, "optionId": "deny-1",
			})
		}
	}

	sendRequest(t, attacher, "logs", "run.logs", map[string]any{"runId": runID})
	var logs runLogsResult
	if err := json.Unmarshal(readEnvelopeFor(t, attacher, "logs", 5*time.Second).Result, &logs); err != nil {
		t.Fatalf("decode run.logs: %v", err)
	}

	// run.attach ends with the terminal result instead of a "done" row.
	var want []runLogEvent
	for _, e := range logs.Events {
		if e.Type != string(runs.StatusDone) {
			want = append(want, e)
		}
	}
	if !reflect.DeepEqual(rowsTypesAndText(attached), rowsTypesAndText(want)) {
		t.Fatalf("run.attach rows differ from run.logs rows\nattach: %v\nlogs:   %v", rowsTypesAndText(attached), rowsTypesAndText(want))
	}
	var sawNote bool
	for _, e := range attached {
		sawNote = sawNote || (e.Type == "chunk" && strings.Contains(e.Text, note))
	}
	if !sawNote {
		t.Fatalf("run.attach dropped the session note: %v", rowsTypesAndText(attached))
	}
}

// liveEventAsLogRow decodes one streamed run.attach event into the row shape
// run.logs uses, for the fields the two share.
func liveEventAsLogRow(t *testing.T, event string, params json.RawMessage) runLogEvent {
	t.Helper()
	row := runLogEvent{Type: event}
	if err := json.Unmarshal(params, &row); err != nil {
		t.Fatalf("decode %s params %s: %v", event, params, err)
	}
	row.Type = event
	return row
}

func rowsTypesAndText(rows []runLogEvent) []string {
	out := make([]string, len(rows))
	for i, r := range rows {
		out[i] = r.Type + ":" + r.Text + r.RequestID
	}
	return out
}
