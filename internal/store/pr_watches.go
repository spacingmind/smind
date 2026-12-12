package store

import (
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// MaxActivePRWatches is the daemon-wide ceiling on active PR watches (ADR-0066
// as decided in #1385): watch creation can never become a budget drain.
const MaxActivePRWatches = 20

// PR watch statuses (pr_watches.status).
const (
	PRWatchActive    = "active"
	PRWatchCompleted = "completed" // the PR merged or closed
	PRWatchEnded     = "ended"     // unwatched, or the task was archived
)

// ErrPRWatchCap is returned when MaxActivePRWatches watches are already active.
var ErrPRWatchCap = errors.New("too many active PR watches")

// PRWatch is one persisted declared interest in a task's PR (#1385).
type PRWatch struct {
	ID          int64
	TaskID      int64
	WorkspaceID int64
	Repo        string
	PRNumber    int
	// CreatedBy is "human", "relay:<device>", "run:<runID>" or "auto".
	CreatedBy string
	Status    string
	// Observed is the last PR snapshot (JSON); AckedEventID is the newest
	// event the Human resolved (the inbox derives what lies beyond it).
	Observed            string
	AckedEventID        int64
	PollMinutes         int
	NextAllowedAt       *time.Time
	LastPolledAt        *time.Time
	ConsecutiveFailures int
	LastErrorCode       string
	CreatedAt           time.Time
	UpdatedAt           time.Time
}

// PRWatchEvent is one mapped change of a watched PR. It carries ids and enums
// and a capped JSON payload of scalars: never a review body or a log line.
type PRWatchEvent struct {
	ID          int64
	WatchID     int64
	Fingerprint string
	Event       string
	HeadSha     string
	Payload     string
	CreatedAt   time.Time
}

const prWatchCols = `id, task_id, workspace_id, repo, pr_number, created_by, status, observed, acked_event_id,
	poll_minutes, next_allowed_at, last_polled_at, consecutive_failures, last_error_code, created_at, updated_at`

func scanPRWatch(row rowScanner) (PRWatch, error) {
	var w PRWatch
	var next, polled sql.NullTime
	err := row.Scan(&w.ID, &w.TaskID, &w.WorkspaceID, &w.Repo, &w.PRNumber, &w.CreatedBy, &w.Status, &w.Observed, &w.AckedEventID,
		&w.PollMinutes, &next, &polled, &w.ConsecutiveFailures, &w.LastErrorCode, &w.CreatedAt, &w.UpdatedAt)
	if next.Valid {
		t := next.Time
		w.NextAllowedAt = &t
	}
	if polled.Valid {
		t := polled.Time
		w.LastPolledAt = &t
	}
	return w, err
}

// CreatePRWatch records an active watch for taskID's PR. An active watch for
// the task already existing returns it unchanged (created false). The 20-watch
// cap is checked in the same transaction.
func (s *Store) CreatePRWatch(w PRWatch, now time.Time) (PRWatch, bool, error) {
	now = now.UTC()
	tx, err := s.db.Begin()
	if err != nil {
		return PRWatch{}, false, err
	}
	defer func() { _ = tx.Rollback() }()
	row := tx.QueryRow(`SELECT `+prWatchCols+` FROM pr_watches WHERE task_id = ? AND status = 'active'`, w.TaskID)
	if ex, err := scanPRWatch(row); err == nil {
		return ex, false, nil
	} else if !errors.Is(err, sql.ErrNoRows) {
		return PRWatch{}, false, err
	}
	var n int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM pr_watches WHERE status = 'active'`).Scan(&n); err != nil {
		return PRWatch{}, false, err
	}
	if n >= MaxActivePRWatches {
		return PRWatch{}, false, ErrPRWatchCap
	}
	res, err := tx.Exec(`INSERT INTO pr_watches (task_id, workspace_id, repo, pr_number, created_by, status, poll_minutes, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, 'active', ?, ?, ?)`, w.TaskID, w.WorkspaceID, w.Repo, w.PRNumber, w.CreatedBy, w.PollMinutes, now, now)
	if err != nil {
		return PRWatch{}, false, fmt.Errorf("create pr watch: %w", err)
	}
	id, _ := res.LastInsertId()
	if err := tx.Commit(); err != nil {
		return PRWatch{}, false, err
	}
	out, err := s.GetPRWatch(id)
	return out, true, err
}

// GetPRWatch returns one watch by id.
func (s *Store) GetPRWatch(id int64) (PRWatch, error) {
	return scanPRWatch(s.db.QueryRow(`SELECT `+prWatchCols+` FROM pr_watches WHERE id = ?`, id))
}

// ActivePRWatchForTask returns the task's active watch; sql.ErrNoRows when none.
func (s *Store) ActivePRWatchForTask(taskID int64) (PRWatch, error) {
	return scanPRWatch(s.db.QueryRow(`SELECT `+prWatchCols+` FROM pr_watches WHERE task_id = ? AND status = 'active'`, taskID))
}

// LatestPRWatchForTask returns the task's newest watch of any status.
func (s *Store) LatestPRWatchForTask(taskID int64) (PRWatch, error) {
	return scanPRWatch(s.db.QueryRow(`SELECT `+prWatchCols+` FROM pr_watches WHERE task_id = ? ORDER BY id DESC LIMIT 1`, taskID))
}

// ListPRWatches lists watches, oldest first. activeOnly keeps status active.
func (s *Store) ListPRWatches(activeOnly bool) ([]PRWatch, error) {
	q := `SELECT ` + prWatchCols + ` FROM pr_watches`
	if activeOnly {
		q += ` WHERE status = 'active'`
	}
	rows, err := s.db.Query(q + ` ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []PRWatch
	for rows.Next() {
		w, err := scanPRWatch(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, w)
	}
	return out, rows.Err()
}

// EndPRWatch moves an active watch of taskID to status (completed or ended).
// It reports whether a watch changed.
func (s *Store) EndPRWatch(taskID int64, status string, now time.Time) (bool, error) {
	res, err := s.db.Exec(`UPDATE pr_watches SET status = ?, updated_at = ? WHERE task_id = ? AND status = 'active'`, status, now.UTC(), taskID)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

// SetPRWatchPoll records one poll's outcome: the snapshot (when non-empty),
// the next allowed time and the failure state. It persists across restarts so
// a restart never bursts.
func (s *Store) SetPRWatchPoll(id int64, observed string, next *time.Time, failures int, code string, now time.Time) error {
	now = now.UTC()
	var nx any
	if next != nil {
		nx = next.UTC()
	}
	_, err := s.db.Exec(`UPDATE pr_watches SET observed = CASE WHEN ? = '' THEN observed ELSE ? END,
		next_allowed_at = ?, consecutive_failures = ?, last_error_code = ?, last_polled_at = ?, updated_at = ? WHERE id = ?`,
		observed, observed, nx, failures, code, now, now, id)
	return err
}

// AckPRWatch advances the watch's acknowledged cursor to eventID (never back).
func (s *Store) AckPRWatch(id, eventID int64, now time.Time) error {
	_, err := s.db.Exec(`UPDATE pr_watches SET acked_event_id = MAX(acked_event_id, ?), updated_at = ? WHERE id = ?`, eventID, now.UTC(), id)
	return err
}

// HasPRWatchEvent reports whether watchID already has an event with fingerprint.
func (s *Store) HasPRWatchEvent(watchID int64, fingerprint string) (bool, error) {
	var n int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM pr_watch_events WHERE watch_id = ? AND fingerprint = ?`,
		watchID, fingerprint).Scan(&n); err != nil {
		return false, err
	}
	return n > 0, nil
}

// InsertPRWatchEvent records ev unless the watch already holds its
// fingerprint; fresh reports whether a row was inserted.
func (s *Store) InsertPRWatchEvent(ev PRWatchEvent, now time.Time) (PRWatchEvent, bool, error) {
	res, err := s.db.Exec(`INSERT OR IGNORE INTO pr_watch_events (watch_id, fingerprint, event, head_sha, payload, created_at)
		VALUES (?, ?, ?, ?, ?, ?)`, ev.WatchID, ev.Fingerprint, ev.Event, ev.HeadSha, ev.Payload, now.UTC())
	if err != nil {
		return PRWatchEvent{}, false, err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return PRWatchEvent{}, false, nil
	}
	ev.ID, _ = res.LastInsertId()
	ev.CreatedAt = now.UTC()
	return ev, true, nil
}

// ListPRWatchEvents returns the watch's events with id > afterID, oldest first.
func (s *Store) ListPRWatchEvents(watchID, afterID int64) ([]PRWatchEvent, error) {
	rows, err := s.db.Query(`SELECT id, watch_id, fingerprint, event, head_sha, payload, created_at FROM pr_watch_events
		WHERE watch_id = ? AND id > ? ORDER BY id`, watchID, afterID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []PRWatchEvent
	for rows.Next() {
		var e PRWatchEvent
		if err := rows.Scan(&e.ID, &e.WatchID, &e.Fingerprint, &e.Event, &e.HeadSha, &e.Payload, &e.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// PRWatchRerun records a consumed automatic re-run allowance for an
// infrastructure failure (#1421), including failed or interrupted dispatches.
type PRWatchRerun struct {
	ID        int64
	WatchID   int64
	Repo      string
	PRNumber  int
	HeadSha   string
	RunID     int64
	Reason    string
	CreatedAt time.Time
}

// RecordPRWatchRerun inserts a durable re-run record for cap enforcement.
func (s *Store) RecordPRWatchRerun(r PRWatchRerun, now time.Time) (int64, error) {
	res, err := s.db.Exec(`INSERT INTO pr_watch_reruns (watch_id, repo, pr_number, head_sha, run_id, reason, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)`, r.WatchID, r.Repo, r.PRNumber, r.HeadSha, r.RunID, r.Reason, now.UTC())
	if err != nil {
		return 0, fmt.Errorf("record pr watch rerun: %w", err)
	}
	id, _ := res.LastInsertId()
	return id, nil
}

// SetPRWatchRerunResult records the dispatch outcome without releasing its cap.
func (s *Store) SetPRWatchRerunResult(id int64, reason string) error {
	_, err := s.db.Exec(`UPDATE pr_watch_reruns SET reason = ? WHERE id = ?`, reason, id)
	if err != nil {
		return fmt.Errorf("record pr watch rerun result: %w", err)
	}
	return nil
}

// CountPRWatchReruns returns how many automatic infra re-runs have been
// claimed for (repo, prNumber, headSha) and for (repo, prNumber) overall.
func (s *Store) CountPRWatchReruns(repo string, prNumber int, headSha string) (headCount, prCount int, err error) {
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM pr_watch_reruns WHERE repo = ? AND pr_number = ? AND head_sha = ?`,
		repo, prNumber, headSha).Scan(&headCount); err != nil {
		return 0, 0, fmt.Errorf("count pr watch reruns for head: %w", err)
	}
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM pr_watch_reruns WHERE repo = ? AND pr_number = ?`,
		repo, prNumber).Scan(&prCount); err != nil {
		return 0, 0, fmt.Errorf("count pr watch reruns for pr: %w", err)
	}
	return headCount, prCount, nil
}
