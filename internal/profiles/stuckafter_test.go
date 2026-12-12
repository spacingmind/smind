package profiles

import (
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/store"
)

func int64Ptr(v int64) *int64 { return &v }

func TestSeatKindOf_RolePackNames(t *testing.T) {
	cases := []struct {
		name string
		p    store.AgentProfile
		want SeatKind
	}{
		{"lead", store.AgentProfile{Name: "lead"}, SeatLead},
		{"peer-sonnet", store.AgentProfile{Name: "peer-sonnet"}, SeatPeer},
		{"validator", store.AgentProfile{Name: "validator"}, SeatValidator},
		{"steward-standards", store.AgentProfile{Name: "steward-standards"}, SeatSteward},
		{"supervisor", store.AgentProfile{Name: "supervisor"}, SeatSupervisor},
		{"custom orchestration", store.AgentProfile{Name: "ops", OrchestrationTools: boolPtr(true)}, SeatLead},
		{"custom leaf", store.AgentProfile{Name: "worker", ChildPolicy: "none"}, SeatPeer},
		{"plain", store.AgentProfile{Name: "plain"}, SeatOther},
	}
	for _, c := range cases {
		if got := SeatKindOf(c.p); got != c.want {
			t.Errorf("%s: SeatKindOf = %q, want %q", c.name, got, c.want)
		}
	}
}

func TestStuckAfter_ProfileOverrideBeatsSeatDefault(t *testing.T) {
	peer := store.AgentProfile{Name: "peer-sonnet"}
	if got := StuckAfter(peer, time.Minute); got != SeatStuckAfter[SeatPeer] {
		t.Fatalf("peer stuck-after = %v, want its seat default %v", got, SeatStuckAfter[SeatPeer])
	}
	peer.StuckAfterMinutes = int64Ptr(5)
	if got := StuckAfter(peer, time.Minute); got != 5*time.Minute {
		t.Fatalf("peer override = %v, want 5m", got)
	}
	plain := store.AgentProfile{Name: "plain"}
	if got := StuckAfter(plain, 7*time.Minute); got != 7*time.Minute {
		t.Fatalf("plain fallback = %v, want 7m", got)
	}
}

func TestTargetLeadCount_Validation(t *testing.T) {
	p := store.AgentProfile{Name: "supervisor", Provider: "glm"}
	if err := validateLimits(&p); err != nil {
		t.Fatalf("nil targetLeadCount unexpected err: %v", err)
	}
	p.TargetLeadCount = int64Ptr(3)
	if err := validateLimits(&p); err != nil {
		t.Fatalf("positive targetLeadCount unexpected err: %v", err)
	}
	for _, bad := range []int64{0, -2} {
		p.TargetLeadCount = int64Ptr(bad)
		if err := validateLimits(&p); err == nil {
			t.Fatalf("targetLeadCount=%d: expected validation error, got nil", bad)
		}
	}
}

func TestTools_Validation(t *testing.T) {
	p := store.AgentProfile{Name: "p", Provider: "glm"}
	if err := validateLimits(&p); err != nil {
		t.Fatalf("unset tools: %v", err)
	}
	p.Tools = []string{"github__list_*", "docs"}
	if err := validateLimits(&p); err != nil {
		t.Fatalf("valid tools: %v", err)
	}
	p.Tools = []string{"bad name"}
	if err := validateLimits(&p); err == nil {
		t.Fatal("a pattern with a space must be refused")
	}
}
