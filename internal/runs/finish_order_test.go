package runs

import (
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/taskrunner"
)

// TestCloseAllWaitsForTheFinalizer: a run whose status is already done but
// whose finalizer is still running keeps CloseAll from returning.
func TestCloseAllWaitsForTheFinalizer(t *testing.T) {
	wm, st := newTestWorkspaceManager(t)
	task := newTestTask(t, wm, "")
	runner := taskrunner.New(wm, taskrunner.WithACPCommand(taskrunner.ProviderGLM, []string{fakeACPAgentPath}), taskrunner.WithSessionStore(taskrunner.NewMemorySessionStore()))
	reg := newTestRegistry(t, st)

	atFinalizing := make(chan struct{}, 1)
	release := make(chan struct{})
	reg.finishStage = func(stage string) {
		if stage == "finalizing" {
			atFinalizing <- struct{}{}
			<-release
		}
	}
	runID, err := reg.Start(t.Context(), wm, runner, task.ID, 0, taskrunner.ProviderGLM, "p", taskrunner.PermissionSettings{}, "")
	if err != nil {
		t.Fatal(err)
	}
	waitForStatus(t, reg, runID, StatusDone, 10*time.Second)
	select {
	case <-atFinalizing:
	case <-time.After(10 * time.Second):
		close(release)
		t.Fatal("finish never reached the finalizing stage")
	}

	closed := make(chan struct{})
	go func() { reg.CloseAll(); close(closed) }()
	select {
	case <-closed:
		close(release)
		t.Fatal("CloseAll returned while the finalizer was still running")
	case <-time.After(300 * time.Millisecond):
	}
	close(release)
	select {
	case <-closed:
	case <-time.After(5 * time.Second):
		t.Fatal("CloseAll did not return after the finalizer was released")
	}
	sk, err := st.GetRunSkeleton(runID)
	if err != nil || sk.SkeletonAt == nil {
		t.Fatalf("skeleton after CloseAll = %+v, %v", sk, err)
	}
}
