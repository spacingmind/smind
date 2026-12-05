package wsapi

import (
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/store"
)

// TestHumanSend_ExplicitMode_IsOneOff: a mode named on one human send does not
// stick; the next send that names no settings uses the chat's sticky profile
// (#1231).
func TestHumanSend_ExplicitMode_IsOneOff(t *testing.T) {
	t.Parallel()
	e := newAdmEnv(t, func(e *admEnv) store.AgentProfile {
		return e.mkProfile(t, seatProfile("supervisor", "none"))
	})
	target := e.sibling(t)
	chat, err := e.db.CreateChat(target.ID, "lead")
	if err != nil {
		t.Fatal(err)
	}
	prof := e.mkProfile(t, store.AgentProfile{Name: "sticky-prof", Provider: "glm", PermissionMode: "build"})
	// The chat's last run carries a one-off override of the profile's mode.
	if _, err := e.db.CreateRun(store.Run{ID: "override-run", TaskID: target.ID, ChatID: chat.ID, Provider: "glm", Prompt: "x", Status: "done",
		StartedAt: time.Now().UTC(), PermissionMode: "plan", ProfileID: prof.ID}); err != nil {
		t.Fatal(err)
	}
	started := startRun(t, e.admin, map[string]any{"taskId": target.ID, "chatId": chat.ID, "provider": "glm", "prompt": "next"})
	row, err := e.db.GetRun(started.RunID)
	if err != nil {
		t.Fatal(err)
	}
	if row.PermissionMode != "build" || row.ProfileID != prof.ID {
		t.Fatalf("run mode %q profile %d; want the profile's build and %d", row.PermissionMode, row.ProfileID, prof.ID)
	}
}
