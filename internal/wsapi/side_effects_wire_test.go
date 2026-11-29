package wsapi

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/store"
)

func Test_run_status_carries_side_effects(t *testing.T) {
	t.Parallel()
	e := newAdmEnv(t, func(e *admEnv) store.AgentProfile {
		return e.mkProfile(t, seatProfile("lead", "none"))
	})
	task := e.taskUnder(t, e.seatTask.ID, false)
	for _, id := range []string{"r-some", "r-none"} {
		if _, err := e.db.CreateRun(store.Run{ID: id, TaskID: task.ID, Provider: "glm", Prompt: "p", Status: "running", StartedAt: time.Now().UTC().Add(-time.Minute)}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := e.db.MarkRunningRunsInterrupted("interrupted", nil, func(id string) string {
		if id == "r-some" {
			return store.SideEffectsSome
		}
		return store.SideEffectsNone
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.wm.ArchiveTask(task.ID); err != nil { // run.list{taskId} serves stored rows
		t.Fatal(err)
	}
	resp := callWS(t, e.admin, "run.list", map[string]any{"taskId": task.ID})
	wantOK(t, resp, "run.list")
	var rows []map[string]any
	if err := json.Unmarshal(resp.Result, &rows); err != nil {
		t.Fatal(err)
	}
	got := map[string]any{}
	for _, r := range rows {
		got[r["ID"].(string)] = r["sideEffects"]
	}
	if got["r-some"] != "some" || got["r-none"] != "none" {
		t.Fatalf("sideEffects by run = %v, want r-some=some r-none=none", got)
	}
}
