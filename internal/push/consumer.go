package push

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"sync/atomic"
	"time"

	"github.com/spacingmind/smind/internal/events"
)

// ConsumerName is the durable cursor name in event_consumers for mobile push.
const ConsumerName = "push"

// Consumer is the durable event-journal consumer for mobile push (#1274, E5).
// It writes matching journal transitions into push_outbox in the same
// transaction that advances its cursor, then wakes the Notifier after commit.
type Consumer struct {
	outbox  *Outbox
	onWake  func()
	now     func() time.Time
	logf    func(string, ...any)
	pending atomic.Bool
}

// NewConsumer returns a journal consumer writing to outbox and calling onWake
// after a batch commits new outbox rows.
func NewConsumer(outbox *Outbox, onWake func(), logf func(string, ...any)) *Consumer {
	if logf == nil {
		logf = func(string, ...any) {}
	}
	return &Consumer{
		outbox: outbox,
		onWake: onWake,
		now:    time.Now,
		logf:   logf,
	}
}

// Name implements events.Consumer.
func (c *Consumer) Name() string { return ConsumerName }

// Handle implements events.Consumer: it turns terminal run.status events into
// push_outbox rows inside tx so the outbox write and cursor advance commit
// atomically.
func (c *Consumer) Handle(ctx context.Context, tx *sql.Tx, batch []events.Event) error {
	c.pending.Store(false)
	if c.outbox == nil {
		return nil
	}
	enqueued := false
	for _, ev := range batch {
		in, ok, err := inputFromJournalEvent(ctx, tx, ev)
		if err != nil {
			return err
		}
		if !ok {
			continue
		}
		inserted, err := c.outbox.EnqueueTx(ctx, tx, in.Key, in, c.now())
		if err != nil {
			return err
		}
		if inserted {
			enqueued = true
		}
	}
	if enqueued {
		c.pending.Store(true)
	}
	return nil
}

// AfterCommit implements events.AfterCommitter: wakes the Notifier worker only
// after the outbox transaction has committed.
func (c *Consumer) AfterCommit(_ context.Context, _ []events.Event) {
	if c.pending.Swap(false) && c.onWake != nil {
		c.onWake()
	}
}

// ResyncRequired implements events.Resyncer: when the push cursor falls below
// the retention floor (e.g. daemon offline longer than retentionDays), resume
// at the floor rather than staying permanently blocked or flooding old alerts.
func (c *Consumer) ResyncRequired(_ context.Context, cursor, floor int64) error {
	c.logf("push: journal cursor %d fell below retention floor %d; resuming at floor", cursor, floor)
	return nil
}

func inputFromJournalEvent(ctx context.Context, tx *sql.Tx, ev events.Event) (Input, bool, error) {
	if ev.Kind != events.KindRunStatus || ev.RunID == "" {
		return Input{}, false, nil
	}
	var payload struct {
		Status string `json:"status"`
	}
	if err := json.Unmarshal(ev.Payload, &payload); err != nil {
		return Input{}, false, nil
	}
	if payload.Status != "done" && payload.Status != "error" {
		return Input{}, false, nil
	}
	var (
		taskID     int64
		chatID     int64
		stopReason string
		errMsg     string
		purpose    string
	)
	err := tx.QueryRowContext(ctx,
		`SELECT task_id, COALESCE(chat_id, 0), stop_reason, err_msg, purpose FROM runs WHERE id = ?`,
		ev.RunID,
	).Scan(&taskID, &chatID, &stopReason, &errMsg, &purpose)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return Input{}, false, nil
		}
		return Input{}, false, err
	}
	if purpose != "" && purpose != "user" {
		return Input{}, false, nil
	}
	in := Input{TaskID: taskID, ChatID: chatID, RunID: ev.RunID}
	switch payload.Status {
	case "done":
		switch stopReason {
		case "max_turn_requests", "max_tokens", "budget_exceeded":
			in.Kind = KindNeedsContinue
		default:
			in.Kind = KindDone
		}
	case "error":
		in.Kind = KindError
		in.Err = errMsg
	default:
		return Input{}, false, nil
	}
	in.Key = ev.RunID + ":" + in.Kind
	return in, true, nil
}
