package store

import (
	"errors"
	"testing"
)

func TestStore_AgentProfiles(t *testing.T) {
	t.Parallel()

	s := newTestStore(t)
	created, err := s.CreateAgentProfile(AgentProfile{
		Name: "UI work", Provider: "claude-native", PermissionMode: "plan", ThinkingLevel: "standard", Notes: "For UI polish.",
	})
	if err != nil {
		t.Fatalf("CreateAgentProfile() error = %v", err)
	}
	if created.ID == 0 {
		t.Fatalf("CreateAgentProfile() ID = 0, want nonzero")
	}

	got, err := s.GetAgentProfile(created.ID)
	if err != nil {
		t.Fatalf("GetAgentProfile() error = %v", err)
	}
	assertAgentProfilesEqual(t, got, created)
}

func TestStore_ListAgentProfilesOrdering(t *testing.T) {
	t.Parallel()

	s := newTestStore(t)
	first, err := s.CreateAgentProfile(AgentProfile{Name: "first", Provider: "claude-native"})
	if err != nil {
		t.Fatalf("CreateAgentProfile() error = %v", err)
	}
	second, err := s.CreateAgentProfile(AgentProfile{Name: "second", Provider: "glm"})
	if err != nil {
		t.Fatalf("CreateAgentProfile() error = %v", err)
	}

	list, err := s.ListAgentProfiles()
	if err != nil {
		t.Fatalf("ListAgentProfiles() error = %v", err)
	}
	if len(list) != 2 || list[0].ID != first.ID || list[1].ID != second.ID {
		t.Fatalf("ListAgentProfiles() = %+v, want [%+v %+v]", list, first, second)
	}
}

func TestStore_ListAgentProfilesEmpty(t *testing.T) {
	t.Parallel()

	s := newTestStore(t)
	list, err := s.ListAgentProfiles()
	if err != nil {
		t.Fatalf("ListAgentProfiles() error = %v", err)
	}
	if list == nil || len(list) != 0 {
		t.Fatalf("ListAgentProfiles() = %+v, want empty non-nil slice", list)
	}
}

func TestStore_UpdateAgentProfile(t *testing.T) {
	t.Parallel()

	s := newTestStore(t)
	created, err := s.CreateAgentProfile(AgentProfile{Name: "old", Provider: "claude-native", PermissionMode: "acceptEdits"})
	if err != nil {
		t.Fatalf("CreateAgentProfile() error = %v", err)
	}

	advanceClock(created.UpdatedAt)
	updated, err := s.UpdateAgentProfile(AgentProfile{
		ID: created.ID, Name: "new", Provider: "glm", PermissionMode: "accept_edits", AutoAccept: true, ThinkingLevel: "", Notes: "updated",
	})
	if err != nil {
		t.Fatalf("UpdateAgentProfile() error = %v", err)
	}
	if !updated.CreatedAt.Equal(created.CreatedAt) {
		t.Errorf("UpdateAgentProfile() CreatedAt = %v, want unchanged %v", updated.CreatedAt, created.CreatedAt)
	}
	if updated.UpdatedAt.Equal(created.UpdatedAt) {
		t.Errorf("UpdateAgentProfile() UpdatedAt unchanged, want a newer timestamp")
	}

	got, err := s.GetAgentProfile(created.ID)
	if err != nil {
		t.Fatalf("GetAgentProfile() error = %v", err)
	}
	if got.Name != "new" || got.Provider != "glm" || got.PermissionMode != "accept_edits" || !got.AutoAccept || got.Notes != "updated" {
		t.Fatalf("GetAgentProfile() after update = %+v, want fields replaced", got)
	}
}

func TestStore_UpdateAgentProfileMissing(t *testing.T) {
	t.Parallel()

	s := newTestStore(t)
	if _, err := s.UpdateAgentProfile(AgentProfile{ID: 999, Name: "x", Provider: "claude-native"}); err == nil {
		t.Fatalf("UpdateAgentProfile(missing) error = nil, want error")
	}
}

func TestStore_DeleteAgentProfile(t *testing.T) {
	t.Parallel()

	s := newTestStore(t)
	created, err := s.CreateAgentProfile(AgentProfile{Name: "throwaway", Provider: "claude-native"})
	if err != nil {
		t.Fatalf("CreateAgentProfile() error = %v", err)
	}

	if err := s.DeleteAgentProfile(created.ID); err != nil {
		t.Fatalf("DeleteAgentProfile() error = %v", err)
	}
	if _, err := s.GetAgentProfile(created.ID); err == nil {
		t.Fatalf("GetAgentProfile() after delete error = nil, want not-found error")
	}
}

func TestStore_DeleteAgentProfileMissing(t *testing.T) {
	t.Parallel()

	s := newTestStore(t)
	if err := s.DeleteAgentProfile(999); err == nil {
		t.Fatalf("DeleteAgentProfile(missing) error = nil, want error")
	}
}

func assertAgentProfilesEqual(t *testing.T, got, want AgentProfile) {
	t.Helper()
	if got.ID != want.ID || got.Name != want.Name || got.Provider != want.Provider ||
		got.PermissionMode != want.PermissionMode || got.AutoAccept != want.AutoAccept || got.ThinkingLevel != want.ThinkingLevel || got.Model != want.Model || got.Notes != want.Notes {
		t.Errorf("agent profile fields = %+v, want %+v", got, want)
	}
	if !got.CreatedAt.Equal(want.CreatedAt) || !got.UpdatedAt.Equal(want.UpdatedAt) {
		t.Errorf("agent profile timestamps = %+v, want %+v", got, want)
	}
}

