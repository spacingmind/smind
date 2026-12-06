package profiles

import (
	"strings"
	"time"

	"github.com/spacingmind/smind/internal/store"
)

// Stuck-after (E6 of Discussion #1229, #1275) is how long a seat may make no
// meaningful progress before it counts as stuck. A profile may override it
// (agent_profiles.stuck_after_minutes); otherwise its seat kind's default
// applies, and a caller with no seat context (a plain task) gets its fallback
// (orchestration.noProgressMinutes for the busy-loop flag,
// orchestration.stallAlertMinutes for the stall absence timer).

// SeatKind is the role a profile plays in a task tree.
type SeatKind string

const (
	SeatSupervisor SeatKind = "supervisor" // a root orchestration seat
	SeatLead       SeatKind = "lead"       // an orchestration seat with a parent
	SeatPeer       SeatKind = "peer"       // a leaf child doing bounded work
	SeatValidator  SeatKind = "validator"  // the ADR-0045 judge
	SeatSteward    SeatKind = "steward"    // the ADR-0047 review seat
	SeatOther      SeatKind = "other"      // a plain profile with no seat role
)

// SeatStuckAfter is the default stuck-after per seat kind. A supervisor waits
// on its children (their progress counts as its subtree's), a validator may
// run a long suite, and a peer is expected to turn work around quickly.
var SeatStuckAfter = map[SeatKind]time.Duration{
	SeatSupervisor: 30 * time.Minute,
	SeatLead:       20 * time.Minute,
	SeatPeer:       20 * time.Minute,
	SeatValidator:  30 * time.Minute,
	SeatSteward:    20 * time.Minute,
}

// SeatKindOf derives a profile's seat kind. The role pack names its seats
// (lead, peer-*, validator, steward*, supervisor), so the name decides first;
// a custom profile falls back to its shape: an orchestration seat is a lead,
// anything else a peer.
func SeatKindOf(p store.AgentProfile) SeatKind {
	name := strings.ToLower(p.Name)
	switch {
	case strings.Contains(name, "validator"):
		return SeatValidator
	case strings.Contains(name, "steward"):
		return SeatSteward
	case strings.Contains(name, "supervisor"):
		return SeatSupervisor
	case strings.Contains(name, "lead"):
		return SeatLead
	case strings.Contains(name, "peer"):
		return SeatPeer
	}
	if p.OrchestrationTools != nil && *p.OrchestrationTools {
		return SeatLead
	}
	if p.ChildPolicy == "none" || p.OrchestrationTools != nil {
		return SeatPeer
	}
	return SeatOther
}

// StuckAfter resolves a profile's stuck-after: its own override, else its
// seat kind's default, else fallback.
func StuckAfter(p store.AgentProfile, fallback time.Duration) time.Duration {
	if p.StuckAfterMinutes != nil && *p.StuckAfterMinutes > 0 {
		return time.Duration(*p.StuckAfterMinutes) * time.Minute
	}
	if d, ok := SeatStuckAfter[SeatKindOf(p)]; ok {
		return d
	}
	return fallback
}
