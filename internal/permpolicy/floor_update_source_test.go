package permpolicy

import "testing"

// TestFloor_UpdateFromSourceDenied (#1424): building a ref and swapping the
// daemon's binary is the Human's; the floor hit is what an agent's attempt
// leaves in the policy audit.
func TestFloor_UpdateFromSourceDenied(t *testing.T) {
	t.Parallel()
	if !HumanOnlyCLI([]string{"update", "--from-source", "origin/develop"}) || !HumanOnlyCLI([]string{"update", "--from-source=v1"}) {
		t.Fatal("update --from-source is not human-only")
	}
	checkFloorCases(t, []floorCase{
		{"smind update --from-source origin/develop", "no-self-approve"},
		{"smind update --from-source=origin/develop --app", "no-self-approve"},
		{"sh -c 'smind update --from-source HEAD'", "no-self-approve"},
	})
}
