package store

import (
	"fmt"

	"github.com/spacingmind/smind/internal/goal"
)

// Autonomy evidence (#1587). The goal page shows, next to a goal's level, the
// record that justifies it, read only from stored rows of the goal's own work:
//
//   - first-pass rate: of the goal's tasks with a reviewed delivered handoff,
//     the share whose first reviewed delivery was accepted;
//   - drafts: how many of the goal's drafts the Human approved as drafted and
//     how many were rejected (a draft cannot be edited in smind, so a
//     rejection is the sign the draft needed work);
//   - reverts: of the merged pull requests of the goal's linked tasks, how
//     many a merged GitHub revert pull request undid. They are measured only
//     after the goal runner's first complete look (goal_reverts.go), and
//     reported as not measured, never as zero, before it.

// GoalEvidence is the evidence for one goal's autonomy level.
type GoalEvidence struct {
	// ReviewedTasks counts the goal's tasks with at least one reviewed
	// delivered handoff.
	ReviewedTasks int `json:"reviewedTasks"`
	// FirstPassTasks counts those whose first reviewed delivery was accepted.
	FirstPassTasks int `json:"firstPassTasks"`
	// FirstPassPct is FirstPassTasks out of ReviewedTasks, nil with none.
	FirstPassPct *float64 `json:"firstPassPct"`
	// DraftsApproved and DraftsRejected count the goal's answered drafts.
	DraftsApproved int `json:"draftsApproved"`
	DraftsRejected int `json:"draftsRejected"`
	// RevertsMeasured is true once the goal runner looked for reverts.
	RevertsMeasured bool `json:"revertsMeasured"`
	// MergedPRs counts the merged pull requests of the goal's linked tasks;
	// RevertedPRs those of them found reverted.
	MergedPRs   int `json:"mergedPrs"`
	RevertedPRs int `json:"revertedPrs"`
}

// GoalEvidence reads the evidence for goal goalID from its own runs (goal_runs),
// drafts and the reverts of its merged pull requests. Child goals keep their own evidence.
func (s *Store) GoalEvidence(goalID int64) (GoalEvidence, error) {
	var ev GoalEvidence
	rows, err := s.db.Query(`SELECT h.task_id, h.review_outcome FROM run_handoffs h
		JOIN goal_runs gr ON gr.run_id = h.run_id
		WHERE gr.goal_id = ? AND h.outcome = ? AND h.review_outcome IN (?, ?)
		ORDER BY h.task_id, h.submitted_at, h.run_id`,
		goalID, HandoffDelivered, HandoffReviewAccepted, HandoffReviewRejected)
	if err != nil {
		return GoalEvidence{}, fmt.Errorf("goal evidence handoffs: %w", err)
	}
	defer rows.Close()
	seen := map[int64]bool{}
	for rows.Next() {
		var (
			taskID  int64
			outcome string
		)
		if err := rows.Scan(&taskID, &outcome); err != nil {
			return GoalEvidence{}, err
		}
		if seen[taskID] {
			continue
		}
		seen[taskID] = true
		ev.ReviewedTasks++
		if outcome == HandoffReviewAccepted {
			ev.FirstPassTasks++
		}
	}
	if err := rows.Err(); err != nil {
		return GoalEvidence{}, err
	}
	if ev.ReviewedTasks > 0 {
		pct := 100 * float64(ev.FirstPassTasks) / float64(ev.ReviewedTasks)
		ev.FirstPassPct = &pct
	}
	err = s.db.QueryRow(`SELECT
		COALESCE(SUM(CASE WHEN state = ? THEN 1 ELSE 0 END), 0),
		COALESCE(SUM(CASE WHEN state = ? THEN 1 ELSE 0 END), 0)
		FROM goal_drafts WHERE goal_id = ?`, goal.DraftApproved, goal.DraftRejected, goalID).Scan(&ev.DraftsApproved, &ev.DraftsRejected)
	if err != nil {
		return GoalEvidence{}, fmt.Errorf("goal evidence drafts: %w", err)
	}
	if _, ev.RevertsMeasured, err = s.GoalRevertsCheckedAt(goalID); err != nil {
		return GoalEvidence{}, err
	}
	merged, err := s.GoalMergedPRs(goalID)
	if err != nil {
		return GoalEvidence{}, err
	}
	reverted, err := s.GoalRevertedPRs(goalID)
	if err != nil {
		return GoalEvidence{}, err
	}
	ev.MergedPRs = len(merged)
	for _, p := range merged {
		if reverted[GoalPRKey(p.Repo, p.Number)] {
			ev.RevertedPRs++
		}
	}
	return ev, nil
}
