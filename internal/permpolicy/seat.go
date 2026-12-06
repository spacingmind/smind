package permpolicy

import "strings"

// seatRoles are the roles a `seats:` entry may name besides an exact profile
// name (issue #1310).
var seatRoles = []string{"lead", "peer", "validator", "supervisor", "steward"}

// SeatRole is the role of a profile name: the name itself when it is a role
// ("lead"), or the role before the first dash of a profile that follows the
// seat naming convention ("lead-agy", "peer-oc-beam", "validator-codex").
// Anything else has no role (""). The role is derived from the name only, so an
// agent cannot pick one: profiles are created by the Human.
func SeatRole(name string) string {
	head, _, _ := strings.Cut(name, "-")
	for _, r := range seatRoles {
		if head == r {
			return r
		}
	}
	return ""
}

// seatMatches reports whether a rule's `seats:` list covers the request's
// profile: an entry equal to the profile name (exact) OR to its role. The two
// forms are one OR predicate, so there is no precedence between them; a role
// entry never widens beyond profiles of that role, and the floor runs before
// any rule for every seat.
func seatMatches(seats []string, name string) bool {
	if name == "" {
		return false
	}
	if containsWord(seats, name) {
		return true
	}
	role := SeatRole(name)
	return role != "" && containsWord(seats, role)
}
