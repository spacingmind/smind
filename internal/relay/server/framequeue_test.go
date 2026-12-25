package server

// framequeue_test.go targets the exact mechanism behind a real,
// reproduced bug: a daemon-side reconnect racing a not-yet-detected dead
// connection could lose an in-flight application message, because (a)
// frameQueue.pop returned an already-queued item without ever consulting
// ctx, so a pump whose context had *just* been cancelled by a superseding
// attachRoute call could still walk away with a frame meant for the new
// stream, and (b) a frame popped that way, or one grpc's Send silently
// swallowed into an already-dead connection, was gone for good -- pop()
// removes it from the queue unconditionally. Reproduced directly via
// internal/relay/server/server.go's attachRoute/OpenData with diagnostic
// logging against a real relay + internal/relay/bridge's own reconnect
// integration test before this fix landed.

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	relaypb "github.com/spacingmind/smind/internal/relay/relaypb"
)

func TestFrameQueuePopRejectsAlreadyCancelledContextEvenWithItemReady(t *testing.T) {
	q := newFrameQueue(10)
	q.push(&relaypb.Frame{Sequence: 1})

	ctx, cancel := context.WithCancel(context.Background())
	cancel() // cancelled *before* pop is ever called.

	_, err := q.pop(ctx)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("pop() with a pre-cancelled ctx = %v, want context.Canceled", err)
	}
	// The frame must not have been consumed: a pump whose context is
	// already cancelled must walk away with nothing, not the frame that
	// happened to be sitting there.
	if got := q.len(); got != 1 {
		t.Fatalf("queue len after rejected pop = %d, want 1 (frame must not be lost)", got)
	}
}

func TestFrameQueuePushFrontDeliversBeforeLaterFrames(t *testing.T) {
	q := newFrameQueue(10)
	q.push(&relaypb.Frame{Sequence: 2})
	// Simulates re-queueing a frame a superseded pump popped but never
	// actually delivered (server.go's OpenData does this on both the
	// pumpCtx.Err() check and a stream.Send error).
	q.pushFront(&relaypb.Frame{Sequence: 1})

	first, err := q.pop(context.Background())
	if err != nil {
		t.Fatalf("pop() first: %v", err)
	}
	if first.GetSequence() != 1 {
		t.Fatalf("first popped sequence = %d, want 1 (re-queued frame must come first)", first.GetSequence())
	}

	second, err := q.pop(context.Background())
	if err != nil {
		t.Fatalf("pop() second: %v", err)
	}
	if second.GetSequence() != 2 {
		t.Fatalf("second popped sequence = %d, want 2", second.GetSequence())
	}
}

func TestFrameQueuePushFrontEvictsNewestOnOverflow(t *testing.T) {
	q := newFrameQueue(2)
	q.push(&relaypb.Frame{Sequence: 10})
	q.push(&relaypb.Frame{Sequence: 11})
	// Queue is now full (cap 2): re-queueing a frame at the front must
	// keep it and the oldest-of-the-rest, evicting the newest -- the
	// re-queued frame is, by construction, older than everything already
	// in the queue (it was popped before any of them arrived).
	q.pushFront(&relaypb.Frame{Sequence: 9})

	if got := q.len(); got != 2 {
		t.Fatalf("queue len after overflowing pushFront = %d, want 2", got)
	}
	first, _ := q.pop(context.Background())
	second, _ := q.pop(context.Background())
	if first.GetSequence() != 9 || second.GetSequence() != 10 {
		t.Fatalf("got order %d, %d; want 9, 10", first.GetSequence(), second.GetSequence())
	}
}

// TestFrameQueuePushedCountsEvictedFrames: the buffer length stops at cap once
// it evicts, so "len == cap" cannot tell that all frames were processed; the
// pushed counter keeps counting (what the eviction test waits on).
func TestFrameQueuePushedCountsEvictedFrames(t *testing.T) {
	q := newFrameQueue(5)
	for i := 0; i < 8; i++ {
		q.push(&relaypb.Frame{Sequence: uint64(i + 1)})
		if i == 4 && (len(q.items) != 5 || q.pushed != 5) {
			t.Fatalf("after 5 pushes: len %d pushed %d, want 5/5", len(q.items), q.pushed)
		}
	}
	if len(q.items) != 5 || q.pushed != 8 || q.items[0].GetSequence() != 4 {
		t.Fatalf("after 8 pushes: len %d pushed %d first seq %d, want 5/8/4", len(q.items), q.pushed, q.items[0].GetSequence())
	}
}

// --- pushWait: an attached peer's queue holds the sender back (#1732) ---

// manualAfter is a timer the test fires by hand: pushWait's stall limit with
// no real time in it. fire() releases every timer handed out so far.
type manualAfter struct {
	mu     sync.Mutex
	chans  []chan time.Time
	called int
}

