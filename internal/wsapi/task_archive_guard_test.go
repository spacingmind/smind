package wsapi

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/runs"
)

func TestArchiveGuard_LiveRunRefused_AuditNamesRun(t *testing.T) {
	t.Parallel()
	wm, db := newTestWorkspaceManager(t)
	task := newTestTask(t, wm, "hang")
	runner := newTestRunner(wm)
	srv := newTestWSServer(t, wm, runner, db, "tok")
	ws := dialWS(t, srv, "tok")

	sendRequest(t, ws, "1", "task.prompt", map[string]any{
		"taskId": task.ID, "provider": "glm", "prompt": "hi",
	})
	if env := readEnvelopeFor(t, ws, "1", 5*time.Second); env.Event != "chunk" {
		t.Fatalf("first message = %+v, want a chunk (the run is live)", env)
	}

	sendRequest(t, ws, "list", "run.list", nil)
	listResp := readEnvelopeFor(t, ws, "list", 5*time.Second)
	var summaries []runs.RunSummary
	if err := json.Unmarshal(listResp.Result, &summaries); err != nil {
		t.Fatalf("decode run.list result: %v", err)
	}
	if len(summaries) != 1 {
		t.Fatalf("got %d runs, want 1", len(summaries))
	}
	runID := summaries[0].ID

	sendRequest(t, ws, "arch", "task.archive", map[string]any{"id": task.ID})
	resp := readEnvelopeFor(t, ws, "arch", 5*time.Second)
	if resp.Error == nil {
		t.Fatal("task.archive under a running run: error = nil, want a refusal naming the run")
	}
	if !strings.Contains(resp.Error.Message, runID) {
		t.Fatalf("error = %q, want it to name the running run %q", resp.Error.Message, runID)
	}

	// The task must be untouched.
	got, err := wm.GetTask(task.ID)
	if err != nil {
		t.Fatalf("GetTask() error = %v", err)
	}
	if got.ArchivedAt != nil {
		t.Fatal("task was archived despite the refusal")
	}

	sendRequest(t, ws, "stop", "run.stop", map[string]any{"runId": runID})
	if r := readEnvelopeFor(t, ws, "stop", 5*time.Second); r.Error != nil {
		t.Fatalf("run.stop error = %v", r.Error.Message)
	}
	readEnvelopeFor(t, ws, "1", 5*time.Second)
}

func TestArchiveGuard_ForceFlagHumanOnly_Audited(t *testing.T) {
	// Not parallel: the audit assertion swaps the process-wide log output.
	wm, db := newTestWorkspaceManager(t)
	task := newTestTask(t, wm, "")
	// Create an uncommitted tracked change so the guard blocks.
	wt := *task.WorktreePath
	if err := os.WriteFile(filepath.Join(wt, "README.md"), []byte("changed\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	runner := newTestRunner(wm)
	api, err := wsapiNew(t, wm, runner, db, "tok")
	if err != nil {
		t.Fatalf("wsapi.New() error = %v", err)
	}
	t.Cleanup(api.Close)

	var logs bytes.Buffer
	prevOut := log.Writer()
	log.SetOutput(&logs)
	t.Cleanup(func() { log.SetOutput(prevOut) })

	rcHuman := &requestContext{local: true}

	// A non-force archive is refused by the guard itself (not just by the
	// Human-only force check): the reason names the uncommitted change and
	// nothing is archived.
	_, err = budgetCall(t, api, rcHuman, "task.archive", map[string]any{"id": task.ID})
	if err == nil {
		t.Fatal("non-force archive with uncommitted tracked changes: error = nil, want the guard refusal")
	}
	if !strings.Contains(err.Error(), "uncommitted tracked change") {
		t.Fatalf("error = %q, want the guard's uncommitted-changes reason", err.Error())
	}
	if got, gerr := wm.GetTask(task.ID); gerr != nil {
		t.Fatalf("GetTask() error = %v", gerr)
	} else if got.ArchivedAt != nil {
		t.Fatal("task archived despite the guard refusal")
	}

	// Run-scoped (agent) caller cannot use --force.
	rcAgent := &requestContext{runScoped: true}
	_, err = budgetCall(t, api, rcAgent, "task.archive", map[string]any{"id": task.ID, "force": true})
	if err == nil {
		t.Fatal("run-scoped force archive: error = nil, want Human-only refusal")
	}
	if !strings.Contains(strings.ToLower(err.Error()), "human") && !strings.Contains(err.Error(), "not available to agents") {
		t.Fatalf("error = %q, want Human-only refusal", err.Error())
	}

	// Human (non-run-scoped) caller can force-archive; the override is audited.
	_, err = budgetCall(t, api, rcHuman, "task.archive", map[string]any{"id": task.ID, "force": true})
	if err != nil {
		t.Fatalf("human force archive: %v, want success", err)
	}
	got, err := wm.GetTask(task.ID)
	if err != nil {
		t.Fatalf("GetTask() error = %v", err)
	}
	if got.ArchivedAt == nil {
		t.Fatal("task not archived after human force")
	}
	wantAudit := fmt.Sprintf("audit: task.archive: human force-archive task %d overriding guard: task %d has 1 uncommitted tracked change(s)", task.ID, task.ID)
	if !strings.Contains(logs.String(), wantAudit) {
		t.Fatalf("audit log = %q, want it to contain %q", logs.String(), wantAudit)
	}
}
