package runs

import (
	"strings"
	"testing"

	"github.com/spacingmind/smind/internal/taskrunner"
)

// TestRuns_AttachQueueCappedResync pins the bound on a run attach queue
// (#1374): a consumer that stops reading cannot make the queue grow without
// limit, and when the bound is crossed it is handed a resync marker before
// the events that were kept.
func TestRuns_AttachQueueCappedResync(t *testing.T) {
	t.Parallel()

	q := newSubQueue()

	// A stalled consumer: nothing pops while 2 MiB of events arrive in
	// 4 KiB chunks (twice the byte bound).
	chunk := Event{Type: taskrunner.EventTypeText, Text: strings.Repeat("x", 4<<10)}
	for range 2 * (subQueueMaxBytes / (4 << 10)) {
		q.push(chunk)
	}

	q.mu.Lock()
	items, bytes := len(q.items), q.bytes
	q.mu.Unlock()
	if items > subQueueMaxItems || bytes > subQueueMaxBytes {
		t.Fatalf("attach queue = %d items / %d bytes, want <= %d items / %d bytes", items, bytes, subQueueMaxItems, subQueueMaxBytes)
	}

	first, _ := q.pop()
	if first.Type != EventTypeResync {
		t.Fatalf("first event after overflow = %v, want the resync marker", first.Type)
	}

	// Everything kept is delivered after the marker, and nothing more than the
	// bound was kept.
	q.closeQueue()
	kept := 0
	for {
		e, ok := q.pop()
		if !ok {
			break
		}
		if e.Type == EventTypeResync {
			continue
		}
		kept++
	}
	if kept == 0 || kept > subQueueMaxItems {
		t.Fatalf("kept %d events after the resync, want between 1 and %d", kept, subQueueMaxItems)
	}
}

// TestRuns_AttachQueueSingleHugeEvent: one event larger than the whole bound
// is dropped too, and still reported as a resync -- not queued whole.
func TestRuns_AttachQueueSingleHugeEvent(t *testing.T) {
	t.Parallel()

	q := newSubQueue()
	q.push(Event{Type: taskrunner.EventTypeText, Text: strings.Repeat("y", subQueueMaxBytes+1)})
	q.mu.Lock()
	items, bytes := len(q.items), q.bytes
	q.mu.Unlock()
	if items != 0 || bytes != 0 {
		t.Fatalf("queue after one oversized event = %d items / %d bytes, want empty", items, bytes)
	}
	e, ok := q.pop()
	if !ok || e.Type != EventTypeResync {
		t.Fatalf("pop after an oversized event = (%v, %v), want the resync marker", e.Type, ok)
	}
}
