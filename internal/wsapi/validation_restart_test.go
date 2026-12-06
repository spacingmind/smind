package wsapi

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/spacingmind/smind/internal/profiles"
	"github.com/spacingmind/smind/internal/validation"
)

// TestRestart_ReconcilesInterruptedValidation verifies that an open validation
// whose validator run was interrupted by a daemon restart is reconciled on
// startup into a terminal blocked/interrupted verdict and never stays running (#1207).
func TestRestart_ReconcilesInterruptedValidation(t *testing.T) {
	e := newSeatEnv(t)
	req, err := e.request(t, e.lead, map[string]any{"taskId": e.seatTask.ID})
	if err != nil {
		t.Fatalf("validation.request: %v", err)
	}

	// Simulate a daemon restart: a fresh validationSeat over the same store
	// runs reconcileAll at startup (no in-memory verdict token survives).
	seat2 := newValidationSeat(e.svc, e.wm, e.db, e.api.Runs, newTestRunner(e.wm), profiles.New(e.db), nil)
	seat2.reconcileAll()

	v, err := e.svc.View(req.ValidationID)
	if err != nil {
		t.Fatalf("svc.View(%d): %v", req.ValidationID, err)
	}
	if v.Status != "blocked" {
		t.Fatalf("validation status after restart reconcile = %q, want blocked", v.Status)
	}
	if v.Verdict == nil || v.Verdict.BlockedReason != validation.ReasonInterrupted {
		t.Fatalf("validation verdict = %+v, want blockedReason %q", v.Verdict, validation.ReasonInterrupted)
	}
}

// TestConfigReload_AutoResumeAfterRestart verifies that
// orchestration.autoResumeAfterRestart is live-reloadable via the #1235
// config.reload registry and defaults to false (#1207).
func TestConfigReload_AutoResumeAfterRestart(t *testing.T) {
	e := newProcEnv(t)
	if e.api.Runs.AutoResumeAfterRestart() {
		t.Fatalf("default AutoResumeAfterRestart = true, want false")
	}

	if err := os.WriteFile(filepath.Join(e.home, "config.yaml"), []byte("orchestration:\n  autoResumeAfterRestart: true\n"), 0o600); err != nil {
		t.Fatalf("write config.yaml: %v", err)
	}
	raw, _ := json.Marshal(nil)
	res, err := e.api.hs["config.reload"](context.Background(), localRC(), raw)
	if err != nil {
		t.Fatalf("config.reload: %v", err)
	}
	m := res.(map[string]any)
	if !slices.Contains(m["applied"].([]string), "orchestration.autoResumeAfterRestart") {
		t.Fatalf("config.reload did not apply orchestration.autoResumeAfterRestart: %+v", m)
	}
	if !e.api.Runs.AutoResumeAfterRestart() {
		t.Fatalf("AutoResumeAfterRestart after live reload = false, want true")
	}
}
