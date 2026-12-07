package wsapi

import (
	"encoding/json"
	"testing"

	"github.com/spacingmind/smind/internal/store"
)

// run.list {taskIds} returns only the runs of those tasks (a shown tree), never the whole registry (#1370).
func TestRunList_TaskIDsFiltersToThoseTasks(t *testing.T) {
	t.Parallel()
	e := newAdmEnv(t, func(e *admEnv) store.AgentProfile {
		return e.mkProfile(t, seatProfile("lead", "none"))
	})
	a := e.taskUnder(t, e.seatTask.ID, false)
	b := e.taskUnder(t, e.seatTask.ID, false)
	c := e.taskUnder(t, e.seatTask.ID, false)
	ra := startRun(t, e.admin, map[string]any{"taskId": a.ID, "provider": "glm", "prompt": "a"})
	rb := startRun(t, e.admin, map[string]any{"taskId": b.ID, "provider": "glm", "prompt": "b"})
	startRun(t, e.admin, map[string]any{"taskId": c.ID, "provider": "glm", "prompt": "c"})

	resp := callWS(t, e.admin, "run.list", map[string]any{"taskIds": []int64{a.ID, b.ID, a.ID}})
	wantOK(t, resp, "run.list taskIds")
	var rows []struct {
		ID     string `json:"id"`
		TaskID int64  `json:"taskId"`
	}
	if err := json.Unmarshal(resp.Result, &rows); err != nil {
		t.Fatal(err)
	}
	got := map[string]bool{}
	for _, r := range rows {
		got[r.ID] = true
	}
	if len(rows) != 2 || !got[ra.RunID] || !got[rb.RunID] {
		t.Fatalf("run.list taskIds = %+v, want exactly runs %s and %s", rows, ra.RunID, rb.RunID)
	}

	if resp := callWS(t, e.admin, "run.list", map[string]any{"taskIds": []int64{a.ID}, "taskId": b.ID}); resp.Error == nil {
		t.Fatal("taskIds combined with taskId must be rejected")
	}
	big := make([]int64, runListTaskIDsCap+1)
	for i := range big {
		big[i] = int64(i + 1)
	}
	if resp := callWS(t, e.admin, "run.list", map[string]any{"taskIds": big}); resp.Error == nil {
		t.Fatal("over-cap taskIds must be rejected")
	}
}
