package wsapi

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/runs"
	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/taskrunner"
	"github.com/spacingmind/smind/internal/testutil"
)

// TestServer_RunAttach_SecondConnectionMidRun proves a second connection
// (one that did not call task.prompt) can attach mid-run and receive the
// remaining live events plus the terminal result, driven entirely by
// run.attach rather than task.prompt.
func TestServer_RunAttach_SecondConnectionMidRun(t *testing.T) {
	t.Parallel()
	wm, db := newTestWorkspaceManager(t)
	task := newTestTask(t, wm, "")
	runner := newTestRunner(wm)
	srv := newTestWSServer(t, wm, runner, db, "tok")

	starter := dialWS(t, srv, "tok")
	sendRequest(t, starter, "1", "task.prompt", map[string]any{
		"taskId": task.ID, "provider": "glm", "prompt": "hi",
	})
	first := readEnvelopeFor(t, starter, "1", 5*time.Second)
	if first.Event != "chunk" {
		t.Fatalf("first message = %+v, want a chunk event", first)
	}

	sendRequest(t, starter, "list", "run.list", nil)
	listResp := readEnvelopeFor(t, starter, "list", 5*time.Second)
	if listResp.Error != nil {
		t.Fatalf("run.list error = %v", listResp.Error.Message)
	}
	var summaries []runs.RunSummary
	if err := json.Unmarshal(listResp.Result, &summaries); err != nil {
		t.Fatalf("decode run.list result: %v", err)
	}
	if len(summaries) != 1 {
		t.Fatalf("got %d runs, want 1: %+v", len(summaries), summaries)
	}
	runID := summaries[0].ID

	attacher := dialWS(t, srv, "tok")
	sendRequest(t, attacher, "attach", "run.attach", map[string]any{"runId": runID})

	var texts []string
	var term envelope
	deadline := time.Now().Add(5 * time.Second)
	for {
		env := readEnvelopeFor(t, attacher, "attach", time.Until(deadline))
		if env.Event == "chunk" {
			var p taskChunkParams
			if err := json.Unmarshal(env.Params, &p); err != nil {
				t.Fatalf("decode chunk params: %v", err)
			}
			texts = append(texts, p.Text)
			continue
		}
		if env.Event == "usage" {
			continue
		}
		term = env
		break
	}

	if term.Error != nil {
		t.Fatalf("run.attach terminal error = %v, want success", term.Error.Message)
	}
	var result taskPromptResult
	if err := json.Unmarshal(term.Result, &result); err != nil {
		t.Fatalf("decode run.attach result: %v", err)
	}
	if result.StopReason != "end_turn" {
		t.Fatalf("StopReason = %q, want %q", result.StopReason, "end_turn")
	}
	if len(texts) == 0 || texts[len(texts)-1] != "world!" {
		t.Fatalf("got chunks %v, want the stream to end with %q", texts, "world!")
	}
}

// TestServer_RunStart_NotStoppedByOwnRequestCompletion proves run.start
// decouples "start a run" from "watch a run": the request that started the
// run has already completed (its terminal {runId} response arrived) and
// its connection is then closed entirely, yet the run keeps going and
// remains reachable -- via run.attach and run.list -- from a second
// connection. This is the property task.prompt deliberately does not have
// (its own request context going Done stops the run; see
// handleTaskPrompt's doc comment), which is exactly why the CLI's
// foreground `task send` needs run.start instead.
func TestServer_RunStart_NotStoppedByOwnRequestCompletion(t *testing.T) {
	t.Parallel()
	wm, db := newTestWorkspaceManager(t)
	task := newTestTask(t, wm, "hang")
	runner := newTestRunner(wm)
	srv := newTestWSServer(t, wm, runner, db, "tok")

	starter := dialWS(t, srv, "tok")
	sendRequest(t, starter, "1", "run.start", map[string]any{
		"taskId": task.ID, "provider": "glm", "prompt": "hi",
	})
	term := readEnvelopeFor(t, starter, "1", 5*time.Second)
	if term.Event != "" {
		t.Fatalf("run.start emitted an event %+v, want no streaming, just a terminal result", term)
	}
	if term.Error != nil {
		t.Fatalf("run.start error = %v", term.Error.Message)
	}
	var result runStartResult
	if err := json.Unmarshal(term.Result, &result); err != nil {
		t.Fatalf("decode run.start result: %v", err)
	}
	if result.RunID == "" {
		t.Fatal("run.start result did not include a runId")
	}

	// The starting request already completed above; closing its connection
	// entirely must not stop the run.
	if err := starter.Close(); err != nil {
		t.Fatalf("starter.Close() error = %v", err)
	}

	watcher := dialWS(t, srv, "tok")
	sendRequest(t, watcher, "list", "run.list", nil)
	listResp := readEnvelopeFor(t, watcher, "list", 5*time.Second)
	if listResp.Error != nil {
		t.Fatalf("run.list error = %v", listResp.Error.Message)
	}
	var summaries []runs.RunSummary
	if err := json.Unmarshal(listResp.Result, &summaries); err != nil {
		t.Fatalf("decode run.list result: %v", err)
	}
	if len(summaries) != 1 || summaries[0].ID != result.RunID {
		t.Fatalf("run.list = %+v, want exactly the run started by run.start (%s)", summaries, result.RunID)
	}
	if summaries[0].Status != runs.StatusRunning {
		t.Fatalf("run.list status = %q, want %q (starter closing must not have stopped it)", summaries[0].Status, runs.StatusRunning)
	}

	sendRequest(t, watcher, "attach", "run.attach", map[string]any{"runId": result.RunID})
	chunk := readEnvelopeFor(t, watcher, "attach", 5*time.Second)
	if chunk.Event != "chunk" {
		t.Fatalf("run.attach first message = %+v, want a chunk event", chunk)
	}

	sendRequest(t, watcher, "logs", "run.logs", map[string]any{"runId": result.RunID})
	logsResp := readEnvelopeFor(t, watcher, "logs", 5*time.Second)
	if logsResp.Error != nil {
		t.Fatalf("run.logs error = %v", logsResp.Error.Message)
	}
	var logs runLogsResult
	if err := json.Unmarshal(logsResp.Result, &logs); err != nil {
		t.Fatalf("decode run.logs result: %v", err)
	}
	if logs.Status != string(runs.StatusRunning) {
		t.Fatalf("run.logs status = %q, want still %q", logs.Status, runs.StatusRunning)
	}

	// Clean up: stop the run so the fake agent subprocess doesn't outlive
	// this test. The still-open run.attach observes the stop as its own
	// terminal (error) response, same as any other subscriber.
	sendRequest(t, watcher, "stop", "run.stop", map[string]any{"runId": result.RunID})
	if resp := readEnvelopeFor(t, watcher, "stop", 5*time.Second); resp.Error != nil {
		t.Fatalf("run.stop error = %v", resp.Error.Message)
	}
	readEnvelopeFor(t, watcher, "attach", 5*time.Second)
}

