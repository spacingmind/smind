package events

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"sync"
	"time"
)

// ErrResyncRequired means a consumer's cursor fell below the retention floor:
// events it never saw were pruned. The dispatcher never skips them silently; the
// consumer must rebuild its state from the tables.
var ErrResyncRequired = errors.New("events: consumer cursor is below the retention floor, resync required")

// Consumer handles journal batches. Handle runs inside tx, the transaction that
// also advances the consumer's cursor: its database effect and the cursor commit
// together or not at all. A consumer whose effect is outside the database is
// at-least-once and must be idempotent on Event.ID.
type Consumer interface {
	Name() string
	Handle(ctx context.Context, tx *sql.Tx, batch []Event) error
}

// AfterCommitter is implemented by a consumer whose effect is outside the
// database and needs reads of its own (the live bus, E1). The dispatcher calls
// AfterCommit with the batch once the transaction that advanced the cursor has
// committed, so the consumer reads no state while the dispatcher holds the write
// lock, and a rolled-back batch is never acted on. A crash between the commit
// and AfterCommit skips the batch for that consumer, so it suits only
// live-only effects.
type AfterCommitter interface {
	AfterCommit(ctx context.Context, batch []Event)
}

// Processor is implemented by a consumer whose effect is more than one small
// write of its own: a notifier that reads the whole store (and a registry's
// locks) and enqueues through ordinary store methods. The dispatcher reads the
// batch and commits, so no write lock is held while Process runs, then advances
// the cursor in a second transaction once Process returned nil. Delivery is
// at-least-once (a crash between the two replays the batch): Process must be
// idempotent, the follow consumer is, through its unique notice ids.
type Processor interface {
	Name() string
	Process(ctx context.Context, batch []Event) error
}

// PostProcessor is implemented by a Processor whose effect needs work after its
// batch (and cursor) committed, such as waking a queue. AfterProcess runs once
// per processed batch, outside the transaction.
type PostProcessor interface {
	AfterProcess()
}

// Resyncer is implemented by a consumer that can rebuild after a gap. The
// dispatcher calls ResyncRequired(floor) and, when it returns nil, resumes the
// consumer at the floor. A consumer without it stays blocked: every dispatch
// returns ErrResyncRequired for it.
type Resyncer interface {
	ResyncRequired(ctx context.Context, cursor, floor int64) error
}

// Start says where a consumer new to the dispatcher begins.
type Start int

const (
	// FromLatest: only events appended after registration.
	FromLatest Start = iota
	// FromBeginning: everything still in the journal.
	FromBeginning
)

const (
	// BatchSize is the most events one transaction delivers to a consumer.
	BatchSize = 200
	// FallbackInterval is the timer that wakes the reader when no commit
	// signal arrives (a signal can be lost to a crash or a coalesced send).
	FallbackInterval = 5 * time.Second
	pruneInterval    = time.Hour
)

// Retention bounds the journal: events older than Days or beyond MaxRows (oldest
// first) are pruned. A zero field means the default (7 days, 50000 rows).
type Retention struct {
	Days    int
	MaxRows int
}

func (r Retention) days() int {
	if r.Days <= 0 {
		return 7
	}
	return r.Days
}

func (r Retention) maxRows() int {
	if r.MaxRows <= 0 {
		return 50000
	}
	return r.MaxRows
}

// Dispatcher reads the journal past each consumer's cursor. There is one reader
// goroutine (Run); Notify wakes it without blocking.
type Dispatcher struct {
	db        *sql.DB
	retention Retention
	signal    chan struct{}

	mu        sync.Mutex
	consumers []namedConsumer
}

// namedConsumer is a Consumer or a Processor.
type namedConsumer interface{ Name() string }

// NewDispatcher returns a dispatcher over db (the store's *sql.DB).
func NewDispatcher(db *sql.DB, r Retention) *Dispatcher {
	return &Dispatcher{db: db, retention: r, signal: make(chan struct{}, 1)}
}

// Notify is the commit signal: a non-blocking send on a channel of one, so any
// number of commits before the reader wakes coalesce into one wake-up.
func (d *Dispatcher) Notify() {
	select {
	case d.signal <- struct{}{}:
	default:
	}
}

