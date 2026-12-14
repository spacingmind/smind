package store

import (
	"strings"
	"testing"
)

func TestWorkspaceAgentContext_DefaultsAndRoundTrip(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	ws, err := s.CreateWorkspace(Workspace{Path: t.TempDir(), Title: "w"})
	if err != nil {
		t.Fatal(err)
	}
	got, err := s.GetWorkspaceAgentContext(ws.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got != DefaultWorkspaceAgentContext() || got.Snapshot {
		t.Fatalf("never-saved context = %+v, want the defaults with the snapshot off", got)
	}
	want := WorkspaceAgentContext{Snapshot: true, Git: false, Tree: true, Commands: false, ByteCap: 900, Notes: "  use task test\r\n  "}
	saved, err := s.SetWorkspaceAgentContext(ws.ID, want)
	if err != nil {
		t.Fatal(err)
	}
	if saved.Notes != "use task test" {
		t.Fatalf("notes not normalized: %q", saved.Notes)
	}
	got, err = s.GetWorkspaceAgentContext(ws.ID)
	if err != nil || got != saved {
		t.Fatalf("round trip = %+v (%v), want %+v", got, err, saved)
	}
	if _, err := s.SetWorkspaceAgentContext(ws.ID+100, want); err == nil {
		t.Fatal("unknown workspace saved")
	}
}

func TestWorkspaceAgentNotes_Capped(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	ws, err := s.CreateWorkspace(Workspace{Path: t.TempDir(), Title: "w"})
	if err != nil {
		t.Fatal(err)
	}
	c := DefaultWorkspaceAgentContext()
	c.Notes = strings.Repeat("x", AgentNotesMaxBytes+1)
	if _, err := s.SetWorkspaceAgentContext(ws.ID, c); err == nil || !strings.Contains(err.Error(), "limit") {
		t.Fatalf("over-cap notes: err = %v", err)
	}
	c.Notes = strings.Repeat("x", AgentNotesMaxBytes)
	if _, err := s.SetWorkspaceAgentContext(ws.ID, c); err != nil {
		t.Fatalf("notes at the cap refused: %v", err)
	}
	for _, n := range []int{AgentContextMinByteCap - 1, AgentContextMaxByteCap + 1, -5} {
		c := DefaultWorkspaceAgentContext()
		c.ByteCap = n
		if _, err := s.SetWorkspaceAgentContext(ws.ID, c); err == nil {
			t.Errorf("byteCap %d accepted", n)
		}
	}
}