// TestServer_RunAttach_AlreadyFinished proves attaching to an
// already-finished run gets an immediate terminal response (full
// backfill, no live events, no hang) rather than blocking forever.
func TestServer_RunAttach_AlreadyFinished(t *testing.T) {
	t.Parallel()
	wm, db := newTestWorkspaceManager(t)
	task := newTestTask(t, wm, "")
	runner := newTestRunner(wm)
	srv := newTestWSServer(t, wm, runner, db, "tok")

	starter := dialWS(t, srv, "tok")
	sendRequest(t, starter, "1", "task.prompt", map[string]any{
		"taskId": task.ID, "provider": "glm", "prompt": "hi",
	})
	var runID string
	deadline := time.Now().Add(5 * time.Second)
	for {
		env := readEnvelopeFor(t, starter, "1", time.Until(deadline))
		if env.Event != "" {
			continue
		}
		if env.Error != nil {
			t.Fatalf("task.prompt error = %v", env.Error.Message)
		}
		var result taskPromptResult
		if err := json.Unmarshal(env.Result, &result); err != nil {
			t.Fatalf("decode task.prompt result: %v", err)
		}
		runID = result.RunID
		break
	}
	if runID == "" {
		t.Fatal("task.prompt result did not include a runId")
	}

	attacher := dialWS(t, srv, "tok")
	sendRequest(t, attacher, "attach", "run.attach", map[string]any{"runId": runID})
	var term envelope
	deadline = time.Now().Add(5 * time.Second)
	for {
		env := readEnvelopeFor(t, attacher, "attach", time.Until(deadline))
		if env.Event != "" {
			continue
		}
		term = env
		break
	}
	if term.Error != nil {
		t.Fatalf("run.attach on a finished run: error = %v, want success", term.Error.Message)
	}
	var result taskPromptResult
	if err := json.Unmarshal(term.Result, &result); err != nil {
		t.Fatalf("decode run.attach result: %v", err)
	}
	if result.StopReason != "end_turn" {
		t.Fatalf("StopReason = %q, want %q", result.StopReason, "end_turn")
	}
}

// TestServer_RunStop_CrossConnection proves run.stop from a connection
// that did not start the run actually cancels it -- the run.stop-specific
// path through Registry.Stop, distinct from task.cancel's same-connection
// mechanism.
func TestServer_RunStop_CrossConnection(t *testing.T) {
	t.Parallel()
	wm, db := newTestWorkspaceManager(t)
	task := newTestTask(t, wm, "hang")
	runner := newTestRunner(wm)
	srv := newTestWSServer(t, wm, runner, db, "tok")

	starter := dialWS(t, srv, "tok")
	sendRequest(t, starter, "1", "task.prompt", map[string]any{
		"taskId": task.ID, "provider": "glm", "prompt": "hi",
	})
	chunk := readEnvelopeFor(t, starter, "1", 5*time.Second)
	if chunk.Event != "chunk" {
		t.Fatalf("first message = %+v, want a chunk event", chunk)
	}

	sendRequest(t, starter, "list", "run.list", nil)
	listResp := readEnvelopeFor(t, starter, "list", 5*time.Second)
	var summaries []runs.RunSummary
	if err := json.Unmarshal(listResp.Result, &summaries); err != nil {
		t.Fatalf("decode run.list result: %v", err)
	}
	if len(summaries) != 1 {
		t.Fatalf("got %d runs, want 1", len(summaries))
	}
	runID := summaries[0].ID

	stopper := dialWS(t, srv, "tok")
	start := time.Now()
	sendRequest(t, stopper, "stop", "run.stop", map[string]any{"runId": runID})
	stopResp := readEnvelopeFor(t, stopper, "stop", 5*time.Second)
	if stopResp.Error != nil {
		t.Fatalf("run.stop error = %v", stopResp.Error.Message)
	}

	// task.prompt's own connection must observe the run end (as an error
	// terminal response, matching task.prompt's cancel semantics) promptly
	// -- proving run.stop actually reached the subprocess rather than just
	// flipping a flag nobody acted on.
	term := readEnvelopeFor(t, starter, "1", 5*time.Second)
	if elapsed := time.Since(start); elapsed > 5*time.Second {
		t.Fatalf("run.stop took %s to take effect, want well under the fake agent's 1h hang", elapsed)
	}
	if term.Error == nil {
		t.Fatal("task.prompt after run.stop from another connection: error = nil, want an error")
	}

	sendRequest(t, stopper, "logs", "run.logs", map[string]any{"runId": runID})
	logsResp := readEnvelopeFor(t, stopper, "logs", 5*time.Second)
	if logsResp.Error != nil {
		t.Fatalf("run.logs error = %v", logsResp.Error.Message)
	}
	var logs runLogsResult
	if err := json.Unmarshal(logsResp.Result, &logs); err != nil {
		t.Fatalf("decode run.logs result: %v", err)
	}
	if logs.Status != string(runs.StatusStopped) {
		t.Fatalf("run.logs status = %q, want %q", logs.Status, runs.StatusStopped)
	}
}

// TestServer_RunAttach_DetachDoesNotStopRun proves a run.attach subscriber
// disconnecting (here: its own request cancelled via task.cancel) leaves
// the run running -- only run.stop does that.
func TestServer_RunAttach_DetachDoesNotStopRun(t *testing.T) {
	t.Parallel()
	wm, db := newTestWorkspaceManager(t)
	task := newTestTask(t, wm, "hang")
	runner := newTestRunner(wm)
	srv := newTestWSServer(t, wm, runner, db, "tok")

	starter := dialWS(t, srv, "tok")
	sendRequest(t, starter, "1", "task.prompt", map[string]any{
		"taskId": task.ID, "provider": "glm", "prompt": "hi",
	})
	readEnvelopeFor(t, starter, "1", 5*time.Second) // first chunk

	sendRequest(t, starter, "list", "run.list", nil)
	listResp := readEnvelopeFor(t, starter, "list", 5*time.Second)
	var summaries []runs.RunSummary
	if err := json.Unmarshal(listResp.Result, &summaries); err != nil {
		t.Fatalf("decode run.list result: %v", err)
	}
	runID := summaries[0].ID

	watcher := dialWS(t, srv, "tok")
	sendRequest(t, watcher, "attach", "run.attach", map[string]any{"runId": runID})
	attachChunk := readEnvelopeFor(t, watcher, "attach", 5*time.Second)
	if attachChunk.Event != "chunk" {
		t.Fatalf("run.attach first message = %+v, want a chunk event", attachChunk)
	}

	sendCancel(t, watcher, "attach")
	term := readEnvelopeFor(t, watcher, "attach", 5*time.Second)
	if term.Error == nil {
		t.Fatal("run.attach after task.cancel: error = nil, want an error (the attach request itself was cancelled)")
	}

	// The run itself must still be running: a fresh run.logs from a third
	// connection proves detaching the attach didn't stop it.
	checker := dialWS(t, srv, "tok")
	sendRequest(t, checker, "logs", "run.logs", map[string]any{"runId": runID})
	logsResp := readEnvelopeFor(t, checker, "logs", 5*time.Second)
	if logsResp.Error != nil {
		t.Fatalf("run.logs error = %v", logsResp.Error.Message)
	}
	var logs runLogsResult
	if err := json.Unmarshal(logsResp.Result, &logs); err != nil {
		t.Fatalf("decode run.logs result: %v", err)
	}
	if logs.Status != string(runs.StatusRunning) {
		t.Fatalf("run.logs status = %q after detaching a run.attach, want still %q", logs.Status, runs.StatusRunning)
	}

	// Clean up: actually stop the run so the test doesn't leak the
	// fake agent subprocess past this test's lifetime.
	sendRequest(t, checker, "stop", "run.stop", map[string]any{"runId": runID})
	readEnvelopeFor(t, checker, "stop", 5*time.Second)
}

