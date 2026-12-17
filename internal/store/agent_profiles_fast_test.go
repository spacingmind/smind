package store

import "testing"

// #1296: fastTools round-trips as unset, false and true.
func TestStore_AgentProfileFastTools(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	off := false
	p, err := s.CreateAgentProfile(AgentProfile{Name: "lead", Provider: "glm", FastTools: &off})
	if err != nil {
		t.Fatal(err)
	}
	got, err := s.GetAgentProfile(p.ID)
	if err != nil || got.FastTools == nil || *got.FastTools {
		t.Fatalf("after create: fastTools = %v, err %v; want false", got.FastTools, err)
	}
	on := true
	got.FastTools = &on
	if _, err := s.UpdateAgentProfile(got); err != nil {
		t.Fatal(err)
	}
	if got, err = s.GetAgentProfile(p.ID); err != nil || got.FastTools == nil || !*got.FastTools {
		t.Fatalf("after update: fastTools = %v, err %v; want true", got.FastTools, err)
	}
	got.FastTools = nil
	if _, err := s.UpdateAgentProfile(got); err != nil {
		t.Fatal(err)
	}
	if got, err = s.GetAgentProfile(p.ID); err != nil || got.FastTools != nil {
		t.Fatalf("after reset: fastTools = %v, err %v; want unset", got.FastTools, err)
	}
}
