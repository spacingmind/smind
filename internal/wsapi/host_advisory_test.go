package wsapi

import (
	"encoding/json"
	"testing"

	"github.com/spacingmind/smind/internal/hostwatch"
	"github.com/spacingmind/smind/internal/inbox"
	"github.com/spacingmind/smind/internal/runs"
)

// TestHostAdvisory_NeverBlocksOrStarts: crossing a threshold creates an inbox
// item for the running task's chat and changes no run state: the run keeps
// running, no run starts and nothing is queued.
func TestHostAdvisory_NeverBlocksOrStarts(t *testing.T) {
	e := newIdentEnv(t, "hang")
	before := e.api.Runs.ListWith(runs.RunFilter{IncludeSystem: true})
	if len(before) != 1 || before[0].Status != runs.StatusRunning {
		t.Fatalf("setup: runs = %+v, want one running", before)
	}

	adv := hostwatch.NewAdvisor(hostwatch.AdvisoryThresholds{Load1Multiplier: 2, SustainedSamples: 1}, e.api.HostAdvisorChats, nil)
	e.api.SetHostAdvisor(adv)
	if n := adv.Observe(hostwatch.Reading{Load1: 99, LogicalCPU: 8, LoadKnown: true}); n != 1 {
		t.Fatalf("Observe raised %d, want 1", n)
	}

	raw, err := budgetCall(t, e.api, &requestContext{local: true}, "inbox.list", map[string]any{})
	if err != nil {
		t.Fatalf("inbox.list: %v", err)
	}
	var res struct {
		Items []inbox.Item `json:"items"`
	}
	if err := json.Unmarshal(raw, &res); err != nil {
		t.Fatalf("decode %s: %v", raw, err)
	}
	found := 0
	for _, it := range res.Items {
		if it.Kind == inbox.KindHostPressure {
			found++
			if it.TaskID != e.seatTask.ID || it.Attention != "high" {
				t.Fatalf("item = %+v, want high for task %d", it, e.seatTask.ID)
			}
		}
	}
	if found != 1 {
		t.Fatalf("host_pressure items = %d in %s, want 1", found, raw)
	}

	after := e.api.Runs.ListWith(runs.RunFilter{IncludeSystem: true})
	if len(after) != 1 || after[0].ID != before[0].ID || after[0].Status != runs.StatusRunning {
		t.Fatalf("run state changed: before=%+v after=%+v", before, after)
	}
	queue, err := e.db.ListChatQueue(e.chatID)
	if err != nil || len(queue) != 0 {
		t.Fatalf("chat queue = %+v err=%v, want empty", queue, err)
	}
}
