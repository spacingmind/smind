package wsapi

import (
	"context"
	"encoding/json"
	"slices"
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/permpolicy"
	"github.com/spacingmind/smind/internal/runs"
	"github.com/spacingmind/smind/internal/store"
)

func TestChatTimeline_BoundariesAndRewindRPC(t *testing.T) {
	t.Parallel()
	wm, db := newTestWorkspaceManager(t)
	reg, err := runs.New(db)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(reg.CloseAll)

	for _, m := range []string{"chat.boundaries", "chat.rewind"} {
		if slices.Contains(RunScopedMethods, m) || !slices.Contains(permpolicy.HumanOnlyRPCs, m) {
			t.Fatalf("%s must be human-only and not run-scoped", m)
		}
	}

	task := newTestTask(t, wm, "")
	chat, err := db.CreateChat(task.ID, "timeline")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.BindChatProvider(chat.ID, "glm"); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	doneAt := now.Add(time.Second)
	for i, r := range []store.Run{
		{ID: "r1", TaskID: task.ID, ChatID: chat.ID, Provider: "glm", Prompt: "one", Status: string(runs.StatusDone), StartedAt: now, FinishedAt: &doneAt},
		{ID: "r2", TaskID: task.ID, ChatID: chat.ID, Provider: "kimi", Prompt: "two", Status: string(runs.StatusDone), StartedAt: now.Add(2 * time.Second), FinishedAt: &doneAt},
	} {
		if _, err := db.CreateRun(r); err != nil {
			t.Fatalf("CreateRun %d: %v", i, err)
		}
	}
	b, err := db.CreateTimelineBoundary(store.TimelineBoundary{
		ChatID: chat.ID, FromProvider: "glm", ToProvider: "kimi",
		BeforeRunID: "r1", AfterRunID: "r2", Reason: store.BoundaryReasonSwitch, CarryMode: store.RunCarrySummary,
	})
	if err != nil {
		t.Fatal(err)
	}

	hBounds := handleChatBoundaries(db)
	hRewind := handleChatRewind(reg, db)

	// Run-scoped callers are refused.
	rawList, _ := json.Marshal(map[string]any{"chatId": chat.ID})
	if _, err := hBounds(context.Background(), &requestContext{runScoped: true}, rawList); err == nil {
		t.Fatal("run-scoped chat.boundaries was accepted")
	}
	rawRewind, _ := json.Marshal(map[string]any{"chatId": chat.ID, "boundaryId": b.ID})
	if _, err := hRewind(context.Background(), &requestContext{runScoped: true}, rawRewind); err == nil {
		t.Fatal("run-scoped chat.rewind was accepted")
	}

	// Human reads boundaries.
	res, err := hBounds(context.Background(), humanRC, rawList)
	if err != nil {
		t.Fatalf("chat.boundaries: %v", err)
	}
	items := res.(map[string]any)["items"].([]chatBoundaryInfo)
	if len(items) != 1 || items[0].ID != b.ID || items[0].AfterRunID != "r2" {
		t.Fatalf("items = %+v", items)
	}

	// Human rewinds to boundary b.
	rewRes, err := hRewind(context.Background(), humanRC, rawRewind)
	if err != nil {
		t.Fatalf("chat.rewind: %v", err)
	}
	m := rewRes.(map[string]any)
	retired := m["retiredRunIds"].([]string)
	if len(retired) != 1 || retired[0] != "r2" {
		t.Fatalf("retiredRunIds = %v, want [r2]", retired)
	}
	if m["restoredProvider"] != "glm" {
		t.Fatalf("restoredProvider = %v, want glm", m["restoredProvider"])
	}

	// Active boundaries now empty; includeRewound returns b.
	res2, err := hBounds(context.Background(), humanRC, rawList)
	if err != nil {
		t.Fatal(err)
	}
	if got := res2.(map[string]any)["items"].([]chatBoundaryInfo); len(got) != 0 {
		t.Fatalf("active boundaries after rewind = %+v, want empty", got)
	}
	rawInc, _ := json.Marshal(map[string]any{"chatId": chat.ID, "includeRewound": true})
	res3, err := hBounds(context.Background(), humanRC, rawInc)
	if err != nil {
		t.Fatal(err)
	}
	if got := res3.(map[string]any)["items"].([]chatBoundaryInfo); len(got) != 1 || got[0].RewoundAt == nil {
		t.Fatalf("includeRewound boundaries = %+v, want 1 rewound", got)
	}
}
