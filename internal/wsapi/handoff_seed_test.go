package wsapi

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/spacingmind/smind/internal/store"
)

func TestHandoffNote_UpdatedByHandoffSubmit(t *testing.T) {
	t.Parallel()
	e := newHandoffEnv(t)
	task := newHandoffTask(t, e.wm, "")
	runID := e.startRun(t, task)
	for _, summary := range []string{"initial note", "rewritten current note"} {
		params := handoffParams(runID, "blocked")
		params["summary"] = summary
		if err := e.call(t, "submit", "handoff.submit", params, nil); err != "" {
			t.Fatal(err)
		}
		var note store.RunHandoff
		if err := e.call(t, "show", "handoff.show", map[string]any{"taskId": task.ID}, &note); err != "" {
			t.Fatal(err)
		}
		if note.Summary != summary || note.TaskID != task.ID || note.Outcome != "blocked" || note.Evidence == "" {
			t.Fatalf("current note: %+v", note)
		}
	}
	h, err := e.db.CurrentTaskHandoff(task.ID)
	if err != nil || h.Summary != "rewritten current note" {
		t.Fatalf("stored note: %+v %v", h, err)
	}
}

func TestHandoffSeed_NoSeedFlag(t *testing.T) {
	t.Parallel()
	wm, db := newTestWorkspaceManager(t)
	task := newTestTask(t, wm, "")
	for _, optOut := range []bool{true, false} {
		raw, _ := json.Marshal(map[string]any{"taskId": task.ID, "noSeed": optOut})
		out, err := handleChatCreate(wm)(context.Background(), nil, raw)
		if err != nil {
			t.Fatal(err)
		}
		c := out.(store.Chat)
		pending, err := db.HandoffSeedPending(c.ID)
		if err != nil || pending == optOut {
			t.Fatalf("noSeed=%v pending=%v err=%v", optOut, pending, err)
		}
		seed, ok, err := db.ClaimHandoffSeed(c.ID, "sentinel")
		if err != nil || ok == optOut || (optOut && seed != "") {
			t.Fatalf("noSeed=%v claim=%q %v %v", optOut, seed, ok, err)
		}
	}
	// A malformed preference is refused before a chat is created.
	_, err := handleChatCreate(wm)(context.Background(), nil, json.RawMessage(`{"noSeed":"true"}`))
	if err == nil || !strings.Contains(err.Error(), "invalid params") {
		t.Fatalf("malformed opt-out: %v", err)
	}
}
