package terminal

import "sync"

// A subscriber's queue is bounded (issue #1374), exactly like
// internal/runs.subQueue: a client attached to a terminal that stops reading
// must not grow the daemon's memory without limit while a verbose command
// (yes, a build log) keeps writing. Past the bound the backlog is dropped and
// the consumer is handed a Resync event so it can refetch the scrollback.
const (
	// subQueueMaxItems bounds a queue by event count.
	subQueueMaxItems = 512
	// subQueueMaxBytes bounds a queue by payload bytes (1 MiB).
	subQueueMaxBytes = 1 << 20
)

// subQueue is a bounded, single-consumer FIFO queue of Events, backing one
// Subscribe call's live feed. This is internal/runs.subQueue's design copied
// verbatim (adapted to terminal.Event) rather than reused directly across
// packages -- it's an unexported type tied to its own package's Event, and
// the concurrency logic it encodes is exactly the kind of thing this project
// has already gotten subtly wrong three times this session (per the
// run-registry postmortem): a channel/queue close racing a concurrent send.
// Don't touch this without re-reading internal/runs/subqueue.go's doc
// comments first.
//
// It exists so record's broadcast to many subscribers never blocks on a slow
// one: push only appends and returns, dropping the backlog once bounded.
//
// closeQueue marks the queue done; pop continues draining whatever's left
// before reporting closed, so events queued before a subscriber detaches are
// never silently lost.
type subQueue struct {
	mu    sync.Mutex
	cond  *sync.Cond
	items []Event
	bytes int
	// drops counts events dropped since the consumer last drained. A
	// non-zero value makes the next pop return a Resync event first.
	drops  int
	closed bool
}

func newSubQueue() *subQueue {
	q := &subQueue{}
	q.cond = sync.NewCond(&q.mu)
	return q
}

// push enqueues e without blocking, applying the same bound as
// internal/runs.subQueue.push.
func (q *subQueue) push(e Event) {
	size := len(e.Data)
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

// pop blocks until an item is available or the queue is closed and drained,
// in which case ok is false. A latched overflow is reported first, as a
// Resync event.
func (q *subQueue) pop() (e Event, ok bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	for len(q.items) == 0 && q.drops == 0 && !q.closed {
		q.cond.Wait()
	}
	if q.drops > 0 {
		q.drops = 0
		return Event{Resync: true}, true
	}
	if len(q.items) == 0 {
		return Event{}, false
	}
	e = q.items[0]
	q.items[0] = Event{}
	q.items = q.items[1:]
	q.bytes -= len(e.Data)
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
