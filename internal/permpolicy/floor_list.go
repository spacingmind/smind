package permpolicy

import "sort"

// FloorList lists the compiled-in floor rules (id and reason), sorted by id, so
// onboarding can show them read-only (#1335). Nothing here can change a floor.
func FloorList() []FloorHit {
	out := make([]FloorHit, 0, len(floorReasons))
	for id, r := range floorReasons {
		out = append(out, FloorHit{ID: id, Reason: r})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}
