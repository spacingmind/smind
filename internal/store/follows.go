package store

import (
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// Follow states (follows.state, #1246).
const (
	FollowActive     = "active"     // waiting for the target's run to finish
	FollowPending    = "pending"    // the run finished but the target still has queued work or busy children
	FollowSettled    = "settled"    // the dispatch was noticed
	FollowSuperseded = "superseded" // a newer send replaced this dispatch; its notices are stale
	FollowCancelled  = "cancelled"  // a task was archived or task_unfollow ran
)

// Follow origins (follows.origin).
const (
	FollowOriginParent   = "parent"
	FollowOriginSend     = "send"
	FollowOriginGrant    = "grant"
	FollowOriginExplicit = "explicit"
	FollowOriginHuman    = "human"
)

// Notice states (follow_notices.state).
const (
	NoticeQueued  = "queued"
	NoticeDropped = "dropped" // nobody to tell (follower gone, notices off)
	NoticeStale   = "stale"   // belongs to a superseded dispatch
)

// Follow is one follows row. FollowerChatID 0 means "the follower task's live
// chat"; DispatchRunID "" and DispatchItemID 0 mean a standing follow (every run
// of the target).
type Follow struct {
	ID             int64
	FollowerTaskID int64
	FollowerChatID int64
	TargetTaskID   int64
	DispatchRunID  string
	DispatchItemID int64
	Origin         string
	Kinds          string
	State          string
	FollowUntil    *time.Time
	PendingSince   *time.Time
	Since          time.Time
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

// Standing reports whether f follows every run of its target.
func (f Follow) Standing() bool { return f.DispatchRunID == "" && f.DispatchItemID == 0 }

const followColumns = "id, follower_task_id, follower_chat_id, target_task_id, dispatch_run_id, dispatch_item_id, origin, kinds, state, follow_until, pending_since, since, created_at, updated_at"

func scanFollow(row rowScanner) (Follow, error) {
	var f Follow
	var until, pending sql.NullTime
	if err := row.Scan(&f.ID, &f.FollowerTaskID, &f.FollowerChatID, &f.TargetTaskID, &f.DispatchRunID, &f.DispatchItemID,
		&f.Origin, &f.Kinds, &f.State, &until, &pending, &f.Since, &f.CreatedAt, &f.UpdatedAt); err != nil {
		return Follow{}, err
	}
	if until.Valid {
		t := until.Time
		f.FollowUntil = &t
	}
	if pending.Valid {
		t := pending.Time
		f.PendingSince = &t
	}
	return f, nil
}

// createStandingFollowTx inserts the standing parent follow of a new child task.
func createStandingFollowTx(tx *sql.Tx, parentTaskID, childTaskID int64, now time.Time) error {
	_, err := tx.Exec(`INSERT INTO follows (follower_task_id, follower_chat_id, target_task_id, origin, kinds, state, since, created_at, updated_at)
		VALUES (?, 0, ?, ?, 'run', ?, ?, ?, ?)`,
		parentTaskID, childTaskID, FollowOriginParent, FollowActive, now, now, now)
	if err != nil {
		return fmt.Errorf("create standing follow: %w", err)
	}
	return nil
}

// createSendFollowTx records that followerChatID's task follows the run runID
// of targetTaskID, in the transaction that inserts the run. An older active
// per-send follow of the same follower on the same target is superseded. A
// follower that is the target's parent already has the standing follow, so the
// send adds none. The origin is "grant" when an active chat send grant of the
// follower covers targetChatID, else "send". A follower chat that is missing or
// archived creates nothing.
func createSendFollowTx(tx *sql.Tx, followerChatID, targetTaskID, targetChatID int64, runID string, now time.Time) error {
	var followerTask int64
	var archived sql.NullTime
	if err := tx.QueryRow(`SELECT task_id, archived_at FROM chats WHERE id = ?`, followerChatID).Scan(&followerTask, &archived); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		return err
	}
	if archived.Valid || followerTask == targetTaskID {
		return nil
	}
	var parent sql.NullInt64
	if err := tx.QueryRow(`SELECT parent_task_id FROM tasks WHERE id = ?`, targetTaskID).Scan(&parent); err != nil {
		return err
	}
	if parent.Valid && parent.Int64 == followerTask {
		return nil
	}
	origin := FollowOriginSend
	var one int
	if err := tx.QueryRow(`SELECT 1 FROM chat_send_grants WHERE supervisor_task_id = ? AND target_chat_id = ? AND revoked_at IS NULL LIMIT 1`,
		followerTask, targetChatID).Scan(&one); err == nil {
		origin = FollowOriginGrant
	} else if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if _, err := tx.Exec(`UPDATE follows SET state = ?, updated_at = ?
		WHERE follower_task_id = ? AND target_task_id = ? AND dispatch_run_id != '' AND state IN (?, ?)`,
		FollowSuperseded, now, followerTask, targetTaskID, FollowActive, FollowPending); err != nil {
		return err
	}
	_, err := tx.Exec(`INSERT INTO follows (follower_task_id, follower_chat_id, target_task_id, dispatch_run_id, origin, kinds, state, since, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, 'run', ?, ?, ?, ?)`,
		followerTask, followerChatID, targetTaskID, runID, origin, FollowActive, now, now, now)
	if err != nil {
		return fmt.Errorf("create send follow: %w", err)
	}
	return nil
}

// cancelFollowsForTaskTx cancels every live follow whose follower or target is
// taskID (archiving either side ends the follow).
func cancelFollowsForTaskTx(tx *sql.Tx, taskID int64, now time.Time) error {
	_, err := tx.Exec(`UPDATE follows SET state = ?, updated_at = ?
		WHERE (follower_task_id = ? OR target_task_id = ?) AND state IN (?, ?, ?)`,
		FollowCancelled, now, taskID, taskID, FollowActive, FollowPending, FollowSuperseded)
	return err
}

// CancelFollow cancels follow id (task_unfollow). It reports whether a live
// follow was cancelled.
func (s *Store) CancelFollow(id int64) (bool, error) {
	res, err := s.db.Exec(`UPDATE follows SET state = ?, updated_at = ? WHERE id = ? AND state IN (?, ?, ?)`,
		FollowCancelled, time.Now().UTC(), id, FollowActive, FollowPending, FollowSuperseded)
	if err != nil {
		return false, fmt.Errorf("cancel follow %d: %w", id, err)
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

// CancelFollowsOf cancels every live follow of followerTaskID on targetTaskID
// and returns how many it cancelled.
func (s *Store) CancelFollowsOf(followerTaskID, targetTaskID int64) (int64, error) {
	res, err := s.db.Exec(`UPDATE follows SET state = ?, updated_at = ?
		WHERE follower_task_id = ? AND target_task_id = ? AND state IN (?, ?, ?)`,
		FollowCancelled, time.Now().UTC(), followerTaskID, targetTaskID, FollowActive, FollowPending, FollowSuperseded)
	if err != nil {
		return 0, fmt.Errorf("cancel follows: %w", err)
	}
	return res.RowsAffected()
}

// ListFollowsForTarget returns the live follows (active, pending, superseded)
// of targetTaskID, oldest first.
func (s *Store) ListFollowsForTarget(targetTaskID int64) ([]Follow, error) {
	return s.listFollows(`SELECT `+followColumns+` FROM follows WHERE target_task_id = ? AND state IN (?, ?, ?) ORDER BY id`,
		targetTaskID, FollowActive, FollowPending, FollowSuperseded)
}

// ListFollowsOfFollower returns every follow row of followerTaskID, newest first.
func (s *Store) ListFollowsOfFollower(followerTaskID int64) ([]Follow, error) {
	return s.listFollows(`SELECT `+followColumns+` FROM follows WHERE follower_task_id = ? ORDER BY id DESC`, followerTaskID)
}

// ListFollowTargetsWithWork returns the distinct target task ids of live
// follows that have a finished run not yet noticed: the startup and resync sweep.
func (s *Store) ListFollowTargetsWithWork() ([]int64, error) {
	rows, err := s.db.Query(`SELECT DISTINCT f.target_task_id FROM follows f
		JOIN runs r ON r.task_id = f.target_task_id AND r.status != 'running' AND r.started_at >= f.since
		  AND (r.status = 'interrupted' OR EXISTS (SELECT 1 FROM events ev WHERE ev.kind = 'run.settled' AND ev.run_id = r.id))
		WHERE f.state IN (?, ?, ?)
		  AND NOT EXISTS (SELECT 1 FROM follow_notices n WHERE n.notice_id = 'f' || f.follower_task_id || ':' || r.id)
		ORDER BY f.target_task_id`, FollowActive, FollowPending, FollowSuperseded)
	if err != nil {
		return nil, fmt.Errorf("list follow targets with work: %w", err)
	}
	defer rows.Close()
	var out []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

func (s *Store) listFollows(q string, args ...any) ([]Follow, error) {
	rows, err := s.db.Query(q, args...)
	if err != nil {
		return nil, fmt.Errorf("list follows: %w", err)
	}
	defer rows.Close()
	var out []Follow
	for rows.Next() {
		f, err := scanFollow(rows)
		if err != nil {
			return nil, fmt.Errorf("scan follow: %w", err)
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

// FollowNoticeID is the unique id of the notice that tells followerTaskID about
// runID: one per (follower, run), whatever the follows that matched it.
func FollowNoticeID(followerTaskID int64, runID string) string {
	return fmt.Sprintf("f%d:%s", followerTaskID, runID)
}

// StallNoticeID is the unique id of the notice that tells followerTaskID about
// one stall episode of targetTaskID: a new episode (a new Since after progress)
// is a new notice, a repeated tick of the same episode is not.
func StallNoticeID(followerTaskID, targetTaskID int64, since time.Time) string {
	return fmt.Sprintf("s%d:%d:%d", followerTaskID, targetTaskID, since.UTC().Unix())
}

// UnnoticedRunsForFollow returns the finished runs of f's target that f covers
// and whose notice does not exist yet, oldest first. A standing follow covers
// every run started at or after its cutoff; a per-send follow only its dispatch
// (the run id, or the run that delivered its queue item). A run counts once its
// run.settled event exists (finish applied the retry policy and recorded it), so
// a consumer woken by an unrelated event never judges a half-finished run; a
// restart-interrupted run has none and counts at once. Runs that opted out
// of notices (no_follow_notify) are left out.
func (s *Store) UnnoticedRunsForFollow(f Follow) ([]Run, error) {
	q := `SELECT ` + runColumns + ` FROM runs
		WHERE task_id = ? AND status != 'running' AND started_at >= ? AND no_follow_notify = 0
		  AND (status = 'interrupted' OR EXISTS (SELECT 1 FROM events ev WHERE ev.kind = 'run.settled' AND ev.run_id = runs.id))
		  AND NOT EXISTS (SELECT 1 FROM follow_notices n WHERE n.notice_id = 'f' || ? || ':' || runs.id)`
	args := []any{f.TargetTaskID, f.Since, f.FollowerTaskID}
	if !f.Standing() {
		q += ` AND (id = ? OR (queue_item_id != 0 AND queue_item_id = ?))`
		args = append(args, f.DispatchRunID, f.DispatchItemID)
	}
	q += ` ORDER BY started_at, id`
	rows, err := s.db.Query(q, args...)
	if err != nil {
		return nil, fmt.Errorf("unnoticed runs for follow %d: %w", f.ID, err)
	}
	defer rows.Close()
	var out []Run
	for rows.Next() {
		r, err := scanRun(rows)
		if err != nil {
			return nil, fmt.Errorf("scan run: %w", err)
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// ClaimFollowNoticesTx records one notice per runID in tx with the given state
// and returns how many were new. A replay (same follower, same run) is a no-op.
func ClaimFollowNoticesTx(tx *sql.Tx, followID int64, noticeIDs, runIDs []string, state string, now time.Time) (int, error) {
	claimed := 0
	for i, id := range noticeIDs {
		res, err := tx.Exec(`INSERT OR IGNORE INTO follow_notices (notice_id, follow_id, run_id, state, created_at) VALUES (?, ?, ?, ?, ?)`,
			id, followID, runIDs[i], state, now.UTC())
		if err != nil {
			return 0, fmt.Errorf("claim notice %q: %w", id, err)
		}
		n, _ := res.RowsAffected()
		claimed += int(n)
	}
	return claimed, nil
}

// SetFollowState moves follow id to state. PENDING keeps the time it first
// went pending; every other state clears it.
func (s *Store) SetFollowState(id int64, state string, now time.Time) error {
	var err error
	if state == FollowPending {
		_, err = s.db.Exec(`UPDATE follows SET state = ?, pending_since = COALESCE(pending_since, ?), updated_at = ? WHERE id = ? AND state IN (?, ?)`,
			state, now.UTC(), now.UTC(), id, FollowActive, FollowPending)
	} else {
		_, err = s.db.Exec(`UPDATE follows SET state = ?, pending_since = NULL, updated_at = ? WHERE id = ? AND state IN (?, ?, ?)`,
			state, now.UTC(), id, FollowActive, FollowPending, FollowSuperseded)
	}
	if err != nil {
		return fmt.Errorf("set follow %d state: %w", id, err)
	}
	return nil
}

// ClaimFollowNotices records notices (in one transaction) with the given state;
// it is the drop and stale path, the queued path claims inside EnqueueChildEvent.
func (s *Store) ClaimFollowNotices(followID int64, noticeIDs, runIDs []string, state string, now time.Time) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := ClaimFollowNoticesTx(tx, followID, noticeIDs, runIDs, state, now); err != nil {
		return err
	}
	return tx.Commit()
}

// TaskHasLiveFollower reports whether any live follow targets taskID.
func (s *Store) TaskHasLiveFollower(taskID int64) (bool, error) {
	var one int
	err := s.db.QueryRow(`SELECT 1 FROM follows WHERE target_task_id = ? AND state IN (?, ?) LIMIT 1`, taskID, FollowActive, FollowPending).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return err == nil, err
}

// RootHandoffSignal is the latest unreviewed signal handoff (blocked,
// dependency_request, reopen_request) of a root task nobody follows.
type RootHandoffSignal struct {
	RunID       string
	TaskID      int64
	Outcome     string
	Summary     string
	SubmittedAt time.Time
}

// ListRootHandoffSignals returns the signal handoffs a root task's Human would
// otherwise never hear about: the task has no parent, is not archived, no live
// follow targets it, and its latest handoff is a signal nobody reviewed (#1246).
func (s *Store) ListRootHandoffSignals() ([]RootHandoffSignal, error) {
	rows, err := s.db.Query(`SELECT h.run_id, h.task_id, h.outcome, h.summary, h.submitted_at
		FROM run_handoffs h JOIN tasks t ON t.id = h.task_id
		WHERE t.parent_task_id IS NULL AND t.archived_at IS NULL AND t.kind != 'system'
		  AND h.outcome IN (?, ?, ?) AND h.review_outcome = ''
		  AND h.submitted_at = (SELECT MAX(h2.submitted_at) FROM run_handoffs h2 WHERE h2.task_id = h.task_id)
		  AND NOT EXISTS (SELECT 1 FROM follows f WHERE f.target_task_id = t.id AND f.state IN (?, ?))
		ORDER BY h.submitted_at`,
		HandoffBlocked, HandoffDependencyRequest, HandoffReopenRequest, FollowActive, FollowPending)
	if err != nil {
		return nil, fmt.Errorf("list root handoff signals: %w", err)
	}
	defer rows.Close()
	var out []RootHandoffSignal
	for rows.Next() {
		var r RootHandoffSignal
		if err := rows.Scan(&r.RunID, &r.TaskID, &r.Outcome, &r.Summary, &r.SubmittedAt); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}
