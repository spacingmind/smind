package store

import "testing"

func TestWorkspaceMode_DefaultSupervisedAndRoundTrip(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	w, err := s.CreateWorkspace(Workspace{Path: t.TempDir(), Title: "W"})
	if err != nil {
		t.Fatal(err)
	}
	got, err := s.GetWorkspaceMode(w.ID)
	if err != nil || got.Mode != ModeSupervised || got.MergeRule != MergeRuleHuman {
		t.Fatalf("missing row = %+v, %v; want supervised/human", got, err)
	}
	if err := s.SaveWorkspaceMode(WorkspaceMode{WorkspaceID: w.ID, Mode: ModeSteward, Preset: "managed", MergeRule: MergeRuleRule, UpdatedBy: "human"}); err != nil {
		t.Fatal(err)
	}
	got, _ = s.GetWorkspaceMode(w.ID)
	if got.Mode != ModeSteward || got.Preset != "managed" || got.MergeRule != MergeRuleRule || got.UpdatedBy != "human" {
		t.Fatalf("after save = %+v", got)
	}
	if err := s.SaveWorkspaceMode(WorkspaceMode{WorkspaceID: w.ID, Mode: "auto"}); err == nil {
		t.Fatal("unknown mode accepted")
	}
}
