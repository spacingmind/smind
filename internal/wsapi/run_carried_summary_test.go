package wsapi

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/spacingmind/smind/internal/permpolicy"
	"github.com/spacingmind/smind/internal/runs"
	"github.com/spacingmind/smind/internal/store"
)

// #1147: run.carriedSummary returns the text a run's fresh session was given,
// "" for a run given none, refuses an unknown run, and is human only.
func TestRunCarriedSummary_ReturnsTheRecordedSeed(t *testing.T) {
	t.Parallel()
	e := newForkEnv(t)
	h := handleRunCarriedSummary(e.db)
	summaryOf := func(rc *requestContext, runID string) (string, error) {
		got, err := e.call(t, h, rc, map[string]any{"runId": runID})
		if err != nil {
			return "", err
		}
		return got.(map[string]any)["summary"].(string), nil
	}
	if s, err := summaryOf(humanRC, "r1"); err != nil || s != "" {
		t.Fatalf("summary before any carry = %q, %v; want empty", s, err)
	}
	if err := e.db.SetRunCarry("r1", store.RunCarrySummary, "SEED earlier turns\n\n"); err != nil {
		t.Fatal(err)
	}
	if s, err := summaryOf(humanRC, "r1"); err != nil || s != "SEED earlier turns\n\n" {
		t.Fatalf("summary = %q, %v; want the recorded seed", s, err)
	}
	if _, err := summaryOf(humanRC, "no-such-run"); err == nil {
		t.Fatal("an unknown run was answered")
	}
	if _, err := summaryOf(humanRC, ""); err == nil {
		t.Fatal("a missing runId was accepted")
	}
	if _, err := summaryOf(&requestContext{runScoped: true}, "r1"); err == nil {
		t.Fatal("a run-scoped caller read a carried summary")
	}
	if slices.Contains(RunScopedMethods, "run.carriedSummary") || !slices.Contains(permpolicy.HumanOnlyRPCs, "run.carriedSummary") {
		t.Fatal("run.carriedSummary must be human only and not run-scoped")
	}
}

// #1147: the carry mode rides on run.status so a live timeline learns it.
func TestRunStatusPayload_CarriesTheCarryMode(t *testing.T) {
	t.Parallel()
	raw, err := json.Marshal(runStatusPayloadOf(runs.RunStatus{ID: "r", Carry: store.RunCarrySummary}))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"carry":"summary"`) {
		t.Fatalf("run.status payload = %s, want carry", raw)
	}
	raw, _ = json.Marshal(runStatusPayloadOf(runs.RunStatus{ID: "r"}))
	if strings.Contains(string(raw), `"carry"`) {
		t.Fatalf("run.status payload = %s, want carry omitted when unrecorded", raw)
	}
}