func (m *manualAfter) after(time.Duration) (<-chan time.Time, func()) {
	m.mu.Lock()
	defer m.mu.Unlock()
	ch := make(chan time.Time, 1)
	m.chans = append(m.chans, ch)
	m.called++
	return ch, func() {}
}

func (m *manualAfter) fire() {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, ch := range m.chans {
		select {
		case ch <- time.Time{}:
		default:
		}
	}
}

func (m *manualAfter) timers() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.called
}

func (q *frameQueue) parked() int {
	q.mu.Lock()
	defer q.mu.Unlock()
	return q.waiters
}

// pushWaitAsync runs pushWait in a goroutine and returns its result channel.
func pushWaitAsync(q *frameQueue, ctx context.Context, f *relaypb.Frame, m *manualAfter) <-chan error {
	done := make(chan error, 1)
	go func() { done <- q.pushWait(ctx, f, time.Minute, m.after) }()
	return done
}

func waitParked(t *testing.T, q *frameQueue, n int) {
	t.Helper()
	waitFor(t, 5*time.Second, func() bool { return q.parked() == n })
}

func expectDone(t *testing.T, done <-chan error) error {
	t.Helper()
	select {
	case err := <-done:
		return err
	case <-time.After(5 * time.Second):
		t.Fatal("pushWait did not return")
		return nil
	}
}

func popSeq(t *testing.T, q *frameQueue) uint64 {
	t.Helper()
	f, err := q.pop(context.Background())
	if err != nil {
		t.Fatalf("pop: %v", err)
	}
	return f.GetSequence()
}

func TestPushWaitHoldsSenderUntilAttachedConsumerPops(t *testing.T) {
	q := newFrameQueue(2)
	q.setAttached(true)
	m := &manualAfter{}
	q.push(&relaypb.Frame{Sequence: 1})
	q.push(&relaypb.Frame{Sequence: 2})

	done := pushWaitAsync(q, context.Background(), &relaypb.Frame{Sequence: 3}, m)
	waitParked(t, q, 1)
	if got := q.len(); got != 2 {
		t.Fatalf("queue len while the sender waits = %d, want 2 (nothing evicted)", got)
	}

	if seq := popSeq(t, q); seq != 1 {
		t.Fatalf("first pop = %d, want 1", seq)
	}
	if err := expectDone(t, done); err != nil {
		t.Fatalf("pushWait: %v", err)
	}
	if a, b := popSeq(t, q), popSeq(t, q); a != 2 || b != 3 {
		t.Fatalf("order after release = %d, %d; want 2, 3 (no frame lost)", a, b)
	}
}

func TestPushWaitEvictsWhenConsumerNotAttached(t *testing.T) {
	q := newFrameQueue(2)
	m := &manualAfter{}
	q.push(&relaypb.Frame{Sequence: 1})
	q.push(&relaypb.Frame{Sequence: 2})
	if err := q.pushWait(context.Background(), &relaypb.Frame{Sequence: 3}, time.Minute, m.after); err != nil {
		t.Fatalf("pushWait: %v", err)
	}
	if m.timers() != 0 {
		t.Fatal("a detached queue must not wait")
	}
	if a, b := popSeq(t, q), popSeq(t, q); a != 2 || b != 3 {
		t.Fatalf("reconnect buffer = %d, %d; want 2, 3 (oldest evicted as before)", a, b)
	}
}

func TestPushWaitByteBoundHoldsSender(t *testing.T) {
	q := newByteBoundedFrameQueue(100, 10)
	q.setAttached(true)
	m := &manualAfter{}
	q.push(&relaypb.Frame{Sequence: 1, Payload: make([]byte, 6)})

	done := pushWaitAsync(q, context.Background(), &relaypb.Frame{Sequence: 2, Payload: make([]byte, 6)}, m)
	waitParked(t, q, 1)
	q.mu.Lock()
	bytes := q.bytes
	q.mu.Unlock()
	if bytes != 6 {
		t.Fatalf("queued bytes while the sender waits = %d, want 6 (bound is 10)", bytes)
	}
	popSeq(t, q)
	if err := expectDone(t, done); err != nil {
		t.Fatalf("pushWait: %v", err)
	}
	if seq := popSeq(t, q); seq != 2 {
		t.Fatalf("pop = %d, want 2", seq)
	}
}