// TestServer_RunLogs_Tail proves run.logs honors tail, returning only the
// last N events instead of the full history.
func TestServer_RunLogs_Tail(t *testing.T) {
	t.Parallel()
	wm, db := newTestWorkspaceManager(t)
	task := newTestTask(t, wm, "")
	runner := newTestRunner(wm)
	srv := newTestWSServer(t, wm, runner, db, "tok")
	ws := dialWS(t, srv, "tok")

	sendRequest(t, ws, "1", "task.prompt", map[string]any{
		"taskId": task.ID, "provider": "glm", "prompt": "hi",
	})
	var runID string
	deadline := time.Now().Add(5 * time.Second)
	for {
		env := readEnvelopeFor(t, ws, "1", time.Until(deadline))
		if env.Event != "" {
			continue
		}
		var result taskPromptResult
		if err := json.Unmarshal(env.Result, &result); err != nil {
			t.Fatalf("decode task.prompt result: %v", err)
		}
		runID = result.RunID
		break
	}

	sendRequest(t, ws, "full", "run.logs", map[string]any{"runId": runID})
	fullResp := readEnvelopeFor(t, ws, "full", 5*time.Second)
	var full runLogsResult
	if err := json.Unmarshal(fullResp.Result, &full); err != nil {
		t.Fatalf("decode run.logs result: %v", err)
	}
	full.Events = withoutUsage(full.Events)
	if len(full.Events) != 3 {
		t.Fatalf("full run.logs events = %d, want 3", len(full.Events))
	}

	sendRequest(t, ws, "tail", "run.logs", map[string]any{"runId": runID, "tail": 1})
	tailResp := readEnvelopeFor(t, ws, "tail", 5*time.Second)
	var tail runLogsResult
	if err := json.Unmarshal(tailResp.Result, &tail); err != nil {
		t.Fatalf("decode run.logs (tail) result: %v", err)
	}
	if len(tail.Events) != 1 {
		t.Fatalf("tailed run.logs events = %d, want 1", len(tail.Events))
	}
	if !reflect.DeepEqual(tail.Events[0], full.Events[len(full.Events)-1]) {
		t.Fatalf("tailed event = %+v, want the last full event %+v", tail.Events[0], full.Events[len(full.Events)-1])
	}
	if tail.Status != string(runs.StatusDone) {
		t.Fatalf("run.logs (tail) status = %q, want %q", tail.Status, runs.StatusDone)
	}
}

// TestServer_RunLogs_StructuredEvents proves run.logs surfaces the new
// event kinds ((removed 2026-12-09, see git history)) -- "thinking",
// "user_message", and "tool_call" -- alongside the existing "chunk"/"done",
// using the fake ACP agent's "structured" scenario.
func TestServer_RunLogs_StructuredEvents(t *testing.T) {
	t.Parallel()
	wm, db := newTestWorkspaceManager(t)
	task := newTestTask(t, wm, "structured")
	runner := newTestRunner(wm)
	srv := newTestWSServer(t, wm, runner, db, "tok")
	ws := dialWS(t, srv, "tok")

	sendRequest(t, ws, "1", "task.prompt", map[string]any{
		"taskId": task.ID, "provider": "glm", "prompt": "hi",
	})
	var runID string
	deadline := time.Now().Add(5 * time.Second)
	for {
		env := readEnvelopeFor(t, ws, "1", time.Until(deadline))
		if env.Event != "" {
			continue
		}
		var result taskPromptResult
		if err := json.Unmarshal(env.Result, &result); err != nil {
			t.Fatalf("decode task.prompt result: %v", err)
		}
		runID = result.RunID
		break
	}

	sendRequest(t, ws, "logs", "run.logs", map[string]any{"runId": runID})
	logsResp := readEnvelopeFor(t, ws, "logs", 5*time.Second)
	var logs runLogsResult
	if err := json.Unmarshal(logsResp.Result, &logs); err != nil {
		t.Fatalf("decode run.logs result: %v", err)
	}

	var types []string
	for _, e := range withoutUsage(logs.Events) {
		types = append(types, e.Type)
	}
	want := []string{"raw", "thinking", "user_message", "tool_call", "tool_call", "chunk", "done"}
	if !reflect.DeepEqual(types, want) {
		t.Fatalf("run.logs event types = %v, want %v", types, want)
	}

	// The fakeagent's "structured" scenario leads with a "plan" update, a
	// kind acpEvent doesn't recognize -- proving it surfaces as a "raw"
	// entry instead of being dropped
	// ((removed 2026-12-09, see git history)).
	rawEvent := logs.Events[0]
	if rawEvent.Kind != "plan" || len(rawEvent.Payload) == 0 {
		t.Fatalf("raw entry = %+v, want kind %q with a non-empty payload", rawEvent, "plan")
	}

	toolStart := logs.Events[3]
	if toolStart.ToolCallID != "tc-1" || toolStart.ToolName != "execute" || toolStart.Title != "Run tests" || toolStart.Status != "running" {
		t.Fatalf("first tool_call entry = %+v, want a running tc-1/execute call titled %q", toolStart, "Run tests")
	}
	toolDone := logs.Events[4]
	if toolDone.ToolCallID != "tc-1" || toolDone.Status != "success" || len(toolDone.Result) == 0 {
		t.Fatalf("second tool_call entry = %+v, want tc-1 completed as success with a result", toolDone)
	}

	// Decoding into runLogEvent above proves the Go fields round-trip,
	// not the wire keys the UI track actually codes against. Re-decode
	// untyped and pin those keys to exactly what
	// (removed 2026-12-09, see git history) documents -- a
	// `json:` tag typo here is invisible to every other assertion.
	var untyped struct {
		Events []map[string]json.RawMessage `json:"events"`
	}
	if err := json.Unmarshal(logsResp.Result, &untyped); err != nil {
		t.Fatalf("re-decode run.logs result untyped: %v", err)
	}
	for _, key := range []string{"type", "kind", "payload"} {
		if _, ok := untyped.Events[0][key]; !ok {
			t.Errorf("raw entry has no %q key: %v", key, untyped.Events[0])
		}
	}
	for _, key := range []string{"type", "toolCallId", "toolName", "title", "status", "input"} {
		if _, ok := untyped.Events[3][key]; !ok {
			t.Errorf("tool_call start entry has no %q key: %v", key, untyped.Events[3])
		}
	}
	for _, key := range []string{"type", "toolCallId", "status", "result"} {
		if _, ok := untyped.Events[4][key]; !ok {
			t.Errorf("tool_call completion entry has no %q key: %v", key, untyped.Events[4])
		}
	}
	// A partial update must not restate fields it didn't change --
	// omitting them is what tells a merging client "unchanged".
	for _, key := range []string{"toolName", "title", "input"} {
		if _, ok := untyped.Events[4][key]; ok {
			t.Errorf("tool_call completion entry unexpectedly restates %q: %v", key, untyped.Events[4])
		}
	}
}