// Register adds c. A consumer with no stored cursor starts at start; one with a
// stored cursor (a restart) resumes from it.
func (d *Dispatcher) Register(ctx context.Context, c namedConsumer, start Start) error {
	cursor := int64(0)
	if start == FromLatest {
		if err := d.db.QueryRowContext(ctx, `SELECT COALESCE((SELECT seq FROM sqlite_sequence WHERE name='events'), 0)`).Scan(&cursor); err != nil {
			return fmt.Errorf("events: register %s: %w", c.Name(), err)
		}
	}
	if _, err := d.db.ExecContext(ctx,
		`INSERT INTO event_consumers (name, cursor, updated_at) VALUES (?, ?, ?) ON CONFLICT(name) DO NOTHING`,
		c.Name(), cursor, time.Now().UTC()); err != nil {
		return fmt.Errorf("events: register %s: %w", c.Name(), err)
	}
	d.mu.Lock()
	d.consumers = append(d.consumers, c)
	d.mu.Unlock()
	return nil
}

// Floor returns the retention floor: the highest seq that is gone (0 when
// nothing was ever pruned). A consumer with cursor < Floor missed events.
func Floor(ctx context.Context, q interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}) (int64, error) {
	var minSeq sql.NullInt64
	var maxSeq int64
	if err := q.QueryRowContext(ctx, `SELECT MIN(seq) FROM events`).Scan(&minSeq); err != nil {
		return 0, err
	}
	if minSeq.Valid {
		return minSeq.Int64 - 1, nil
	}
	if err := q.QueryRowContext(ctx, `SELECT COALESCE((SELECT seq FROM sqlite_sequence WHERE name='events'), 0)`).Scan(&maxSeq); err != nil {
		return 0, err
	}
	return maxSeq, nil
}

// DispatchOnce delivers pending events to every consumer once and returns how
// many events were handled. A consumer below the floor yields ErrResyncRequired
// (joined with other consumers' errors); the others still run.
func (d *Dispatcher) DispatchOnce(ctx context.Context) (int, error) {
	d.mu.Lock()
	cs := append([]namedConsumer(nil), d.consumers...)
	d.mu.Unlock()
	total := 0
	var errs []error
	for _, c := range cs {
		for {
			n, err := d.deliver(ctx, c)
			total += n
			if err != nil {
				errs = append(errs, fmt.Errorf("%s: %w", c.Name(), err))
				break
			}
			if n < BatchSize {
				break
			}
		}
	}
	return total, errors.Join(errs...)
}

