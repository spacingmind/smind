package store

import (
	"testing"
)

func TestChatSendGrants_CreateLookupRevoke(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	ws := grantWorkspaces(t, s, 2)
	sup, err := s.CreateTask(Task{WorkspaceID: ws[0], Title: "sup", Status: "idle"})
	if err != nil {
		t.Fatal(err)
	}
	tgt, err := s.CreateTask(Task{WorkspaceID: ws[0], Title: "lead", Status: "idle"})
	if err != nil {
		t.Fatal(err)
	}
	chat, err := s.CreateChat(tgt.ID, "chat")
	if err != nil {
		t.Fatal(err)
	}
	prof, err := s.CreateAgentProfile(AgentProfile{Name: "supervisor", Provider: "claude-native"})
	if err != nil {
		t.Fatal(err)
	}

	g, err := s.CreateChatSendGrant(sup.ID, prof.ID, tgt.ID, chat.ID)
	if err != nil {
		t.Fatal(err)
	}
	if g.ID == 0 || g.WorkspaceID != ws[0] || g.RevokedAt != nil {
		t.Fatalf("grant = %+v", g)
	}

	got, ok, err := s.ActiveChatSendGrant(sup.ID, prof.ID, tgt.ID, chat.ID)
	if err != nil || !ok || got.ID != g.ID {
		t.Fatalf("active = %+v ok=%v err=%v", got, ok, err)
	}

	// wrong workspace denied on create
	otherSup, err := s.CreateTask(Task{WorkspaceID: ws[1], Title: "sup2", Status: "idle"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateChatSendGrant(otherSup.ID, prof.ID, tgt.ID, chat.ID); err == nil {
		t.Fatal("expected workspace mismatch error")
	}

	rev, err := s.RevokeChatSendGrant(g.ID)
	if err != nil {
		t.Fatal(err)
	}
	if rev.RevokedAt == nil {
		t.Fatalf("expected revoked: %+v", rev)
	}
	_, ok, err = s.ActiveChatSendGrant(sup.ID, prof.ID, tgt.ID, chat.ID)
	if err != nil || ok {
		t.Fatalf("expected no active grant after revoke, ok=%v err=%v", ok, err)
	}
	// idempotent create returns existing active? after revoke a new one can be created
	g2, err := s.CreateChatSendGrant(sup.ID, prof.ID, tgt.ID, chat.ID)
	if err != nil {
		t.Fatal(err)
	}
	if g2.ID == g.ID {
		t.Fatalf("expected new grant after revoke, got same id")
	}
}