func TestStore_UpdateAgentProfileIf(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	created, err := s.CreateAgentProfile(AgentProfile{Name: "seat", Provider: "claude-native", Instructions: "v1"})
	if err != nil {
		t.Fatal(err)
	}
	next := created
	next.Instructions = "v2"
	updated, err := s.UpdateAgentProfileIf(next, created.UpdatedAt)
	if err != nil || updated.Instructions != "v2" {
		t.Fatalf("guarded update with the right updatedAt = %+v, %v", updated, err)
	}
	// someone else edited meanwhile: the stale expectation is refused and writes nothing
	stale := created
	stale.Instructions = "v3"
	if _, err := s.UpdateAgentProfileIf(stale, created.UpdatedAt); !errors.Is(err, ErrAgentProfileChanged) {
		t.Fatalf("guarded update with a stale updatedAt error = %v, want ErrAgentProfileChanged", err)
	}
	got, err := s.GetAgentProfile(created.ID)
	if err != nil || got.Instructions != "v2" {
		t.Fatalf("stored profile = %+v, %v; a refused update must change nothing", got, err)
	}
	// the unguarded update is unchanged
	other := got
	other.Instructions = "v4"
	if _, err := s.UpdateAgentProfile(other); err != nil {
		t.Fatalf("unguarded update error = %v", err)
	}
}

func TestProfileDefaultWorktree_SupervisorDefaultsNone(t *testing.T) {
	st := newTestStore(t)
	orch := true
	p, err := st.CreateAgentProfile(AgentProfile{
		Name:               "supervisor",
		Provider:           "claude-native",
		OrchestrationTools: &orch,
		ChildPolicy:        "profiles",
	})
	if err != nil {
		t.Fatalf("CreateAgentProfile: %v", err)
	}
	if p.DefaultWorktree != "none" {
		t.Fatalf("DefaultWorktree = %q, want none", p.DefaultWorktree)
	}
	got, err := st.GetAgentProfile(p.ID)
	if err != nil {
		t.Fatalf("GetAgentProfile: %v", err)
	}
	if got.DefaultWorktree != "none" {
		t.Fatalf("stored DefaultWorktree = %q, want none", got.DefaultWorktree)
	}

	leaf, err := st.CreateAgentProfile(AgentProfile{
		Name:               "lead",
		Provider:           "claude-native",
		OrchestrationTools: &orch,
		ChildPolicy:        "leaf",
	})
	if err != nil {
		t.Fatalf("CreateAgentProfile lead: %v", err)
	}
	if leaf.DefaultWorktree != "git" {
		t.Fatalf("lead DefaultWorktree = %q, want git", leaf.DefaultWorktree)
	}
}

func TestProfileDefaultWorktree_MigrationAndExplicitOverrideSurviveReopen(t *testing.T) {
	s := newTestStore(t)
	orch := true
	p, err := s.CreateAgentProfile(AgentProfile{Name: "explicit git supervisor", Provider: "glm", OrchestrationTools: &orch, ChildPolicy: "profiles", DefaultWorktree: "git"})
	if err != nil {
		t.Fatal(err)
	}
	if err := migrate(s.db); err != nil {
		t.Fatal(err)
	}
	got, err := s.GetAgentProfile(p.ID)
	if err != nil || got.DefaultWorktree != "git" {
		t.Fatalf("explicit override lost after migration: %+v %v", got, err)
	}
	// Rows predating this feature have an empty stored default. Derive the Supervisor default.
	if _, err := s.db.Exec(`UPDATE agent_profiles SET default_worktree = '' WHERE id = ?`, p.ID); err != nil {
		t.Fatal(err)
	}
	got, err = s.GetAgentProfile(p.ID)
	if err != nil || got.DefaultWorktree != "none" {
		t.Fatalf("legacy Supervisor default: %+v %v", got, err)
	}
	// A database predating the column gets the same semantics.
	if _, err := s.db.Exec(`ALTER TABLE agent_profiles DROP COLUMN default_worktree`); err != nil {
		t.Fatal(err)
	}
	if err := migrate(s.db); err != nil {
		t.Fatal(err)
	}
	got, err = s.GetAgentProfile(p.ID)
	if err != nil || got.DefaultWorktree != "none" {
		t.Fatalf("migrated Supervisor default: %+v %v", got, err)
	}
	if _, err := s.CreateAgentProfile(AgentProfile{Name: "bad", Provider: "glm", DefaultWorktree: "invalid"}); err == nil {
		t.Fatal("invalid mode accepted")
	}
}

func TestStore_AgentProfileToolsRoundTrip(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	p, err := s.CreateAgentProfile(AgentProfile{Name: "t", Provider: "glm", Tools: []string{"github__list_*", "docs"}})
	if err != nil {
		t.Fatal(err)
	}
	got, err := s.GetAgentProfile(p.ID)
	if err != nil || len(got.Tools) != 2 || got.Tools[0] != "github__list_*" {
		t.Fatalf("tools = %v, err %v", got.Tools, err)
	}
	got.Tools = nil
	if _, err := s.UpdateAgentProfile(got); err != nil {
		t.Fatal(err)
	}
	if got, _ = s.GetAgentProfile(p.ID); len(got.Tools) != 0 {
		t.Fatalf("cleared tools = %v", got.Tools)
	}
}
