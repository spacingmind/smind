package terminal

import (
	"testing"
)

// TestTerminal_AttachQueueCappedResync pins the bound on a terminal attach
// queue (#1374): a consumer that stops reading cannot make the queue grow
// without limit, and when the bound is crossed it is handed a Resync event
// before the output that was kept.
func TestTerminal_AttachQueueCappedResync(t *testing.T) {
	t.Parallel()

	q := newSubQueue()

	// A stalled consumer: nothing pops while 2 MiB of PTY output
	// arrives in 4 KiB chunks (twice the byte bound).
	chunk := Event{Data: make([]byte, 4<<10)}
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
	if !first.Resync {
		t.Fatalf("first event after overflow = %+v, want the resync marker", first)
	}

	q.closeQueue()
	kept := 0
	for {
		e, ok := q.pop()
		if !ok {
			break
		}
		if e.Resync {
			continue
		}
		kept++
	}
	if kept == 0 || kept > subQueueMaxItems {
		t.Fatalf("kept %d events after the resync, want between 1 and %d", kept, subQueueMaxItems)
	}
}
