package service

import (
	"github.com/spacingmind/smind/internal/config"
	"github.com/spacingmind/smind/internal/permpolicy"
	"github.com/spacingmind/smind/internal/store"
)

// seatSkipped reports whether the chat's seat is in learning.skipSeats,
// matched by role ("supervisor", derived from the profile name by the seat
// naming convention) or by exact profile name. A chat with no profile has no
// seat and is never skipped.
func seatSkipped(cfg config.LearningConfig, seatProfile string) bool {
	if seatProfile == "" {
		return false
	}
	role := permpolicy.SeatRole(seatProfile)
	for _, skip := range cfg.SkipSeats {
		if skip == seatProfile || (role != "" && skip == role) {
			return true
		}
	}
	return false
}

// seatRank orders seats for reflection: lead, peer and validator chats come
// first (failures, corrections and rework there are the useful evidence),
// every other seat or no seat after them.
func seatRank(seatProfile string) int {
	switch permpolicy.SeatRole(seatProfile) {
	case "lead":
		return 0
	case "peer":
		return 1
	case "validator":
		return 2
	default:
		return 3
	}
}

// reworkScore is a chat's evidence of failed, corrected or repeated work:
// a failed run weighs most, then an interrupted (corrected) run, then each
// user run after the first (the work was redone).
func reworkScore(c store.TailCandidate) int {
	extra := c.UserRuns - 1
	if extra < 0 {
		extra = 0
	}
	return 3*c.FailedRuns + 2*c.Corrections + extra
}

// lessCandidate orders tail candidates: preferred seat first, then more
// rework evidence, then the larger pending window, then id for stability.
func lessCandidate(a, b store.TailCandidate) bool {
	if ra, rb := seatRank(a.SeatProfile), seatRank(b.SeatProfile); ra != rb {
		return ra < rb
	}
	if ea, eb := reworkScore(a), reworkScore(b); ea != eb {
		return ea > eb
	}
	if a.LearnPending != b.LearnPending {
		return a.LearnPending > b.LearnPending
	}
	return a.ID < b.ID
}
