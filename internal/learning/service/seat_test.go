package service

import (
	"testing"

	"github.com/spacingmind/smind/internal/config"
	"github.com/spacingmind/smind/internal/store"
)

// The skip matches a seat role by the profile-name convention, or an exact
// profile name; an unbound chat is never skipped.
func TestSeatSkipped(t *testing.T) {
	cfg := config.DefaultLearning()
	for _, tc := range []struct {
		profile string
		want    bool
	}{
		{"supervisor", true},
		{"supervisor-box", true},
		{"steward", true},
		{"steward-standards", true},
		{"lead", false},
		{"lead-savant", false},
		{"peer-oc-savant", false},
		{"validator-codex", false},
		{"", false},
	} {
		if got := seatSkipped(cfg, tc.profile); got != tc.want {
			t.Errorf("seatSkipped(%q) = %v, want %v", tc.profile, got, tc.want)
		}
	}
	cfg.SkipSeats = []string{"peer-oc-beam"}
	if !seatSkipped(cfg, "peer-oc-beam") || seatSkipped(cfg, "peer-oc-savant") {
		t.Fatal("an exact profile name entry must match only that profile")
	}
	cfg.SkipSeats = nil
	if seatSkipped(cfg, "supervisor") {
		t.Fatal("an empty skipSeats must skip no seat")
	}
}

// The tail order puts lead/peer/validator seats first, then the chat with more
// failure, correction or redo evidence.
func TestLessCandidate_PrefersSeatsWithRework(t *testing.T) {
	mk := func(id int64, seat string, failed, corrections, userRuns int) store.TailCandidate {
		return store.TailCandidate{Chat: store.Chat{ID: id}, SeatProfile: seat,
			FailedRuns: failed, Corrections: corrections, UserRuns: userRuns}
	}
	leadFailed := mk(1, "lead-savant", 1, 0, 2)
	peerPlain := mk(2, "peer-oc-savant", 0, 0, 1)
	supervisorBusy := mk(3, "supervisor", 0, 0, 1)
	leadPlain := mk(4, "lead", 0, 0, 1)
	otherFailed := mk(5, "some-profile", 2, 0, 3)

	for _, tc := range []struct{ a, b store.TailCandidate }{
		{leadFailed, peerPlain},       // lead before peer
		{peerPlain, supervisorBusy},   // a preferred seat before another one
		{leadFailed, leadPlain},       // same seat: more evidence first
		{otherFailed, supervisorBusy}, // non-preferred seats still rank by evidence
	} {
		if !lessCandidate(tc.a, tc.b) {
			t.Errorf("lessCandidate(%d %q, %d %q) = false, want true", tc.a.ID, tc.a.SeatProfile, tc.b.ID, tc.b.SeatProfile)
		}
		if lessCandidate(tc.b, tc.a) {
			t.Errorf("lessCandidate is not antisymmetric for %d and %d", tc.a.ID, tc.b.ID)
		}
	}
}
