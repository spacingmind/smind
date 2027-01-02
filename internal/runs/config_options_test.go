package runs

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/acp"
	"github.com/spacingmind/smind/internal/taskrunner"
)

// TestRegistry_ConfigOptions_GLM_RealSelectRoundTrip proves ListConfigOptions
// and SetConfigOption carry a real ACP select option's enumerated choices
// (fakeagent's scripted "thinking-level" option, mirroring GLM's real
// thinking-level tiers -- see internal/taskrunner/fakeagent/main.go) all
// the way from the agent through Runner/Registry, matching what the
// frontend's live-view control (task-move-approval-thinking.md's Item 3)
// needs to render real named choices instead of a bare id field.
//
// The "hang" scenario keeps the turn live (blocks after its first chunk)
// so SetConfigOption -- which requires a still-running session, see its
// own doc comment -- has something to reach; waitForHistoryLen's first
// recorded chunk is proof the session (and so its config options) already
// exists by the time these calls run.
func TestRegistry_ConfigOptions_GLM_RealSelectRoundTrip(t *testing.T) {
	t.Parallel()
	wm, st := newTestWorkspaceManager(t)
	task := newTestTask(t, wm, "hang")
	runner := newTestRunner(wm)
	reg := newTestRegistry(t, st)

	runID, err := reg.Start(context.Background(), wm, runner, task.ID, 0, taskrunner.ProviderGLM, "hi", taskrunner.PermissionSettings{}, "")
	if err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	t.Cleanup(func() { _ = reg.Stop(runID) })

	waitForHistoryLen(t, reg, runID, 1, 5*time.Second)

	opts, err := reg.ListConfigOptions(runID)
	if err != nil {
		t.Fatalf("ListConfigOptions() error = %v", err)
	}
	if len(opts) != 1 || opts[0].ConfigID != "thinking-level" {
		t.Fatalf("ListConfigOptions() = %+v, want the thinking-level select option", opts)
	}
	wantChoices := []acp.ConfigSelectOption{
		{Value: "minimal", Name: "Minimal"},
		{Value: "low", Name: "Low"},
		{Value: "medium", Name: "Medium"},
		{Value: "high", Name: "High"},
	}
	if len(opts[0].Options) != len(wantChoices) {
		t.Fatalf("ListConfigOptions()[0].Options = %+v, want %+v", opts[0].Options, wantChoices)
	}
	for i, want := range wantChoices {
		if opts[0].Options[i] != want {
			t.Errorf("ListConfigOptions()[0].Options[%d] = %+v, want %+v", i, opts[0].Options[i], want)
		}
	}

	set, err := reg.SetConfigOption(context.Background(), runID, "thinking-level", "high")
	if err != nil {
		t.Fatalf("SetConfigOption() error = %v", err)
	}
	if len(set) != 1 || string(set[0].CurrentValue) != `{"type":"id","value":"high"}` {
		t.Fatalf("SetConfigOption() = %+v, want currentValue reflecting the new value %q", set, "high")
	}
}

// TestRegistry_SetConfigOption_CodexModelRejected: through the registry, a
// codex run's model option is refused with the next-run explanation.
func TestRegistry_SetConfigOption_CodexModelRejected(t *testing.T) {
	t.Parallel()
	wm, st := newTestWorkspaceManager(t)
	task := newTestTask(t, wm, "")
	reg := newTestRegistry(t, st)
	runner := taskrunner.New(wm, taskrunner.WithCodexCommand([]string{"/nonexistent/smind-test-codex-agent"}))
	runID, err := reg.Start(context.Background(), wm, runner, task.ID, 0, taskrunner.ProviderCodexNative, "hi", taskrunner.PermissionSettings{}, "")
	if err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	waitForStatus(t, reg, runID, StatusError, 5*time.Second)
	if _, err := reg.SetConfigOption(context.Background(), runID, "model", "gpt-fake-a"); !errors.Is(err, taskrunner.ErrCodexModelNextRun) {
		t.Fatalf("SetConfigOption(model) error = %v, want ErrCodexModelNextRun", err)
	}
}
