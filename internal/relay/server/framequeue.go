package server

import (
	"context"
	"sync"
	"time"

	relaypb "github.com/spacingmind/smind/internal/relay/relaypb"
)

// frameQueue is a bounded FIFO of Frames. It is the single outbound path
// for one side of a route: while that side has a live stream, the stream's
// pump drains it; while it doesn't, it *is* the reconnect-grace buffer and
// keeps at most cap frames, evicting the oldest past that (ADR-0007 (a)).
// It is bounded by frame count AND by payload bytes (maxBytes <= 0 disables
// the byte bound): whichever is hit first evicts the oldest frames, but the
// newest frame is always kept, so a single frame larger than maxBytes is
// still delivered (gRPC's own message limit bounds it).
// push never blocks — a dumb pipe degrades by eviction, not by stalling.
//
// A queue whose consumer is attached is a different thing: its stream is
// alive and merely slow, and an evicted frame breaks the end-to-end encrypted
// channel (its counters no longer line up). The server therefore feeds an
// attached queue with pushWait, which holds the sender back (bounded, see
// there) instead of evicting.
type frameQueue struct {
	mu       sync.Mutex
	notify   chan struct{}
	items    []*relaypb.Frame
	cap      int
	maxBytes int
	bytes    int
	// pushed counts every frame ever pushed (never reduced by eviction), so a
	// test can tell "all my frames were processed" from "the buffer is full".
	pushed int

	// attached is true while a live stream's pump drains this queue.
	attached bool
	// stalled latches that a sender gave up waiting on this queue: while it
	// is set pushWait evicts like push, so a peer that does not read costs a
	// sender one stall, not one per frame. It clears once the pump has
	// drained the queue to half.
	stalled bool
	// waiters counts senders parked in pushWait; space is closed (and
	// replaced) when one should look again. Both are guarded by mu.
	waiters int
	space   chan struct{}
}

func newFrameQueue(capacity int) *frameQueue { return newByteBoundedFrameQueue(capacity, 0) }

func newByteBoundedFrameQueue(capacity, maxBytes int) *frameQueue {
	return &frameQueue{
		notify:   make(chan struct{}, 1),
		items:    make([]*relaypb.Frame, 0, capacity),
		cap:      capacity,
		maxBytes: maxBytes,
	}
}

func frameBytes(f *relaypb.Frame) int { return len(f.GetPayload()) }

// fullForLocked reports whether adding f would make push evict: the same
// bounds as shrinkLocked, and an empty queue always takes one frame.
func (q *frameQueue) fullForLocked(f *relaypb.Frame) bool {
	return len(q.items) > 0 && (len(q.items) >= q.cap || (q.maxBytes > 0 && q.bytes+frameBytes(f) > q.maxBytes))
}

// signalLocked wakes the senders parked in pushWait.
func (q *frameQueue) signalLocked() {
	if q.waiters > 0 {
		close(q.space)
		q.space = make(chan struct{})
	}
}

// setAttached records whether a live stream drains this queue. Detaching
// wakes parked senders: a queue nobody drains goes back to being the
// reconnect-grace buffer, which evicts.
func (q *frameQueue) setAttached(v bool) {
	q.mu.Lock()
	q.attached = v
	if !v {
		q.stalled = false
	}
	q.signalLocked()
	q.mu.Unlock()
}

// afterFunc is a timer: a channel that fires after d, and a stop func.
type afterFunc func(d time.Duration) (<-chan time.Time, func())

func realAfter(d time.Duration) (<-chan time.Time, func()) {
	t := time.NewTimer(d)
	return t.C, func() { t.Stop() }
}

// shrinkLocked evicts from the front while a bound is exceeded, never
// dropping the last remaining frame.
func (q *frameQueue) shrinkLocked() {
	for len(q.items) > 1 && (len(q.items) > q.cap || (q.maxBytes > 0 && q.bytes > q.maxBytes)) {
		q.bytes -= frameBytes(q.items[0])
		q.items = q.items[1:]
	}
}

func (q *frameQueue) push(f *relaypb.Frame) {
	q.mu.Lock()
	q.pushLocked(f)
	q.mu.Unlock()
	q.kick()
}

