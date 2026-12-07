package store

import (
	"database/sql"
	"fmt"
	"time"
)

// StallRow is one live task's OWN facts for the stalled-tree detector
// (internal/stall); the detector aggregates them over subtrees itself. Since
// E6 (#1275) it carries no run activity: the detector's only activity source
// is the progress consumer's liveness; this row supplies structure, queue
// holds and the seat's stuck-after.
type StallRow struct {
	TaskID    int64
	ParentID  *int64
	Title     string
	CreatedAt time.Time

	// HasQueued is true when a chat-queue item is still 'queued'; QueuedHold is
	// the max not_before over those items (nil = none held).
	HasQueued  bool
	QueuedHold *time.Time

	// HasRun and the Latest* fields describe the latest run by started_at.
	HasRun               bool
	LatestStatus         string
	LatestStopReason     string
	LatestFailureKind    string
	LatestFailureResetAt *time.Time
	// ProfileOnRateLimit, ProfileOrchestration, ProfileName and
	// ProfileStuckAfter come from the latest run's profile (LEFT JOIN: "" /
	// false / nil when it has none or was deleted).
	ProfileOnRateLimit   string
	ProfileOrchestration bool
	ProfileName          string
	ProfileStuckAfter    *int64

	// AncestorArchived is true when any ancestor of the task is archived: a
	// live seat under an archived root belongs to a closed tree and never alerts.
	AncestorArchived bool

	// StallAlertedSince is the stalledSince of the last alerted episode.
	StallAlertedSince *time.Time
}

// StallSnapshot reads every live (not archived, kind='task') task's own
// stall facts in a fixed number of queries (4), never one per task.
func (s *Store) StallSnapshot() ([]StallRow, error) {
	rows, err := s.db.Query(
		`SELECT id, parent_task_id, title, created_at, stall_alerted_since
		 FROM tasks WHERE archived_at IS NULL AND kind = 'task' ORDER BY id`)
	if err != nil {
		return nil, fmt.Errorf("stall snapshot: tasks: %w", err)
	}
	defer rows.Close()
	var out []StallRow
	byID := make(map[int64]int)
	for rows.Next() {
		var (
			r       StallRow
			parent  sql.NullInt64
			alerted sql.NullTime
		)
		if err := rows.Scan(&r.TaskID, &parent, &r.Title, &r.CreatedAt, &alerted); err != nil {
			return nil, fmt.Errorf("stall snapshot: scan task: %w", err)
		}
		if parent.Valid {
			p := parent.Int64
			r.ParentID = &p
		}
		if alerted.Valid {
			t := alerted.Time
			r.StallAlertedSince = &t
		}
		byID[r.TaskID] = len(out)
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("stall snapshot: tasks: %w", err)
	}

	if err := s.markArchivedAncestors(out); err != nil {
		return nil, err
	}

	// Runs, oldest first so the last row seen per task is its latest run.
	// No started/finished time is read: activity comes from the progress
	// consumer (E6), never from polling run rows.
	runRows, err := s.db.Query(
		`SELECT r.task_id, r.status, r.stop_reason,
		        r.failure_kind, r.failure_reset_at,
		        COALESCE(p.on_rate_limit, ''), COALESCE(p.orchestration_tools, 0),
		        COALESCE(p.name, ''), p.stuck_after_minutes
		 FROM runs r
		 JOIN tasks t ON t.id = r.task_id AND t.archived_at IS NULL AND t.kind = 'task'
		 LEFT JOIN agent_profiles p ON p.id = r.profile_id
		 ORDER BY r.task_id, r.started_at, r.id`)
	if err != nil {
		return nil, fmt.Errorf("stall snapshot: runs: %w", err)
	}
	defer runRows.Close()
	for runRows.Next() {
		var (
			taskID             int64
			status, stopReason string
			failureKind        string
			resetAt            sql.NullTime
			onRateLimit        string
			orch               int64
			profileName        string
			stuckAfter         sql.NullInt64
		)
		if err := runRows.Scan(&taskID, &status, &stopReason, &failureKind, &resetAt, &onRateLimit, &orch, &profileName, &stuckAfter); err != nil {
			return nil, fmt.Errorf("stall snapshot: scan run: %w", err)
		}
		i, ok := byID[taskID]
		if !ok {
			continue
		}
		r := &out[i]
		r.HasRun = true
		r.LatestStatus, r.LatestStopReason, r.LatestFailureKind = status, stopReason, failureKind
		r.LatestFailureResetAt = nil
		if resetAt.Valid {
			t := resetAt.Time
			r.LatestFailureResetAt = &t
		}
		r.ProfileOnRateLimit, r.ProfileOrchestration = onRateLimit, orch != 0
		r.ProfileName = profileName
		r.ProfileStuckAfter = nil
		if stuckAfter.Valid {
			v := stuckAfter.Int64
			r.ProfileStuckAfter = &v
		}
	}
	if err := runRows.Err(); err != nil {
		return nil, fmt.Errorf("stall snapshot: runs: %w", err)
	}

	qRows, err := s.db.Query(
		`SELECT c.task_id, q.status, q.not_before
		 FROM chat_queue q
		 JOIN chats c ON c.id = q.chat_id
		 JOIN tasks t ON t.id = c.task_id AND t.archived_at IS NULL AND t.kind = 'task'`)
	if err != nil {
		return nil, fmt.Errorf("stall snapshot: queue: %w", err)
	}
	defer qRows.Close()
	for qRows.Next() {
		var (
			taskID    int64
			status    string
			notBefore sql.NullTime
		)
		if err := qRows.Scan(&taskID, &status, &notBefore); err != nil {
			return nil, fmt.Errorf("stall snapshot: scan queue: %w", err)
		}
		i, ok := byID[taskID]
		if !ok {
			continue
		}
		r := &out[i]
		if status == ChatQueueStatusQueued {
			r.HasQueued = true
			if notBefore.Valid && (r.QueuedHold == nil || notBefore.Time.After(*r.QueuedHold)) {
				t := notBefore.Time
				r.QueuedHold = &t
			}
		}
	}
	if err := qRows.Err(); err != nil {
		return nil, fmt.Errorf("stall snapshot: queue: %w", err)
	}
	return out, nil
}

