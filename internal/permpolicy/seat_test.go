package permpolicy

import "testing"

func TestPolicy_SeatRole_MatchesAnyLeadProfile(t *testing.T) {
	t.Parallel()
	pol := mustLoad(t, scoped("lead-role", "    seats: [lead]\n"))
	for _, seat := range []string{"lead", "lead-agy", "lead-agy-sonnet", "lead-oc-iceman", "lead-claude-s"} {
		req := dReq(t, "go test ./...")
		req.Seat = seat
		wantAction(t, Decide(req, pol), ActionAllow)
	}
	// Other roles and lookalikes do not match the lead role.
	for _, seat := range []string{"peer-oc-beam", "validator-codex", "leader", "leadx-1", "steward", "xlead", ""} {
		req := dReq(t, "go test ./...")
		req.Seat = seat
		wantAction(t, Decide(req, pol), ActionAsk)
	}
	// The other roles match their own entries.
	pol = mustLoad(t, scoped("roles", "    seats: [peer, validator, supervisor, steward]\n"))
	for _, seat := range []string{"peer-sonnet", "validator", "validator-grok", "supervisor-x", "steward-standards"} {
		req := dReq(t, "go test ./...")
		req.Seat = seat
		wantAction(t, Decide(req, pol), ActionAllow)
	}
}

func TestPolicy_SeatRole_NeverWidensFloor(t *testing.T) {
	t.Parallel()
	pol := &Policy{Version: 1, Sha: "abc", Rules: []Rule{{
		ID: "stash-ok", Action: ActionAllow, Why: "w",
		Match: Match{
			Seats:   []string{"lead"},
			Tool:    "Bash",
			Command: &CommandMatch{Argv0: "git", Subcommand: "stash"},
			Paths:   &PathsMatch{Within: []string{"{worktree}"}},
		},
	}}}
	req := dReq(t, "git stash")
	req.Seat = "lead-agy"
	d := Decide(req, pol)
	wantAction(t, d, ActionDeny)
	if d.FloorID != "no-stash" {
		t.Errorf("FloorID = %q, want no-stash", d.FloorID)
	}
}

func TestPolicy_SeatName_StillMatchesExact(t *testing.T) {
	t.Parallel()
	pol := mustLoad(t, scoped("one-seat", "    seats: [lead-agy]\n"))
	req := dReq(t, "go test ./...")
	req.Seat = "lead-agy"
	wantAction(t, Decide(req, pol), ActionAllow)
	for _, seat := range []string{"lead", "lead-agy-sonnet", "lead-oc-iceman", "peer-agy"} {
		req.Seat = seat
		wantAction(t, Decide(req, pol), ActionAsk)
	}
	// A name entry that is not a role keeps matching exactly (an exact name wins
	// nothing over a role: both are one OR predicate, rule order never matters).
	pol = mustLoad(t, scoped("legacy", "    seats: [coder]\n"))
	req.Seat = "coder"
	wantAction(t, Decide(req, pol), ActionAllow)
}
