package runs

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/store"
)

// TestChildEvent_UsesStickyProfileSettings_NotLastRunOverride: the parent
// chat's last run carries a one-off mode override; the child-event item takes
// the sticky profile's mode instead (#1231).
func TestChildEvent_UsesStickyProfileSettings_NotLastRunOverride(t *testing.T) {
	t.Parallel()
	e := newNotifyEnv(t)
	prof, err := e.st.CreateAgentProfile(store.AgentProfile{Name: "sticky", Provider: "glm", PermissionMode: "build"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.st.CreateRun(store.Run{
		ID: "override-run", TaskID: e.task.ID, ChatID: e.parentChat.ID, Provider: "glm", Prompt: "x", Status: "done",
		StartedAt: time.Now().Add(time.Hour), ProfileID: prof.ID, PermissionMode: "acceptEdits", AutoAccept: true,
	}); err != nil {
		t.Fatal(err)
	}
	e.childRun(t, e.child.ID, StatusDone)
	waitUntil(t, "item", func() bool { return len(e.events(t, e.parentChat.ID)) == 1 })
	var cfg chatQueueRunConfig
	if err := json.Unmarshal([]byte(e.events(t, e.parentChat.ID)[0].RunConfig), &cfg); err != nil {
		t.Fatal(err)
	}
	if cfg.PermissionMode != "build" || cfg.AutoAccept || cfg.ProfileID != prof.ID {
		t.Fatalf("run config = %+v; want the profile's mode build, no auto-accept", cfg)
	}
}