// MarkStallAlerted records that the stall episode of taskID that began at
// since (the subtree activity time) has been alerted.
func (s *Store) MarkStallAlerted(taskID int64, since time.Time) error {
	res, err := s.db.Exec(`UPDATE tasks SET stall_alerted_since = ? WHERE id = ?`, since.UTC(), taskID)
	if err != nil {
		return fmt.Errorf("mark stall alerted for task %d: %w", taskID, err)
	}
	if n, err := res.RowsAffected(); err == nil && n == 0 {
		return fmt.Errorf("mark stall alerted: task %d not found", taskID)
	}
	return nil
}

// markArchivedAncestors sets AncestorArchived on every row whose parent chain
// reaches an archived task (one query over all kind='task' parents).
func (s *Store) markArchivedAncestors(rows []StallRow) error {
	type node struct {
		parent   *int64
		archived bool
	}
	nodes := make(map[int64]node)
	q, err := s.db.Query(`SELECT id, parent_task_id, archived_at IS NOT NULL FROM tasks WHERE kind = 'task'`)
	if err != nil {
		return fmt.Errorf("stall snapshot: ancestors: %w", err)
	}
	defer q.Close()
	for q.Next() {
		var (
			id       int64
			parent   sql.NullInt64
			archived bool
		)
		if err := q.Scan(&id, &parent, &archived); err != nil {
			return fmt.Errorf("stall snapshot: scan ancestor: %w", err)
		}
		n := node{archived: archived}
		if parent.Valid {
			p := parent.Int64
			n.parent = &p
		}
		nodes[id] = n
	}
	if err := q.Err(); err != nil {
		return fmt.Errorf("stall snapshot: ancestors: %w", err)
	}
	for i := range rows {
		seen := map[int64]bool{rows[i].TaskID: true}
		for p := rows[i].ParentID; p != nil && !seen[*p]; {
			seen[*p] = true
			n, ok := nodes[*p]
			if !ok {
				break
			}
			if n.archived {
				rows[i].AncestorArchived = true
				break
			}
			p = n.parent
		}
	}
	return nil
}
