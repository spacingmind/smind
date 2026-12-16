package goal

import "math"

// Shares (#1590). Active goals divide the daemon's goal run slots and its
// daily goal spend by their Human-set weights: a goal's share is its weight
// over the sum of the active goals' weights. A goal at its share waits, so
// one goal cannot take what the others need. Paused, draft and finished
// goals hold no share, so pausing a goal hands its share to the others.

// WeightOf is the weight a goal counts with: its own, or MinWeight unset.
func WeightOf(w *int) int {
	if w == nil || *w < MinWeight {
		return MinWeight
	}
	return *w
}

// shareFraction is id's part of the weights, 0 when id is not among them.
func shareFraction(weights map[int64]int, id int64) float64 {
	own, ok := weights[id]
	if !ok {
		return 0
	}
	sum := 0
	for _, w := range weights {
		sum += w
	}
	if sum <= 0 {
		return 0
	}
	return float64(own) / float64(sum)
}

// RunSlots is how many goal runs id may have running at once out of total:
// its share rounded down, at least one, so every active goal can move.
// It is 0 when id is not an active goal or total is 0 (shares off).
func RunSlots(weights map[int64]int, id int64, total int) int {
	f := shareFraction(weights, id)
	if f == 0 || total <= 0 {
		return 0
	}
	return max(1, int(math.Floor(f*float64(total))))
}

// SpendShare is id's part of a daily spend of total USD; 0 when id is not
// an active goal or total is 0 (off).
func SpendShare(weights map[int64]int, id int64, total float64) float64 {
	if total <= 0 {
		return 0
	}
	return shareFraction(weights, id) * total
}
