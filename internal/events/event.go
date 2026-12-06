// Package events is the durable event journal (#1230, E0 of Discussion #1229).
//
// Every committed run, task and chat state transition appends one row to the
// events table in the SAME transaction as the state change (the outbox rule),
// so a crash between the commit and a live publish can no longer lose it. One
// Dispatcher reads rows past each consumer's durable cursor and advances the
// cursor in the same transaction as the consumer's effect.
//
// In E0 the journal is dual-written beside the existing notifier hooks; nothing
// reads it to feed the wsapi bus yet (that is E1).
package events

import (
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"time"
)

// MaxPayloadBytes bounds an event's JSON payload. Payloads carry ids and the
// changed scalar; consumers re-read the rows for the rest.
const MaxPayloadBytes = 2048

// Wake is a kind's wake policy: whether a follower must act on it now.
type Wake string

const (
	// WakeNow: the follower must act (wake it).
	WakeNow Wake = "wake"
	// WakeDigest: fold it into a digest.
	WakeDigest Wake = "digest"
	// WakeSilent: record it, tell nobody.
	WakeSilent Wake = "silent"
)

// Event is one journal row. Seq, ID, V, Wake and CreatedAt are filled by Append.
type Event struct {
	Seq         int64           `json:"seq"`
	ID          string          `json:"id"`
	Kind        string          `json:"kind"`
	V           int             `json:"v"`
	WorkspaceID int64           `json:"workspaceId,omitempty"`
	TaskID      int64           `json:"taskId,omitempty"`
	RunID       string          `json:"runId,omitempty"`
	ChatID      int64           `json:"chatId,omitempty"`
	Correlation string          `json:"correlation,omitempty"`
	Causation   string          `json:"causation,omitempty"`
	Wake        Wake            `json:"wake"`
	Payload     json.RawMessage `json:"payload"`
	CreatedAt   time.Time       `json:"createdAt"`
}

// ErrUnknownKind is returned by Append for a kind missing from the registry.
var ErrUnknownKind = errors.New("events: unknown kind")

// ErrPayloadTooLarge is returned by Append when the payload exceeds MaxPayloadBytes.
var ErrPayloadTooLarge = errors.New("events: payload exceeds 2 KB")

// New returns an Event of kind with payload marshalled to JSON (nil = {}).
func New(kind string, payload any) (Event, error) {
	raw := json.RawMessage(`{}`)
	if payload != nil {
		b, err := json.Marshal(payload)
		if err != nil {
			return Event{}, fmt.Errorf("events: marshal payload: %w", err)
		}
		raw = b
	}
	return Event{Kind: kind, Payload: raw}, nil
}

// Append inserts e into the journal inside tx, the transaction that commits the
// state change e describes. It stamps the ULID, version, wake policy (from the
// kind registry) and created_at, and returns the stored event. It never opens or
// commits a transaction itself: rolling tx back removes the row with the change.
func Append(tx *sql.Tx, e Event) (Event, error) {
	k, ok := KindInfo(e.Kind)
	if !ok {
		return Event{}, fmt.Errorf("%w %q", ErrUnknownKind, e.Kind)
	}
	if len(e.Payload) == 0 {
		e.Payload = json.RawMessage(`{}`)
	}
	if len(e.Payload) > MaxPayloadBytes {
		return Event{}, fmt.Errorf("%w (%s: %d bytes)", ErrPayloadTooLarge, e.Kind, len(e.Payload))
	}
	e.ID = newULID(time.Now())
	if e.V == 0 {
		e.V = 1
	}
	e.Wake = k.Wake
	e.CreatedAt = time.Now().UTC()
	res, err := tx.Exec(
		`INSERT INTO events (id, kind, v, workspace_id, task_id, run_id, chat_id, correlation, causation, wake, payload, created_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		e.ID, e.Kind, e.V, e.WorkspaceID, e.TaskID, e.RunID, e.ChatID, e.Correlation, e.Causation, string(e.Wake), string(e.Payload), e.CreatedAt,
	)
	if err != nil {
		return Event{}, fmt.Errorf("events: append %s: %w", e.Kind, err)
	}
	e.Seq, _ = res.LastInsertId()
	return e, nil
}

const crockford = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"

var (
	ulidMu   sync.Mutex
	ulidLast time.Time
	ulidRand [10]byte
)

// newULID returns a 26-character ULID: 48 bits of milliseconds, 80 bits of
// randomness; monotonic within the process (same millisecond increments the
// random part) so ids sort in append order.
func newULID(now time.Time) string {
	ulidMu.Lock()
	defer ulidMu.Unlock()
	ms := now.UnixMilli()
	if last := ulidLast.UnixMilli(); ms <= last {
		ms = last
		for i := len(ulidRand) - 1; i >= 0; i-- {
			ulidRand[i]++
			if ulidRand[i] != 0 {
				break
			}
		}
	} else {
		_, _ = rand.Read(ulidRand[:])
		ulidRand[0] &= 0x7f // headroom so the increment cannot overflow in practice
	}
	ulidLast = time.UnixMilli(ms)
	var out [26]byte
	t := uint64(ms)
	for i := 9; i >= 0; i-- {
		out[i] = crockford[t&31]
		t >>= 5
	}
	// 80 random bits -> 16 base32 chars.
	var acc uint64
	var bits uint
	j := 10
	for _, b := range ulidRand {
		acc = acc<<8 | uint64(b)
		bits += 8
		for bits >= 5 {
			out[j] = crockford[(acc>>(bits-5))&31]
			j++
			bits -= 5
		}
	}
	return string(out[:])
}