func (q *frameQueue) pushLocked(f *relaypb.Frame) {
	q.items = append(q.items, f)
	q.pushed++
	q.bytes += frameBytes(f)
	q.shrinkLocked()
}

func (q *frameQueue) kick() {
	select {
	case q.notify <- struct{}{}:
	default:
	}
}

// pushWait is push for a sender that may be held back. While the queue's
// consumer is attached and the queue is full it waits for the consumer to make
// room instead of evicting, so a slow-but-alive peer sees every frame in
// order; the sender's own transport flow control then slows it down in turn.
//
// The wait is bounded three ways, so a peer that never reads cannot hold a
// sender or memory for good:
//   - the queue keeps its frame and byte bounds (a waiting sender holds one
//     frame of its own, which is not in the queue);
//   - if the consumer pops nothing for stall, the queue is marked stalled and
//     the frame is pushed with eviction, exactly like push; later frames do
//     not wait again until the pump has drained the queue to half;
//   - a detaching consumer or a done ctx ends the wait. On ctx the frame is
//     still queued (the relay has already read it, and dropping it would break
//     the channel for a sender whose stream merely died), and ctx.Err() is
//     returned.
func (q *frameQueue) pushWait(ctx context.Context, f *relaypb.Frame, stall time.Duration, after afterFunc) error {
	for {
		q.mu.Lock()
		if ctx.Err() != nil || !q.attached || q.stalled || stall <= 0 || !q.fullForLocked(f) {
			q.pushLocked(f)
			q.mu.Unlock()
			q.kick()
			return ctx.Err()
		}
		if q.space == nil {
			q.space = make(chan struct{})
		}
		q.waiters++
		space := q.space
		q.mu.Unlock()

		timer, stop := after(stall)
		timedOut := false
		select {
		case <-space:
		case <-timer:
			timedOut = true
		case <-ctx.Done():
		}
		stop()

		q.mu.Lock()
		q.waiters--
		if timedOut && q.attached && q.fullForLocked(f) {
			q.stalled = true
		}
		q.mu.Unlock()
	}
}

// pushFront re-queues a frame at the head of the queue -- for a frame that
// was already popped by a pump whose stream turned out to be (or just
// became) stale, so it isn't lost: it's delivered by whichever pump is
// actually current instead, exactly like a never-popped frame would be.
// Ahead of any frame pushed since, matching the order it would have kept
// had it never been popped at all.
func (q *frameQueue) pushFront(f *relaypb.Frame) {
	q.mu.Lock()
	q.items = append([]*relaypb.Frame{f}, q.items...)
	q.bytes += frameBytes(f)
	// Evict the newest overflow; this frame is the oldest and stays.
	for len(q.items) > 1 && (len(q.items) > q.cap || (q.maxBytes > 0 && q.bytes > q.maxBytes)) {
		last := len(q.items) - 1
		q.bytes -= frameBytes(q.items[last])
		q.items = q.items[:last]
	}
	q.mu.Unlock()
	select {
	case q.notify <- struct{}{}:
	default:
	}
}

// pop blocks until a frame is available or ctx is done. ctx is checked
// even when a frame is immediately available (not only while waiting):
// a pump whose context was *just* cancelled (its stream superseded by a
// reconnect, see attachRoute) must not still walk away with a frame that
// was sitting in the queue at that exact moment -- silently handing it to
// a pump about to abandon a dying stream is exactly how a frame gets lost
// (grpc's Send can return success into a connection that's already dead,
// with the actual failure only surfacing later or never, since sends are
// buffered asynchronously beneath the Send call).
func (q *frameQueue) pop(ctx context.Context) (*relaypb.Frame, error) {
	for {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		default:
		}
		q.mu.Lock()
		if len(q.items) > 0 {
			f := q.items[0]
			q.items = q.items[1:]
			q.bytes -= frameBytes(f)
			if q.stalled && len(q.items) <= q.cap/2 && (q.maxBytes <= 0 || q.bytes <= q.maxBytes/2) {
				q.stalled = false
			}
			q.signalLocked()
			q.mu.Unlock()
			return f, nil
		}
		q.mu.Unlock()
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-q.notify:
		}
	}
}

func (q *frameQueue) len() int {
	q.mu.Lock()
	defer q.mu.Unlock()
	return len(q.items)
}