// TestServer_RunLogs_PreExistingEventsStillDecode proves run.logs for a
// run whose events were persisted before
// (removed 2026-12-09, see git history) (the old four-field JSON
// shape, no toolCallId/toolName/etc.) still decodes and returns its text
// events unchanged -- the back-compat guarantee that ADR's Compatibility
// strategy commits to.
func TestServer_RunLogs_PreExistingEventsStillDecode(t *testing.T) {
	t.Parallel()
	wm, db := newTestWorkspaceManager(t)
	task := newTestTask(t, wm, "")
	runner := newTestRunner(wm)

	now := time.Now().UTC()
	runID := "pre-existing-run"
	if _, err := db.CreateRun(store.Run{
		ID: runID, TaskID: task.ID, Provider: "glm", Prompt: "hi",
		Status: "done", StartedAt: now, FinishedAt: &now, StopReason: "end_turn",
	}); err != nil {
		t.Fatalf("store.CreateRun() error = %v", err)
	}
	// The exact JSON shape persisted before this ADR: only the four
	// original fields, none of the tool-call additions.
	// Every one of the four original EventType integers, not just the two
	// text-shaped ones: EventType is persisted as a bare int, so this is
	// what catches a new constant inserted anywhere but the end of the
	// enum (which would silently re-interpret every historical row).
	oldEvents := []string{
		`{"type":0,"text":"hello "}`,
		`{"type":2,"permissionRequestId":"req-1","permissionSummary":"run ls","permissionOptions":[{"id":"allow-1","label":"Allow","kind":"allow_once"}]}`,
		`{"type":3,"permissionRequestId":"req-1","permissionOptionId":"allow-1"}`,
		`{"type":0,"text":"world!"}`,
		`{"type":1,"stopReason":"end_turn"}`,
	}
	for i, data := range oldEvents {
		if _, err := db.AppendRunEvent(runID, int64(i), data); err != nil {
			t.Fatalf("store.AppendRunEvent(%d) error = %v", i, err)
		}
	}

	// The server's Registry rehydrates from db at construction, so it
	// picks up the run + events inserted above exactly as if they'd been
	// written by a previous daemon process.
	srv := newTestWSServer(t, wm, runner, db, "tok")
	ws := dialWS(t, srv, "tok")

	sendRequest(t, ws, "logs", "run.logs", map[string]any{"runId": runID})
	logsResp := readEnvelopeFor(t, ws, "logs", 5*time.Second)
	if logsResp.Error != nil {
		t.Fatalf("run.logs error = %v", logsResp.Error.Message)
	}
	var logs runLogsResult
	if err := json.Unmarshal(logsResp.Result, &logs); err != nil {
		t.Fatalf("decode run.logs result: %v", err)
	}

	if len(logs.Events) != 5 {
		t.Fatalf("run.logs events = %+v, want 5", logs.Events)
	}
	if logs.Events[0].Type != "chunk" || logs.Events[0].Text != "hello " {
		t.Fatalf("event[0] = %+v, want chunk %q", logs.Events[0], "hello ")
	}
	if e := logs.Events[1]; e.Type != "permission_request" || e.RequestID != "req-1" ||
		e.Summary != "run ls" || len(e.Options) != 1 || e.Options[0].ID != "allow-1" {
		t.Fatalf("event[1] = %+v, want the recorded permission_request", e)
	}
	if e := logs.Events[2]; e.Type != "permission_resolved" || e.RequestID != "req-1" || e.OptionID != "allow-1" {
		t.Fatalf("event[2] = %+v, want the recorded permission_resolved", e)
	}
	if logs.Events[3].Type != "chunk" || logs.Events[3].Text != "world!" {
		t.Fatalf("event[3] = %+v, want chunk %q", logs.Events[3], "world!")
	}
	if logs.Events[4].Type != "done" || logs.Events[4].StopReason != "end_turn" {
		t.Fatalf("event[4] = %+v, want done/end_turn", logs.Events[4])
	}
	if logs.Status != string(runs.StatusDone) {
		t.Fatalf("run.logs status = %q, want %q", logs.Status, runs.StatusDone)
	}
}

// TestServer_TaskCancel_OnlyAffectsItsOwnRequest proves task.cancel
// targeting a run.attach request doesn't touch a task.prompt-started run
// it's merely watching -- task.cancel is scoped to a request id on one
// connection, not to a run.
func TestServer_TaskCancel_OnlyAffectsItsOwnRequest(t *testing.T) {
	t.Parallel()
	wm, db := newTestWorkspaceManager(t)
	task := newTestTask(t, wm, "hang")
	runner := newTestRunner(wm)
	srv := newTestWSServer(t, wm, runner, db, "tok")
	ws := dialWS(t, srv, "tok")

	sendRequest(t, ws, "1", "task.prompt", map[string]any{
		"taskId": task.ID, "provider": "glm", "prompt": "hi",
	})
	readEnvelopeFor(t, ws, "1", 5*time.Second) // first chunk

	sendRequest(t, ws, "list", "run.list", nil)
	listResp := readEnvelopeFor(t, ws, "list", 5*time.Second)
	var summaries []runs.RunSummary
	if err := json.Unmarshal(listResp.Result, &summaries); err != nil {
		t.Fatalf("decode run.list result: %v", err)
	}
	runID := summaries[0].ID

	sendRequest(t, ws, "attach", "run.attach", map[string]any{"runId": runID})
	readEnvelopeFor(t, ws, "attach", 5*time.Second) // backfilled chunk

	// Cancel the *attach* request, not the original task.prompt one.
	sendCancel(t, ws, "attach")
	term := readEnvelopeFor(t, ws, "attach", 5*time.Second)
	if term.Error == nil {
		t.Fatal("run.attach after its own task.cancel: error = nil, want an error")
	}

	// task.prompt's own request must still be in flight -- unaffected by
	// cancelling the unrelated attach request id.
	sendRequest(t, ws, "logs", "run.logs", map[string]any{"runId": runID})
	logsResp := readEnvelopeFor(t, ws, "logs", 5*time.Second)
	var logs runLogsResult
	if err := json.Unmarshal(logsResp.Result, &logs); err != nil {
		t.Fatalf("decode run.logs result: %v", err)
	}
	if logs.Status != string(runs.StatusRunning) {
		t.Fatalf("run.logs status = %q, want still %q", logs.Status, runs.StatusRunning)
	}

	sendCancel(t, ws, "1")
	promptTerm := readEnvelopeFor(t, ws, "1", 5*time.Second)
	if promptTerm.Error == nil {
		t.Fatal("task.prompt after its own task.cancel: error = nil, want an error")
	}
}

