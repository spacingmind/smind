package store

import (
	"errors"
	"testing"
	"time"
)

func compactionChat(t *testing.T, s *Store) Chat {
	t.Helper()
	ws := grantWorkspaces(t, s, 1)
	task, err := s.CreateTask(Task{WorkspaceID: ws[0], Title: "t", Status: "idle"})
	if err != nil {
		t.Fatal(err)
	}
	chat, err := s.CreateChat(task.ID, "c")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.SetChatAgentSession(chat.ID, `{"sessionId":"old"}`); err != nil {
		t.Fatal(err)
	}
	return chat
}

func TestChatCompactions_ClearsSessionRestoresAndClaimsOnce(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	chat := compactionChat(t, s)

	c, err := s.CreateChatCompaction(ChatCompaction{ChatID: chat.ID, Summary: "sum", Seed: "SEED", TurnsSummarised: 3, TurnsKept: 2})
	if err != nil {
		t.Fatal(err)
	}
	got, _ := s.GetChat(chat.ID)
	if got.AgentSession != nil {
		t.Fatalf("session after compaction = %q, want cleared", *got.AgentSession)
	}
	if c.PrevAgentSession == nil || *c.PrevAgentSession != `{"sessionId":"old"}` {
		t.Fatalf("prev session = %v", c.PrevAgentSession)
	}

	seed, ok, err := s.ClaimChatCompactionSeed(chat.ID, time.Now())
	if err != nil || !ok || seed != "SEED" {
		t.Fatalf("first claim = %q %v %v", seed, ok, err)
	}
	if _, ok, _ := s.ClaimChatCompactionSeed(chat.ID, time.Now()); ok {
		t.Fatal("second claim returned the seed again")
	}
	if _, err := s.RestoreChatCompaction(chat.ID); !errors.Is(err, ErrCompactionSeedUsed) {
		t.Fatalf("restore after use = %v, want ErrCompactionSeedUsed", err)
	}
	if err := s.UnclaimChatCompactionSeed(chat.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.RestoreChatCompaction(chat.ID); err != nil {
		t.Fatalf("restore: %v", err)
	}
	got, _ = s.GetChat(chat.ID)
	if got.AgentSession == nil || *got.AgentSession != `{"sessionId":"old"}` {
		t.Fatalf("session after restore = %v", got.AgentSession)
	}
	if _, err := s.ActiveChatCompaction(chat.ID); err == nil {
		t.Fatal("a restored compaction is still active")
	}
	if _, err := s.RestoreChatCompaction(chat.ID); !errors.Is(err, ErrCompactionNotActive) {
		t.Fatalf("second restore = %v", err)
	}
}

func TestChatCompactions_RecompactSupersedesAndKeepsOriginalSession(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	chat := compactionChat(t, s)
	first, _ := s.CreateChatCompaction(ChatCompaction{ChatID: chat.ID, Summary: "a", Seed: "A"})
	second, err := s.CreateChatCompaction(ChatCompaction{ChatID: chat.ID, Summary: "b", Seed: "B"})
	if err != nil {
		t.Fatal(err)
	}
	if second.PrevAgentSession == nil || *second.PrevAgentSession != *first.PrevAgentSession {
		t.Fatalf("unused first seed: second prev = %v, want the original session", second.PrevAgentSession)
	}
	active, err := s.ActiveChatCompaction(chat.ID)
	if err != nil || active.ID != second.ID {
		t.Fatalf("active = %+v %v", active, err)
	}
	list, _ := s.ListChatCompactions(chat.ID)
	if len(list) != 2 || list[1].SupersededAt == nil || list[0].Seed != "" {
		t.Fatalf("list = %+v", list)
	}
}
