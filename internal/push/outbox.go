package push

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"
)

const (
	// OutboxStatusPending marks a notification awaiting delivery.
	OutboxStatusPending = "pending"
	// OutboxStatusSent marks a notification that has been delivered.
	OutboxStatusSent = "sent"
	// OutboxStatusFailed marks a notification that exhausted delivery retries.
	OutboxStatusFailed = "failed"

	maxOutboxAttempts = 5
)

// OutboxRow is one row in the push_outbox table.
type OutboxRow struct {
	ID        int64
	DedupeKey string
	Input     Input
	Attempts  int
}

// Outbox persists push notifications in SQLite (push_outbox) for restart-safe
// deduplication and crash-safe delivery (#1274, E5).
type Outbox struct {
	db *sql.DB
}

// NewOutbox returns an Outbox backed by db, or nil when db is nil.
func NewOutbox(db *sql.DB) *Outbox {
	if db == nil {
		return nil
	}
	return &Outbox{db: db}
}

// EnqueueTx inserts in into push_outbox inside tx using dedupeKey. It returns
// inserted=true only for the first caller with that dedupeKey; duplicates are
// ignored via ON CONFLICT(dedupe_key) DO NOTHING.
func (o *Outbox) EnqueueTx(ctx context.Context, tx *sql.Tx, dedupeKey string, in Input, now time.Time) (bool, error) {
	return enqueueOutbox(ctx, tx, dedupeKey, in, now)
}

// Enqueue inserts in into push_outbox using dedupeKey. It returns
// inserted=true only for the first caller with that dedupeKey.
func (o *Outbox) Enqueue(ctx context.Context, dedupeKey string, in Input, now time.Time) (bool, error) {
	return enqueueOutbox(ctx, o.db, dedupeKey, in, now)
}

type sqlExecer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

func enqueueOutbox(ctx context.Context, q sqlExecer, dedupeKey string, in Input, now time.Time) (bool, error) {
	if dedupeKey == "" {
		return false, fmt.Errorf("push: outbox dedupe key is empty")
	}
	raw, err := json.Marshal(in)
	if err != nil {
		return false, fmt.Errorf("push: marshal outbox input: %w", err)
	}
	res, err := q.ExecContext(ctx,
		`INSERT INTO push_outbox (dedupe_key, payload, status, created_at)
		 VALUES (?, ?, ?, ?)
		 ON CONFLICT(dedupe_key) DO NOTHING`,
		dedupeKey, string(raw), OutboxStatusPending, now.UTC(),
	)
	if err != nil {
		return false, fmt.Errorf("push: enqueue outbox: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("push: enqueue outbox rows affected: %w", err)
	}
	return n == 1, nil
}

// ListPending returns up to limit pending rows ordered oldest first.
func (o *Outbox) ListPending(ctx context.Context, limit int) ([]OutboxRow, error) {
	if limit <= 0 {
		limit = 50
	}
	rows, err := o.db.QueryContext(ctx,
		`SELECT id, dedupe_key, payload, attempts
		 FROM push_outbox
		 WHERE status = ?
		 ORDER BY id
		 LIMIT ?`,
		OutboxStatusPending, limit,
	)
	if err != nil {
		return nil, fmt.Errorf("push: list pending outbox: %w", err)
	}
	defer rows.Close()
	var out []OutboxRow
	for rows.Next() {
		var r OutboxRow
		var payload string
		if err := rows.Scan(&r.ID, &r.DedupeKey, &payload, &r.Attempts); err != nil {
			return nil, fmt.Errorf("push: scan outbox: %w", err)
		}
		if err := json.Unmarshal([]byte(payload), &r.Input); err != nil {
			return nil, fmt.Errorf("push: unmarshal outbox %d: %w", r.ID, err)
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// MarkSent transitions dedupeKey to sent.
func (o *Outbox) MarkSent(ctx context.Context, dedupeKey string, now time.Time) error {
	_, err := o.db.ExecContext(ctx,
		`UPDATE push_outbox SET status = ?, attempts = attempts + 1, sent_at = ?, last_error = '' WHERE dedupe_key = ?`,
		OutboxStatusSent, now.UTC(), dedupeKey,
	)
	if err != nil {
		return fmt.Errorf("push: mark outbox sent: %w", err)
	}
	return nil
}

// MarkFailed records a delivery error. Once attempts reaches maxOutboxAttempts,
// the row transitions to failed so a permanently broken delivery stops retrying.
func (o *Outbox) MarkFailed(ctx context.Context, dedupeKey, errMsg string) error {
	_, err := o.db.ExecContext(ctx,
		`UPDATE push_outbox
		 SET attempts = attempts + 1,
		     last_error = ?,
		     status = CASE WHEN attempts + 1 >= ? THEN ? ELSE status END
		 WHERE dedupe_key = ?`,
		errMsg, maxOutboxAttempts, OutboxStatusFailed, dedupeKey,
	)
	if err != nil {
		return fmt.Errorf("push: mark outbox failed: %w", err)
	}
	return nil
}
