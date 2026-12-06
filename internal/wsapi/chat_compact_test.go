package wsapi

import (
	"fmt"
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/store"
)

func TestChatCompactRPC_CompactListRestoreAndHumanOnly(t *testing.T) {
	t.Parallel()
	e := newForkEnv(t)
	for i := 0; i < 3; i++ {
		started := time.Date(2026, 11, 6, 9, i, 0, 0, time.UTC)
		fin := started.Add(time.Second)
		if _, err := e.db.CreateRun(store.Run{ID: fmt.Sprintf("x%d", i), TaskID: e.task.ID, ChatID: e.parent.ID, Provider: "claude-native", Prompt: fmt.Sprintf("extra %d", i), Status: "done", StartedAt: started, FinishedAt: &fin}); err != nil {
			t.Fatal(err)
		}
	}
	compact, compactions, restore := handleChatCompact(e.reg), handleChatCompactions(e.db), handleChatCompactRestore(e.reg, e.db)
	args := map[string]any{"chatId": e.parent.ID, "keepTurns": 2}

	if _, err := e.call(t, compact, &requestContext{runScoped: true}, args); err == nil {
		t.Fatal("an agent compacted a chat")
	}
	got, err := e.call(t, compact, humanRC, args)
	if err != nil {
		t.Fatal(err)
	}
	info := got.(map[string]any)["compaction"].(*chatCompactionInfo)
	if info.TurnsSummarised != 2 || info.TurnsKept != 2 || !info.Active || info.Delivered || info.SizeBytes == 0 || info.Actor != "human" {
		t.Fatalf("compaction = %+v", info)
	}

	// The chat list carries the active view; the seed stays out of it.
	list, err := e.call(t, e.list, humanRC, map[string]any{"taskId": e.task.ID})
	if err != nil {
		t.Fatal(err)
	}
	chats := list.([]chatView)
	var found bool
	for _, c := range chats {
		if c.ID == e.parent.ID {
			found = c.Compaction != nil && c.Compaction.Seed == "" && c.Compaction.TurnsKept == 2
		}
	}
	if !found {
		t.Fatalf("chat.list lacks the compaction: %+v", chats)
	}

	res, err := e.call(t, compactions, humanRC, map[string]any{"chatId": e.parent.ID, "includeSeed": true})
	if err != nil {
		t.Fatal(err)
	}
	items := res.(map[string]any)["items"].([]*chatCompactionInfo)
	if len(items) != 1 || items[0].Seed == "" {
		t.Fatalf("compactions = %+v", items)
	}

	if _, err := e.call(t, restore, humanRC, map[string]any{"chatId": e.parent.ID}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.call(t, restore, humanRC, map[string]any{"chatId": e.parent.ID}); err == nil {
		t.Fatal("a second restore succeeded")
	}
	if _, err := e.call(t, compact, humanRC, map[string]any{"chatId": e.other.ID}); err == nil {
		t.Fatal("a one-turn chat was compacted")
	}
}
