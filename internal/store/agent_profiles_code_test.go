package store

import "testing"

// #1695: codeMode round-trips as unset (nil), false, and true.
func TestStore_AgentProfileCodeMode(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)

	// Default unset (nil) = off.
	p, err := s.CreateAgentProfile(AgentProfile{Name: "coder", Provider: "claude-native"})
	if err != nil {
		t.Fatal(err)
	}
	got, err := s.GetAgentProfile(p.ID)
	if err != nil || got.CodeMode != nil {
		t.Fatalf("after default create: codeMode = %v, err %v; want nil", got.CodeMode, err)
	}

	on := true
	got.CodeMode = &on
	if _, err := s.UpdateAgentProfile(got); err != nil {
		t.Fatal(err)
	}
	if got, err = s.GetAgentProfile(p.ID); err != nil || got.CodeMode == nil || !*got.CodeMode {
		t.Fatalf("after update true: codeMode = %v, err %v; want true", got.CodeMode, err)
	}

	off := false
	got.CodeMode = &off
	if _, err := s.UpdateAgentProfile(got); err != nil {
		t.Fatal(err)
	}
	if got, err = s.GetAgentProfile(p.ID); err != nil || got.CodeMode == nil || *got.CodeMode {
		t.Fatalf("after update false: codeMode = %v, err %v; want false", got.CodeMode, err)
	}

	got.CodeMode = nil
	if _, err := s.UpdateAgentProfile(got); err != nil {
		t.Fatal(err)
	}
	if got, err = s.GetAgentProfile(p.ID); err != nil || got.CodeMode != nil {
		t.Fatalf("after reset nil: codeMode = %v, err %v; want nil", got.CodeMode, err)
	}
}