// TestServer_ConnectionClose_StopsTaskPromptRun proves a task.prompt
// run's underlying subprocess doesn't outlive the connection that started
// it closing -- task.prompt's implicit attach stops the run on context
// cancellation (see handleTaskPrompt), and a closed WebSocket connection
// cancels its in-flight requests' contexts (conn.serve) the same way
// task.cancel does.
func TestServer_ConnectionClose_StopsTaskPromptRun(t *testing.T) {
	t.Parallel()
	wm, db := newTestWorkspaceManager(t)
	task := newTestTask(t, wm, "hang")
	runner := newTestRunner(wm)
	srv := newTestWSServer(t, wm, runner, db, "tok")
	ws := dialWS(t, srv, "tok")

	sendRequest(t, ws, "1", "task.prompt", map[string]any{
		"taskId": task.ID, "provider": "glm", "prompt": "hi",
	})
	readEnvelopeFor(t, ws, "1", 5*time.Second) // first chunk

	sendRequest(t, ws, "list", "run.list", nil)
	listResp := readEnvelopeFor(t, ws, "list", 5*time.Second)
	var summaries []runs.RunSummary
	if err := json.Unmarshal(listResp.Result, &summaries); err != nil {
		t.Fatalf("decode run.list result: %v", err)
	}
	runID := summaries[0].ID

	if err := ws.Close(); err != nil {
		t.Fatalf("ws.Close() error = %v", err)
	}

	checker := dialWS(t, srv, "tok")
	deadline := time.Now().Add(5 * time.Second)
	for {
		sendRequest(t, checker, "logs", "run.logs", map[string]any{"runId": runID})
		logsResp := readEnvelopeFor(t, checker, "logs", time.Until(deadline))
		if logsResp.Error != nil {
			t.Fatalf("run.logs error = %v", logsResp.Error.Message)
		}
		var logs runLogsResult
		if err := json.Unmarshal(logsResp.Result, &logs); err != nil {
			t.Fatalf("decode run.logs result: %v", err)
		}
		if logs.Status != string(runs.StatusRunning) {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("run's status is still %q 5s after its starting connection closed, want it stopped", logs.Status)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// TestServer_RunRespondPermission_CrossConnection proves run.respondPermission
// from a connection that did not start (or attach to) the run answers its
// pending permission request and the blocked turn continues, reflecting
// that exact choice -- mirroring run.stop's existing cross-connection test
// pattern (TestServer_RunStop_CrossConnection above). It also proves the
// request/resolution round trip is visible on the watching connection as
// its own named events ("permission_request"/"permission_resolved"),
// distinct from a plain "chunk".
func TestServer_RunRespondPermission_CrossConnection(t *testing.T) {
	t.Parallel()
	wm, db := newTestWorkspaceManager(t)
	task := newTestTask(t, wm, "permission")
	runner := newTestRunner(wm)
	srv := newTestWSServer(t, wm, runner, db, "tok")

	starter := dialWS(t, srv, "tok")
	sendRequest(t, starter, "1", "task.prompt", map[string]any{
		"taskId": task.ID, "provider": "glm", "prompt": "hi",
	})

	permEnv := readEnvelopeFor(t, starter, "1", 5*time.Second)
	if permEnv.Event != "permission_request" {
		t.Fatalf("first message = %+v, want a permission_request event", permEnv)
	}
	var req permissionRequestParams
	if err := json.Unmarshal(permEnv.Params, &req); err != nil {
		t.Fatalf("decode permission_request params: %v", err)
	}
	if req.RequestID == "" {
		t.Fatal("permission_request event's requestId is empty")
	}
	if req.Summary != "Run a risky command" {
		t.Fatalf("permission_request summary = %q, want %q", req.Summary, "Run a risky command")
	}
	if len(req.Options) != 2 || req.Options[0].ID != "allow-1" || req.Options[1].ID != "deny-1" {
		t.Fatalf("permission_request options = %+v, want allow-1 then deny-1", req.Options)
	}

	sendRequest(t, starter, "list", "run.list", nil)
	listResp := readEnvelopeFor(t, starter, "list", 5*time.Second)
	var summaries []runs.RunSummary
	if err := json.Unmarshal(listResp.Result, &summaries); err != nil {
		t.Fatalf("decode run.list result: %v", err)
	}
	runID := summaries[0].ID

	// A different connection than the one watching the run answers it.
	responder := dialWS(t, srv, "tok")
	sendRequest(t, responder, "respond", "run.respondPermission", map[string]any{
		"runId": runID, "requestId": req.RequestID, "optionId": "allow-1",
	})
	respondResp := readEnvelopeFor(t, responder, "respond", 5*time.Second)
	if respondResp.Error != nil {
		t.Fatalf("run.respondPermission error = %v", respondResp.Error.Message)
	}
	if string(respondResp.Result) != "{}" {
		t.Fatalf("a respond without a reason must keep returning {}, got %s", respondResp.Result)
	}

	resolvedEnv := readEnvelopeFor(t, starter, "1", 5*time.Second)
	if resolvedEnv.Event != "permission_resolved" {
		t.Fatalf("message after respondPermission = %+v, want a permission_resolved event", resolvedEnv)
	}
	var resolved permissionResolvedParams
	if err := json.Unmarshal(resolvedEnv.Params, &resolved); err != nil {
		t.Fatalf("decode permission_resolved params: %v", err)
	}
	if resolved.RequestID != req.RequestID || resolved.OptionID != "allow-1" {
		t.Fatalf("permission_resolved = %+v, want requestId=%q optionId=%q", resolved, req.RequestID, "allow-1")
	}
	if resolved.Reason != "human" {
		t.Fatalf("permission_resolved Reason = %q, want %q -- a real run.respondPermission call must be distinguishable from an auto-resolution", resolved.Reason, "human")
	}

	finalChunk := readEnvelopeFor(t, starter, "1", 5*time.Second)
	if finalChunk.Event != "chunk" {
		t.Fatalf("message after permission_resolved = %+v, want the agent's post-decision chunk", finalChunk)
	}
	var chunkParams taskChunkParams
	if err := json.Unmarshal(finalChunk.Params, &chunkParams); err != nil {
		t.Fatalf("decode chunk params: %v", err)
	}
	if chunkParams.Text != "chose:allow-1" {
		t.Fatalf("final chunk text = %q, want %q (the fake agent's echo of the chosen option)", chunkParams.Text, "chose:allow-1")
	}

	term := readEnvelopeFor(t, starter, "1", 5*time.Second)
	if term.Event == "usage" {
		term = readEnvelopeFor(t, starter, "1", 5*time.Second)
	}
	if term.Error != nil {
		t.Fatalf("task.prompt terminal error = %v, want success", term.Error.Message)
	}
	var result taskPromptResult
	if err := json.Unmarshal(term.Result, &result); err != nil {
		t.Fatalf("decode task.prompt result: %v", err)
	}
	if result.StopReason != "end_turn" {
		t.Fatalf("StopReason = %q, want %q", result.StopReason, "end_turn")
	}
}

// TestServer_RunLogs_ShowsPermissionRequestAndResolved proves run.logs
// renders both new event types with their real data (requestId/summary/
// options, and requestId/optionId respectively) rather than falling
// through toRunLogEvent's default branch, which would otherwise silently
// mis-render either one as an empty/wrong "chunk" entry -- a real, specific
// risk this test exists to rule out, not just exercise the happy path.
func TestServer_RunLogs_ShowsPermissionRequestAndResolved(t *testing.T) {
	t.Parallel()
	wm, db := newTestWorkspaceManager(t)
	task := newTestTask(t, wm, "permission")
	runner := newTestRunner(wm)
	srv := newTestWSServer(t, wm, runner, db, "tok")
	ws := dialWS(t, srv, "tok")

	sendRequest(t, ws, "1", "task.prompt", map[string]any{
		"taskId": task.ID, "provider": "glm", "prompt": "hi",
	})
	permEnv := readEnvelopeFor(t, ws, "1", 5*time.Second)
	var req permissionRequestParams
	if err := json.Unmarshal(permEnv.Params, &req); err != nil {
		t.Fatalf("decode permission_request params: %v", err)
	}

	sendRequest(t, ws, "list", "run.list", nil)
	listResp := readEnvelopeFor(t, ws, "list", 5*time.Second)
	var summaries []runs.RunSummary
	if err := json.Unmarshal(listResp.Result, &summaries); err != nil {
		t.Fatalf("decode run.list result: %v", err)
	}
	runID := summaries[0].ID

	// run.logs while the request is still pending (unanswered): must show
	// the permission_request entry correctly, with no resolution yet.
	sendRequest(t, ws, "logs1", "run.logs", map[string]any{"runId": runID})
	logsResp1 := readEnvelopeFor(t, ws, "logs1", 5*time.Second)
	var logs1 runLogsResult
	if err := json.Unmarshal(logsResp1.Result, &logs1); err != nil {
		t.Fatalf("decode run.logs result: %v", err)
	}
	var sawPending bool
	for _, e := range logs1.Events {
		if e.Type == "permission_resolved" {
			t.Fatalf("run.logs shows a permission_resolved entry before the request was answered: %+v", logs1.Events)
		}
		if e.Type == "permission_request" {
			sawPending = true
			if e.RequestID != req.RequestID {
				t.Fatalf("run.logs permission_request RequestID = %q, want %q", e.RequestID, req.RequestID)
			}
			if e.Summary != "Run a risky command" {
				t.Fatalf("run.logs permission_request Summary = %q, want %q", e.Summary, "Run a risky command")
			}
			if len(e.Options) != 2 {
				t.Fatalf("run.logs permission_request Options = %+v, want 2", e.Options)
			}
			if e.Text != "" {
				t.Fatalf("run.logs permission_request Text = %q, want empty (not mis-rendered as a chunk)", e.Text)
			}
		}
	}
	if !sawPending {
		t.Fatalf("run.logs does not show the pending permission_request: %+v", logs1.Events)
	}

	sendRequest(t, ws, "respond", "run.respondPermission", map[string]any{
		"runId": runID, "requestId": req.RequestID, "optionId": "deny-1",
	})
	if resp := readEnvelopeFor(t, ws, "respond", 5*time.Second); resp.Error != nil {
		t.Fatalf("run.respondPermission error = %v", resp.Error.Message)
	}

	// Drain the rest of the streamed task.prompt turn.
	deadline := time.Now().Add(5 * time.Second)
	for {
		env := readEnvelopeFor(t, ws, "1", time.Until(deadline))
		if env.Event == "" {
			break
		}
	}

	// run.logs after the run finished: the permission_resolved entry must
	// carry the exact requestId/optionId, not an empty/wrong chunk.
	sendRequest(t, ws, "logs2", "run.logs", map[string]any{"runId": runID})
	logsResp2 := readEnvelopeFor(t, ws, "logs2", 5*time.Second)
	var logs2 runLogsResult
	if err := json.Unmarshal(logsResp2.Result, &logs2); err != nil {
		t.Fatalf("decode run.logs result: %v", err)
	}
	var sawResolved bool
	for _, e := range logs2.Events {
		if e.Type == "permission_resolved" {
			sawResolved = true
			if e.RequestID != req.RequestID || e.OptionID != "deny-1" {
				t.Fatalf("run.logs permission_resolved = %+v, want RequestID=%q OptionID=%q", e, req.RequestID, "deny-1")
			}
			if e.Reason != "human" {
				t.Fatalf("run.logs permission_resolved Reason = %q, want %q", e.Reason, "human")
			}
			if e.Text != "" {
				t.Fatalf("run.logs permission_resolved Text = %q, want empty (not mis-rendered as a chunk)", e.Text)
			}
		}
	}
	if !sawResolved {
		t.Fatalf("run.logs does not show the permission_resolved entry after answering: %+v", logs2.Events)
	}
}

// TestServer_RunStart_KimiProvider proves the wire path recognizes
// provider "kimi" end to end: wsapi decodes p.Provider as a bare
// taskrunner.Provider string with no allowlist of its own (see
// handleRunStart), so this exercises the real dependency -- that
// taskrunner.ProviderKimi is wired all the way through runs.Registry.Start
// -> taskrunner.Runner.RunPrompt -- not just taskrunner in isolation.
func TestServer_RunStart_KimiProvider(t *testing.T) {
	t.Parallel()
	wm, db := newTestWorkspaceManager(t)
	task := newTestTask(t, wm, "")
	runner := taskrunner.New(wm, taskrunner.WithACPCommand(taskrunner.ProviderKimi, []string{fakeACPAgentPath}))
	srv := newTestWSServer(t, wm, runner, db, "tok")
	ws := dialWS(t, srv, "tok")

	sendRequest(t, ws, "1", "run.start", map[string]any{
		"taskId": task.ID, "provider": "kimi", "prompt": "hi",
	})
	resp := readEnvelopeFor(t, ws, "1", 5*time.Second)
	if resp.Error != nil {
		t.Fatalf("run.start error = %v", resp.Error.Message)
	}
	var started runStartResult
	if err := json.Unmarshal(resp.Result, &started); err != nil {
		t.Fatalf("decode run.start result: %v", err)
	}

	sendRequest(t, ws, "2", "run.logs", map[string]any{"runId": started.RunID})
	deadline := time.Now().Add(5 * time.Second)
	var logs runLogsResult
	for {
		env := readEnvelopeFor(t, ws, "2", time.Until(deadline))
		if err := json.Unmarshal(env.Result, &logs); err != nil {
			t.Fatalf("decode run.logs result: %v", err)
		}
		if logs.Status == string(runs.StatusDone) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for kimi run to finish, last status %q", logs.Status)
		}
		sendRequest(t, ws, "2", "run.logs", map[string]any{"runId": started.RunID})
	}
	logs.Events = withoutUsage(logs.Events)
	if len(logs.Events) != 3 {
		t.Fatalf("run.logs events = %d, want 3: %+v", len(logs.Events), logs.Events)
	}
}

// TestServer_RunStart_CodexNativeProvider proves the wire path recognizes
// provider "codex-native" end to end, mirroring
// TestServer_RunStart_KimiProvider but through Runner's non-ACP
// runCodexNative path.
func TestServer_RunStart_CodexNativeProvider(t *testing.T) {
	t.Parallel()
	wm, db := newTestWorkspaceManager(t)
	task := newTestTask(t, wm, "")
	runner := taskrunner.New(wm, taskrunner.WithCodexCommand([]string{fakeCodexAgentPath}))
	srv := newTestWSServer(t, wm, runner, db, "tok")
	ws := dialWS(t, srv, "tok")

	sendRequest(t, ws, "1", "run.start", map[string]any{
		"taskId": task.ID, "provider": "codex-native", "prompt": "hi",
	})
	resp := readEnvelopeFor(t, ws, "1", 5*time.Second)
	if resp.Error != nil {
		t.Fatalf("run.start error = %v", resp.Error.Message)
	}
	var started runStartResult
	if err := json.Unmarshal(resp.Result, &started); err != nil {
		t.Fatalf("decode run.start result: %v", err)
	}

	sendRequest(t, ws, "2", "run.logs", map[string]any{"runId": started.RunID})
	deadline := time.Now().Add(5 * time.Second)
	var logs runLogsResult
	for {
		env := readEnvelopeFor(t, ws, "2", time.Until(deadline))
		if err := json.Unmarshal(env.Result, &logs); err != nil {
			t.Fatalf("decode run.logs result: %v", err)
		}
		if logs.Status == string(runs.StatusDone) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for codex-native run to finish, last status %q", logs.Status)
		}
		sendRequest(t, ws, "2", "run.logs", map[string]any{"runId": started.RunID})
	}
	logs.Events = withoutUsage(logs.Events)
	if len(logs.Events) != 3 {
		t.Fatalf("run.logs events = %d, want 3: %+v", len(logs.Events), logs.Events)
	}
}

// TestServer_RunStart_InvalidThinkingLevel_IsAClearError is
// thinkingLevel's counterpart to TestServer_RunStart_PermissionSettings: an
// unrecognized value is rejected with a clear error, not silently coerced
// to taskrunner.ThinkingLevelUnspecified.
func TestServer_RunStart_InvalidThinkingLevel_IsAClearError(t *testing.T) {
	t.Parallel()
	wm, db := newTestWorkspaceManager(t)
	task := newTestTask(t, wm, "")
	runner := newTestRunner(wm)
	srv := newTestWSServer(t, wm, runner, db, "tok")
	ws := dialWS(t, srv, "tok")

	sendRequest(t, ws, "1", "run.start", map[string]any{
		"taskId": task.ID, "provider": "claude-native", "prompt": "hi", "thinkingLevel": "maximum-overdrive",
	})
	resp := readEnvelopeFor(t, ws, "1", 5*time.Second)
	if resp.Error == nil {
		t.Fatal("run.start with an invalid thinkingLevel: error = nil, want a clear error")
	}
}

// TestServer_RunConfigOptions_GLM_RealSelectRoundTrip proves
// run.listConfigOptions/run.setConfigOption's wire response carries a real
// ACP select option's enumerated choices (fakeagent's scripted
// "thinking-level" option) under the "options" field -- what the
// frontend's live-view control (task-move-approval-thinking.md's Item 3)
// reads to render real named choices instead of a bare id field -- and
// that setting an unrecognized configId surfaces the daemon's error rather
// than silently no-op'ing. The "hang" scenario keeps the run's session
// live (blocks after its first chunk) so set actually reaches it.
func TestServer_RunConfigOptions_GLM_RealSelectRoundTrip(t *testing.T) {
	t.Parallel()
	wm, db := newTestWorkspaceManager(t)
	task := newTestTask(t, wm, "hang")
	runner := newTestRunner(wm)
	srv := newTestWSServer(t, wm, runner, db, "tok")
	ws := dialWS(t, srv, "tok")

	sendRequest(t, ws, "1", "run.start", map[string]any{
		"taskId": task.ID, "provider": "glm", "prompt": "hi",
	})
	resp := readEnvelopeFor(t, ws, "1", 5*time.Second)
	if resp.Error != nil {
		t.Fatalf("run.start error = %v", resp.Error.Message)
	}
	var started runStartResult
	if err := json.Unmarshal(resp.Result, &started); err != nil {
		t.Fatalf("decode run.start result: %v", err)
	}
	t.Cleanup(func() {
		sendRequest(t, ws, "stop", "run.stop", map[string]any{"runId": started.RunID})
		_ = readEnvelopeFor(t, ws, "stop", 5*time.Second)
	})

	// Wait for the session to actually exist (at least one recorded event)
	// before listing options -- same reasoning as the Registry-level test.
	deadline := time.Now().Add(5 * time.Second)
	var logs runLogsResult
	for {
		sendRequest(t, ws, "2", "run.logs", map[string]any{"runId": started.RunID})
		env := readEnvelopeFor(t, ws, "2", time.Until(deadline))
		if err := json.Unmarshal(env.Result, &logs); err != nil {
			t.Fatalf("decode run.logs result: %v", err)
		}
		if len(logs.Events) > 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for the run's first event")
		}
	}

	sendRequest(t, ws, "3", "run.listConfigOptions", map[string]any{"runId": started.RunID})
	resp = readEnvelopeFor(t, ws, "3", 5*time.Second)
	if resp.Error != nil {
		t.Fatalf("run.listConfigOptions error = %v", resp.Error.Message)
	}
	var list runConfigOptionsResult
	if err := json.Unmarshal(resp.Result, &list); err != nil {
		t.Fatalf("decode run.listConfigOptions result: %v", err)
	}
	if len(list.Options) != 1 || list.Options[0].ConfigID != "thinking-level" {
		t.Fatalf("run.listConfigOptions options = %+v, want the thinking-level select option", list.Options)
	}
	wantChoices := []configSelectOptionParams{
		{Value: "minimal", Name: "Minimal"},
		{Value: "low", Name: "Low"},
		{Value: "medium", Name: "Medium"},
		{Value: "high", Name: "High"},
	}
	if len(list.Options[0].Options) != len(wantChoices) {
		t.Fatalf("run.listConfigOptions options[0].options = %+v, want %+v", list.Options[0].Options, wantChoices)
	}
	for i, want := range wantChoices {
		if list.Options[0].Options[i] != want {
			t.Errorf("run.listConfigOptions options[0].options[%d] = %+v, want %+v", i, list.Options[0].Options[i], want)
		}
	}

	sendRequest(t, ws, "4", "run.setConfigOption", map[string]any{
		"runId": started.RunID, "configId": "thinking-level", "value": "high",
	})
	resp = readEnvelopeFor(t, ws, "4", 5*time.Second)
	if resp.Error != nil {
		t.Fatalf("run.setConfigOption error = %v", resp.Error.Message)
	}
	var set runConfigOptionsResult
	if err := json.Unmarshal(resp.Result, &set); err != nil {
		t.Fatalf("decode run.setConfigOption result: %v", err)
	}
	if len(set.Options) != 1 || string(set.Options[0].CurrentValue) != `{"type":"id","value":"high"}` {
		t.Fatalf("run.setConfigOption options = %+v, want currentValue reflecting the new value %q", set.Options, "high")
	}

	sendRequest(t, ws, "5", "run.setConfigOption", map[string]any{
		"runId": started.RunID, "configId": "no-such-option", "value": "high",
	})
	resp = readEnvelopeFor(t, ws, "5", 5*time.Second)
	if resp.Error == nil {
		t.Fatal("run.setConfigOption with an unrecognized configId: error = nil, want the daemon's rejection surfaced, not a silent no-op")
	}
}

