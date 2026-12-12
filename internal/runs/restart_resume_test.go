package runs

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/store"
)

func restartResumeEnv(t *testing.T, status Status, side string) *capacityNudgeEnv {
	t.Helper()
	e := newCapacityNudgeEnv(t, nil)
	now := time.Now()
	if _, err := e.st.UpdateRunStatus("sup-run-1", string(status), &now, StopReasonDaemonRestart, ""); err != nil {
		t.Fatal(err)
	}
	if err := e.st.UpdateRunSideEffects("sup-run-1", side); err != nil {
		t.Fatal(err)
	}
	return e
}

func TestRestartResume_SupervisorNeedsContinue_NudgedOnce(t *testing.T) {
	for _, status := range []Status{StatusStopped, StatusInterrupted} {
		t.Run(string(status), func(t *testing.T) {
			e := restartResumeEnv(t, status, store.SideEffectsNone)
			on := func(store.Workspace) bool { return true }
			if got := e.reg.ResumeSupervisorsAfterRestart(on); got != 1 {
				t.Fatalf("nudged = %d, want 1", got)
			}
			items := e.queuedChildEvents(t)
			if len(items) != 1 || !strings.Contains(items[0].Prompt, "Continue") {
				t.Fatalf("notices = %+v", items)
			}
			var cfg chatQueueRunConfig
			if err := json.Unmarshal([]byte(items[0].RunConfig), &cfg); err != nil || cfg.ProfileID != e.supProf.ID || cfg.Provider != "glm" {
				t.Fatalf("sticky config = %+v, %v", cfg, err)
			}
			e.markQueuedDelivered(t)
			if got := e.reg.ResumeSupervisorsAfterRestart(on); got != 0 || len(e.queuedChildEvents(t)) != 0 {
				t.Fatal("duplicate startup nudge")
			}
		})
	}
}

func TestRestartResume_NonSupervisor_NotNudged(t *testing.T) {
	e := restartResumeEnv(t, StatusStopped, store.SideEffectsNone)
	// A Human-started plain task carries no profile, even if its title says Supervisor.
	if _, err := e.st.CreateRun(store.Run{ID: "plain", TaskID: e.supTask.ID, ChatID: e.supChat.ID,
		Provider: "glm", Status: string(StatusStopped), StopReason: StopReasonDaemonRestart, StartedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	if got := e.reg.ResumeSupervisorsAfterRestart(func(store.Workspace) bool { return true }); got != 0 || len(e.queuedChildEvents(t)) != 0 {
		t.Fatal("plain Human task was nudged")
	}
}

func TestRestartResume_SideEffectsSome_NotNudged(t *testing.T) {
	for _, status := range []Status{StatusStopped, StatusInterrupted} {
		t.Run(string(status), func(t *testing.T) {
			e := restartResumeEnv(t, status, store.SideEffectsSome)
			if got := e.reg.ResumeSupervisorsAfterRestart(func(store.Workspace) bool { return true }); got != 0 || len(e.queuedChildEvents(t)) != 0 {
				t.Fatal("run with side effects was nudged")
			}
		})
	}
}

func TestRestartResume_EngineDisabled_NotNudged(t *testing.T) {
	e := restartResumeEnv(t, StatusStopped, store.SideEffectsNone)
	if got := e.reg.ResumeSupervisorsAfterRestart(func(store.Workspace) bool { return false }); got != 0 || len(e.queuedChildEvents(t)) != 0 {
		t.Fatal("disabled workspace was nudged")
	}
}
