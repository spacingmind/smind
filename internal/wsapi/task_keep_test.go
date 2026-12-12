package wsapi

import (
	"slices"
	"testing"

	"github.com/spacingmind/smind/internal/permpolicy"
)

// TestSetKeep_AgentCannotSetOrClear: the keep marker is a Human decision. A
// run-scoped caller and an identified agent connection are refused for both
// set and clear, the method is not on RunScopedMethods, and a human's call
// works (#1425).
func TestSetKeep_AgentCannotSetOrClear(t *testing.T) {
	t.Parallel()
	e := newIdentEnv(t, "hang")
	if slices.Contains(RunScopedMethods, "task.setKeep") {
		t.Fatal("task.setKeep is on RunScopedMethods")
	}
	if !slices.Contains(permpolicy.HumanOnlyRPCs, "task.setKeep") {
		t.Fatal("task.setKeep is not human-only")
	}
	if !permpolicy.HumanOnlyCLI([]string{"task", "keep", "1"}) {
		t.Fatal("smind task keep is not a human-only command")
	}
	set := map[string]any{"taskId": e.seatTask.ID, "keep": true}
	clear := map[string]any{"taskId": e.seatTask.ID, "keep": false}

	for _, p := range []map[string]any{set, clear} {
		_, err := budgetCall(t, e.api, &requestContext{runScoped: true}, "task.setKeep", p)
		if err == nil || codedError(err).Code != codeForbidden {
			t.Fatalf("run-scoped task.setKeep(%v) error = %v, want forbidden", p, err)
		}
		wantForbidden(t, callWS(t, e.identified(t), "task.setKeep", p), "not available to agents")
	}
	if kept, _ := e.db.TaskKept(e.seatTask.ID); kept {
		t.Fatal("an agent call set the keep marker")
	}

	if _, err := budgetCall(t, e.api, &requestContext{}, "task.setKeep", set); err != nil {
		t.Fatalf("human set: %v", err)
	}
	if kept, _ := e.db.TaskKept(e.seatTask.ID); !kept {
		t.Fatal("human set did not store the marker")
	}
	// An agent cannot clear a marker a human set.
	if _, err := budgetCall(t, e.api, &requestContext{runScoped: true}, "task.setKeep", clear); err == nil {
		t.Fatal("run-scoped clear was accepted")
	}
	wantForbidden(t, callWS(t, e.identified(t), "task.setKeep", clear), "not available to agents")
	if kept, _ := e.db.TaskKept(e.seatTask.ID); !kept {
		t.Fatal("an agent call cleared the keep marker")
	}
	if _, err := budgetCall(t, e.api, &requestContext{}, "task.setKeep", clear); err != nil {
		t.Fatalf("human clear: %v", err)
	}
	if kept, _ := e.db.TaskKept(e.seatTask.ID); kept {
		t.Fatal("human clear did not remove the marker")
	}
}