func TestPushWaitOversizedFrameIntoEmptyQueueDoesNotWait(t *testing.T) {
	q := newByteBoundedFrameQueue(100, 10)
	q.setAttached(true)
	m := &manualAfter{}
	if err := q.pushWait(context.Background(), &relaypb.Frame{Sequence: 1, Payload: make([]byte, 50)}, time.Minute, m.after); err != nil {
		t.Fatalf("pushWait: %v", err)
	}
	if m.timers() != 0 || q.len() != 1 {
		t.Fatalf("timers=%d len=%d; a single frame larger than the bound is still taken at once", m.timers(), q.len())
	}
}

// A consumer that pops nothing for the stall limit is stuck: the sender is
// released with the old eviction, and the next frames do not wait again.
func TestPushWaitStallFallsBackToEvictionAndDoesNotWaitAgain(t *testing.T) {
	q := newFrameQueue(2)
	q.setAttached(true)
	m := &manualAfter{}
	q.push(&relaypb.Frame{Sequence: 1})
	q.push(&relaypb.Frame{Sequence: 2})

	done := pushWaitAsync(q, context.Background(), &relaypb.Frame{Sequence: 3}, m)
	waitParked(t, q, 1)
	m.fire()
	if err := expectDone(t, done); err != nil {
		t.Fatalf("pushWait after stall: %v", err)
	}
	if got := q.len(); got != 2 {
		t.Fatalf("queue len after stall = %d, want 2 (the bound still holds)", got)
	}

	timers := m.timers()
	for seq := uint64(4); seq <= 10; seq++ {
		if err := q.pushWait(context.Background(), &relaypb.Frame{Sequence: seq}, time.Minute, m.after); err != nil {
			t.Fatalf("pushWait %d: %v", seq, err)
		}
	}
	if m.timers() != timers {
		t.Fatal("a stalled queue made a sender wait again; a peer that never reads would cost one stall per frame")
	}
	if got := q.len(); got != 2 {
		t.Fatalf("queue len = %d, want 2", got)
	}
	if a, b := popSeq(t, q), popSeq(t, q); a != 9 || b != 10 {
		t.Fatalf("kept frames = %d, %d; want the newest, 9 and 10", a, b)
	}
}

// Once the consumer drains the queue to half, senders are held back again.
func TestPushWaitStallClearsAfterConsumerDrains(t *testing.T) {
	q := newFrameQueue(4)
	q.setAttached(true)
	m := &manualAfter{}
	for seq := uint64(1); seq <= 4; seq++ {
		q.push(&relaypb.Frame{Sequence: seq})
	}
	done := pushWaitAsync(q, context.Background(), &relaypb.Frame{Sequence: 5}, m)
	waitParked(t, q, 1)
	m.fire()
	expectDone(t, done)

	for q.len() > 2 {
		popSeq(t, q)
	}
	q.push(&relaypb.Frame{Sequence: 6})
	q.push(&relaypb.Frame{Sequence: 7}) // full again: 4 items
	done = pushWaitAsync(q, context.Background(), &relaypb.Frame{Sequence: 8}, m)
	waitParked(t, q, 1) // waits again: the stall latch cleared
	popSeq(t, q)
	expectDone(t, done)
}

func TestPushWaitDetachReleasesSenderWithEviction(t *testing.T) {
	q := newFrameQueue(2)
	q.setAttached(true)
	m := &manualAfter{}
	q.push(&relaypb.Frame{Sequence: 1})
	q.push(&relaypb.Frame{Sequence: 2})
	done := pushWaitAsync(q, context.Background(), &relaypb.Frame{Sequence: 3}, m)
	waitParked(t, q, 1)

	q.setAttached(false)
	if err := expectDone(t, done); err != nil {
		t.Fatalf("pushWait: %v", err)
	}
	if a, b := popSeq(t, q), popSeq(t, q); a != 2 || b != 3 {
		t.Fatalf("buffer after detach = %d, %d; want 2, 3 (grace buffer evicts)", a, b)
	}
}

// A sender whose stream died while it waited must not lose the frame the relay
// already read: it is queued, and the context error is reported.
func TestPushWaitContextDoneStillQueuesTheFrame(t *testing.T) {
	q := newFrameQueue(2)
	q.setAttached(true)
	m := &manualAfter{}
	q.push(&relaypb.Frame{Sequence: 1})
	q.push(&relaypb.Frame{Sequence: 2})
	ctx, cancel := context.WithCancel(context.Background())
	done := pushWaitAsync(q, ctx, &relaypb.Frame{Sequence: 3}, m)
	waitParked(t, q, 1)

	cancel()
	if err := expectDone(t, done); !errors.Is(err, context.Canceled) {
		t.Fatalf("pushWait = %v, want context.Canceled", err)
	}
	if a, b := popSeq(t, q), popSeq(t, q); a != 2 || b != 3 {
		t.Fatalf("queue = %d, %d; want 2, 3 (frame 3 kept, oldest evicted)", a, b)
	}
}
