package runs

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/taskrunner"
)

func usageEvent(in, out int64, cost float64) Event {
	model := "glm-test"
	return Event{Type: taskrunner.EventTypeUsage, Usage: &taskrunner.Usage{
		Input: &in, Output: &out, CostUSD: &cost, Model: &model,
		Source: taskrunner.UsageSourceClaudeResult,
	}}
}

func TestUsageEvent_NoPromptOrSecret(t *testing.T) {
	const prompt = "PROMPT-SENTINEL-8d41"
	const secret = "sk-fake-SECRET-9f2c"
	t.Setenv("ANTHROPIC_API_KEY", secret)

	wm, st := newTestWorkspaceManager(t)
	task := newTestTask(t, wm, "")
	reg := newTestRegistry(t, st)
	id, err := reg.Start(context.Background(), wm, newTestRunner(wm), task.ID, 0, taskrunner.ProviderGLM, prompt, taskrunner.PermissionSettings{}, "")
	if err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	waitForStatus(t, reg, id, StatusDone, 5*time.Second)
	r, _ := reg.get(id)
	reg.record(r, usageEvent(10, 5, 0.1))

	row, err := st.GetRunUsage(id)
	if err != nil {
		t.Fatalf("GetRunUsage() error = %v", err)
	}
	rowJSON, _ := json.Marshal(row)
	evs, err := st.ListRunEvents(id)
	if err != nil {
		t.Fatal(err)
	}
	var usageData string
	for _, se := range evs {
		if strings.Contains(se.EventData, `"usage"`) {
			usageData = se.EventData
		}
	}
	if usageData == "" {
		t.Fatal("no persisted usage event found")
	}
	for name, s := range map[string]string{"run_usage row": string(rowJSON), "usage event": usageData} {
		if strings.Contains(s, prompt) || strings.Contains(s, secret) {
			t.Errorf("%s leaks prompt or secret: %s", name, s)
		}
	}
}