// withoutUsage drops the turn's usage event, which these tests aren't about.
func withoutUsage(events []runLogEvent) []runLogEvent {
	var out []runLogEvent
	for _, e := range events {
		if e.Type != "usage" {
			out = append(out, e)
		}
	}
	return out
}

func TestWSAPIPermissionRequestCarriesDetail(t *testing.T) {
	t.Parallel()
	wm, db := newTestWorkspaceManager(t)
	task := newTestTask(t, wm, "")
	runner := newTestRunner(wm)

	now := time.Now().UTC()
	runID := "detail-run"
	if _, err := db.CreateRun(store.Run{
		ID: runID, TaskID: task.ID, Provider: "glm", Prompt: "hi",
		Status: "done", StartedAt: now, FinishedAt: &now, StopReason: "end_turn",
	}); err != nil {
		t.Fatalf("store.CreateRun() error = %v", err)
	}
	ev := `{"type":2,"permissionRequestId":"req-1","permissionSummary":"Write file: a.txt (replaces 240 -> 7 lines)","permissionOptions":[{"id":"allow-1","label":"Allow","kind":"allow_once"}],"permissionDetail":{"kind":"write","path":"a.txt","newLines":7,"replacesExisting":true,"largeShrink":true}}`
	if _, err := db.AppendRunEvent(runID, 0, ev); err != nil {
		t.Fatal(err)
	}
	srv := newTestWSServer(t, wm, runner, db, "tok")
	ws := dialWS(t, srv, "tok")
	sendRequest(t, ws, "logs", "run.logs", map[string]any{"runId": runID})
	resp := readEnvelopeFor(t, ws, "logs", 5*time.Second)
	if resp.Error != nil {
		t.Fatalf("run.logs error = %v", resp.Error.Message)
	}
	var raw struct {
		Events []map[string]any `json:"events"`
	}
	if err := json.Unmarshal(resp.Result, &raw); err != nil {
		t.Fatal(err)
	}
	if len(raw.Events) != 1 {
		t.Fatalf("events = %+v", raw.Events)
	}
	d, _ := raw.Events[0]["detail"].(map[string]any)
	if d == nil || d["replacesExisting"] != true || d["largeShrink"] != true || d["path"] != "a.txt" {
		t.Fatalf("detail = %+v", raw.Events[0]["detail"])
	}
}

