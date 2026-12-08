package runs

import (
	"sync"

	"github.com/spacingmind/smind/internal/taskrunner"
)

// A subscriber's queue is bounded (issue #1374): a client that attaches to a
// run and then stops reading must not be able to grow the daemon's memory
// without limit while a verbose run keeps producing events. When the bound is
// crossed the queued events are dropped and the consumer is handed
// ResyncEvent instead, telling it the stream is no longer gapless and it
// should refetch the run.
const (
	// subQueueMaxItems bounds a queue by event count...
	subQueueMaxItems = 512
	// subQueueMaxBytes bounds a queue by payload bytes (1 MiB), so a few
	// huge events cannot sit under the item count and still blow memory.
	subQueueMaxBytes = 1 << 20
)

// EventTypeResync is the delivery-layer marker of a subscriber whose bounded
// queue dropped events. It is not a taskrunner event: no run ever records it
// and it is never persisted.
const EventTypeResync = taskrunner.EventType(-1)

// ResyncEvent is what a subscriber receives (once per batch of drops) after
// its queue overflowed; the next events it receives are the ones that were
// still queued.
var ResyncEvent = Event{Type: EventTypeResync}

// subQueue is a bounded, single-consumer FIFO queue of Events, backing one
// Subscribe call's live feed. It exists so record's broadcast to many
// subscribers never blocks on a slow one: push only appends and returns,
// regardless of whether pop is being called, and drops the backlog when the
// bound is reached.
//
// closeQueue marks the queue done; pop continues draining whatever's left
// before reporting closed, so events queued before a subscriber detaches
// are never silently lost.
type subQueue struct {
	mu    sync.Mutex
	cond  *sync.Cond
	items []Event
	bytes int
	// drops counts events dropped since the consumer last drained. A
	// non-zero value makes the next pop return ResyncEvent first.
	drops  int
	closed bool
}

func newSubQueue() *subQueue {
	q := &subQueue{}
	q.cond = sync.NewCond(&q.mu)
	return q
}

// push enqueues e without blocking. Past the bound it clears the backlog and
// latches a resync instead of growing: the newest event is kept only if it
// fits on its own.
func (q *subQueue) push(e Event) {
	size := int(eventBytes(e))
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.closed {
		return
	}
	if size > subQueueMaxBytes || len(q.items) >= subQueueMaxItems || q.bytes+size > subQueueMaxBytes {
		q.items = nil
		q.bytes = 0
		q.drops++
		q.cond.Signal()
		return
	}
	q.items = append(q.items, e)
	q.bytes += size
	q.cond.Signal()
}

func (q *subQueue) closeQueue() {
	q.mu.Lock()
	if !q.closed {
		q.closed = true
		q.cond.Broadcast()
	}
	q.mu.Unlock()
}

// pop blocks until an item is available or the queue is closed and
// drained, in which case ok is false. A latched overflow is reported first,
// as ResyncEvent.
func (q *subQueue) pop() (e Event, ok bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	for len(q.items) == 0 && q.drops == 0 && !q.closed {
		q.cond.Wait()
	}
	if q.drops > 0 {
		q.drops = 0
		return ResyncEvent, true
	}
	if len(q.items) == 0 {
		return Event{}, false
	}
	e = q.items[0]
	q.items[0] = Event{}
	q.items = q.items[1:]
	q.bytes -= int(eventBytes(e))
	if len(q.items) == 0 {
		q.items = nil
	}
	return e, true
}

// relay drains q into out, in order, until q closes (and is fully drained)
// or done fires -- the latter only on Subscribe's own unsubscribe, so a
// subscriber that stops reading out without unsubscribing doesn't leak
// this goroutine blocked on out<-e forever.
func relay(q *subQueue, out chan<- Event, done <-chan struct{}) {
	defer close(out)
	for {
		e, ok := q.pop()
		if !ok {
			return
		}
		select {
		case out <- e:
		case <-done:
			return
		}
	}
}