// deliver runs one batch for c in one transaction: read the cursor, check the
// floor, load events past it, run the effect, advance the cursor.
func (d *Dispatcher) deliver(ctx context.Context, nc namedConsumer) (int, error) {
	c, _ := nc.(Consumer)
	p, _ := nc.(Processor)
	name := nc.Name()
	tx, err := d.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()
	var cursor int64
	if err := tx.QueryRowContext(ctx, `SELECT cursor FROM event_consumers WHERE name = ?`, name).Scan(&cursor); err != nil {
		return 0, fmt.Errorf("read cursor: %w", err)
	}
	floor, err := Floor(ctx, tx)
	if err != nil {
		return 0, err
	}
	if cursor < floor {
		rs, ok := nc.(Resyncer)
		if !ok {
			return 0, ErrResyncRequired
		}
		if err := rs.ResyncRequired(ctx, cursor, floor); err != nil {
			return 0, fmt.Errorf("%w: %v", ErrResyncRequired, err)
		}
		cursor = floor
		if _, err := tx.ExecContext(ctx, `UPDATE event_consumers SET cursor = ?, updated_at = ? WHERE name = ?`, cursor, time.Now().UTC(), name); err != nil {
			return 0, err
		}
	}
	batch, err := readBatch(ctx, tx, cursor, BatchSize)
	if err != nil {
		return 0, err
	}
	if len(batch) == 0 {
		return 0, tx.Commit()
	}
	if p != nil {
		// Release the write lock before the effect runs; advance after it.
		if err := tx.Commit(); err != nil {
			return 0, err
		}
		if err := p.Process(ctx, batch); err != nil {
			return 0, fmt.Errorf("process: %w", err)
		}
		if _, err := d.db.ExecContext(ctx, `UPDATE event_consumers SET cursor = ?, updated_at = ? WHERE name = ? AND cursor < ?`,
			batch[len(batch)-1].Seq, time.Now().UTC(), name, batch[len(batch)-1].Seq); err != nil {
			return 0, err
		}
		if pc, ok := nc.(PostProcessor); ok {
			pc.AfterProcess()
		}
		return len(batch), nil
	}
	if err := c.Handle(ctx, tx, batch); err != nil {
		return 0, fmt.Errorf("handle: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `UPDATE event_consumers SET cursor = ?, updated_at = ? WHERE name = ?`,
		batch[len(batch)-1].Seq, time.Now().UTC(), name); err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	if ac, ok := c.(AfterCommitter); ok {
		ac.AfterCommit(ctx, batch)
	}
	return len(batch), nil
}

func readBatch(ctx context.Context, q interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}, after int64, limit int) ([]Event, error) {
	rows, err := q.QueryContext(ctx,
		`SELECT seq, id, kind, v, workspace_id, task_id, run_id, chat_id, correlation, causation, wake, payload, created_at
		 FROM events WHERE seq > ? ORDER BY seq LIMIT ?`, after, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Event
	for rows.Next() {
		var e Event
		var wake, payload string
		if err := rows.Scan(&e.Seq, &e.ID, &e.Kind, &e.V, &e.WorkspaceID, &e.TaskID, &e.RunID, &e.ChatID, &e.Correlation, &e.Causation, &wake, &payload, &e.CreatedAt); err != nil {
			return nil, err
		}
		e.Wake, e.Payload = Wake(wake), []byte(payload)
		out = append(out, e)
	}
	return out, rows.Err()
}

// Prune applies the retention policy once: rows older than the age bound, then
// the oldest rows beyond the row bound. It returns how many rows it deleted.
func (d *Dispatcher) Prune(ctx context.Context, now time.Time) (int64, error) {
	cutoff := now.UTC().AddDate(0, 0, -d.retention.days())
	res, err := d.db.ExecContext(ctx, `DELETE FROM events WHERE created_at < ?`, cutoff)
	if err != nil {
		return 0, fmt.Errorf("events: prune by age: %w", err)
	}
	n, _ := res.RowsAffected()
	res, err = d.db.ExecContext(ctx,
		`DELETE FROM events WHERE seq <= (SELECT seq FROM events ORDER BY seq DESC LIMIT 1 OFFSET ?)`, d.retention.maxRows())
	if err != nil {
		return n, fmt.Errorf("events: prune by count: %w", err)
	}
	m, _ := res.RowsAffected()
	return n + m, nil
}

// Run is the reader goroutine: it dispatches on each commit signal and on a 5 s
// fallback timer, and prunes at start and hourly. It returns when ctx ends.
func (d *Dispatcher) Run(ctx context.Context) {
	timer := time.NewTicker(FallbackInterval)
	defer timer.Stop()
	nextPrune := time.Time{}
	for {
		if now := time.Now(); !now.Before(nextPrune) {
			if _, err := d.Prune(ctx, now); err != nil && ctx.Err() == nil {
				log.Printf("events: %v", err)
			}
			nextPrune = now.Add(pruneInterval)
		}
		if _, err := d.DispatchOnce(ctx); err != nil && ctx.Err() == nil {
			log.Printf("events: dispatch: %v", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-d.signal:
		case <-timer.C:
		}
	}
}

// Head returns the highest seq ever appended (0 for an empty history); it
// survives pruning because it reads the AUTOINCREMENT counter.
func Head(ctx context.Context, q interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}) (int64, error) {
	var head int64
	err := q.QueryRowContext(ctx, `SELECT COALESCE((SELECT seq FROM sqlite_sequence WHERE name='events'), 0)`).Scan(&head)
	return head, err
}

// ReadRange returns the events with after < seq <= upTo in seq order, at most
// limit of them. It is the read side of client resume (E2): a reconnecting
// client asks what changed since the last seq it applied.
func ReadRange(ctx context.Context, q interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}, after, upTo int64, limit int) ([]Event, error) {
	rows, err := q.QueryContext(ctx,
		`SELECT seq, id, kind, v, workspace_id, task_id, run_id, chat_id, correlation, causation, wake, payload, created_at
		 FROM events WHERE seq > ? AND seq <= ? ORDER BY seq LIMIT ?`, after, upTo, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Event
	for rows.Next() {
		var e Event
		var wake, payload string
		if err := rows.Scan(&e.Seq, &e.ID, &e.Kind, &e.V, &e.WorkspaceID, &e.TaskID, &e.RunID, &e.ChatID, &e.Correlation, &e.Causation, &wake, &payload, &e.CreatedAt); err != nil {
			return nil, err
		}
		e.Wake, e.Payload = Wake(wake), []byte(payload)
		out = append(out, e)
	}
	return out, rows.Err()
}