// TestRunStart_TreeBusyErrorIsReturnedToWSClient pins PR-G's G-AC4: when
// a task tree is at its concurrency limit, run.start returns the
// model-readable TreeBusyError message to the WS client instead of
// starting a 5th run.
func TestRunStart_TreeBusyErrorIsReturnedToWSClient(t *testing.T) {
	testutil.Integration(t)
	t.Parallel()
	wm, db := newTestWorkspaceManager(t)
	task := newTestTask(t, wm, "hang")
	runner := newTestRunner(wm)
	api, err := New(wm, newTestAccountsRegistry(t), runner, db, "tok")
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	t.Cleanup(api.Close)
	api.Runs.SetMaxConcurrentRunsPerTree(4) // the guard is opt-in
	srv := httptest.NewServer(api.Handler)
	t.Cleanup(srv.Close)
	ws := dialWS(t, srv, "tok")

	// Fill the tree's limit of 4 (each on its own chat so the
	// per-chat guard never fires first).
	for i := 0; i < 4; i++ {
		chat, err := wm.CreateChat(task.ID, "chat")
		if err != nil {
			t.Fatalf("CreateChat() error = %v", err)
		}
		sendRequest(t, ws, fmt.Sprintf("start-%d", i), "run.start", map[string]any{
			"taskId": task.ID, "chatId": chat.ID, "provider": "glm", "prompt": "hi",
		})
		resp := readEnvelopeFor(t, ws, fmt.Sprintf("start-%d", i), 5*time.Second)
		if resp.Error != nil {
			t.Fatalf("run.start %d error = %v", i, resp.Error.Message)
		}
	}

	sendRequest(t, ws, "fifth", "run.start", map[string]any{
		"taskId": task.ID, "provider": "glm", "prompt": "hi",
	})
	resp := readEnvelopeFor(t, ws, "fifth", 5*time.Second)
	if resp.Error == nil {
		t.Fatal("5th run.start = nil error, want the tree concurrency limit error")
	}
	var wantErr *runs.TreeBusyError
	if !strings.Contains(resp.Error.Message, "task tree concurrency limit reached") || !strings.Contains(resp.Error.Message, fmt.Sprintf("task tree #%d", task.ID)) {
		t.Fatalf("run.start error = %q, want the TreeBusyError text mentioning task tree #%d (%v)", resp.Error.Message, task.ID, wantErr)
	}
}

// TestServer_RunRespondPermission_DenyReason: a reason is refused with an
// allow option (the request stays pending), and accepted with the deny; this
// provider cannot carry the text to the agent, so the result says so while
// the plain deny still reaches the agent.
func TestServer_RunRespondPermission_DenyReason(t *testing.T) {
	t.Parallel()
	wm, db := newTestWorkspaceManager(t)
	task := newTestTask(t, wm, "permission")
	runner := newTestRunner(wm)
	srv := newTestWSServer(t, wm, runner, db, "tok")

	starter := dialWS(t, srv, "tok")
	sendRequest(t, starter, "1", "task.prompt", map[string]any{"taskId": task.ID, "provider": "glm", "prompt": "hi"})
	permEnv := readEnvelopeFor(t, starter, "1", 5*time.Second)
	if permEnv.Event != "permission_request" {
		t.Fatalf("first message = %+v, want a permission_request event", permEnv)
	}
	var req permissionRequestParams
	if err := json.Unmarshal(permEnv.Params, &req); err != nil {
		t.Fatal(err)
	}
	sendRequest(t, starter, "list", "run.list", nil)
	var summaries []runs.RunSummary
	if err := json.Unmarshal(readEnvelopeFor(t, starter, "list", 5*time.Second).Result, &summaries); err != nil {
		t.Fatal(err)
	}
	runID := summaries[0].ID

	responder := dialWS(t, srv, "tok")
	sendRequest(t, responder, "bad", "run.respondPermission", map[string]any{
		"runId": runID, "requestId": req.RequestID, "optionId": "allow-1", "reason": "sneaky",
	})
	if bad := readEnvelopeFor(t, responder, "bad", 5*time.Second); bad.Error == nil || !strings.Contains(bad.Error.Message, "deny reason refused") {
		t.Fatalf("allow with a reason = %+v, want a deny-reason refusal", bad)
	}
	sendRequest(t, responder, "long", "run.respondPermission", map[string]any{
		"runId": runID, "requestId": req.RequestID, "optionId": "deny-1", "reason": strings.Repeat("x", runs.MaxDenyReasonRunes+1),
	})
	if long := readEnvelopeFor(t, responder, "long", 5*time.Second); long.Error == nil {
		t.Fatal("an over-long reason must be refused")
	}

	sendRequest(t, responder, "ok", "run.respondPermission", map[string]any{
		"runId": runID, "requestId": req.RequestID, "optionId": "deny-1", "reason": "use make test",
	})
	ok := readEnvelopeFor(t, responder, "ok", 5*time.Second)
	if ok.Error != nil {
		t.Fatalf("deny with a reason = %v", ok.Error.Message)
	}
	if string(ok.Result) != `{"reasonDelivered":false}` {
		t.Fatalf("result = %s, want reasonDelivered false for a provider that cannot carry it", ok.Result)
	}
}
