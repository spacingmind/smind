package push

import (
	"context"
	"testing"
)

// TestPush_ConnectivityDownNotifies: a provider-outage notice is a
// daemon-level alert (#1387): it delivers with no task to look up, once per
// down period, and its body is the fixed summary -- no provider error text.
func TestPush_ConnectivityDownNotifies(t *testing.T) {
	t.Parallel()
	h := newNHarness(t)
	r := h.add("dev-a", 1, nil)
	in := Input{
		Kind: KindError, Daemon: true,
		Key:     "conn:opencode.ai:1790000000",
		Title:   "Provider unreachable: opencode-go (opencode.ai)",
		Summary: "Provider unreachable since 14:50 UTC",
	}
	if got := h.n.Notify(context.Background(), in); got != 1 {
		t.Fatalf("delivered to %d devices, want 1", got)
	}
	if got := h.n.Notify(context.Background(), in); got != 0 {
		t.Fatal("the same down period notified twice")
	}
	msgs := h.sender.messages()
	if len(msgs) != 1 {
		t.Fatalf("messages = %d, want 1", len(msgs))
	}
	ev := h.open(r, msgs[0])
	if ev.Kind != KindError || ev.TaskID != 0 || ev.Title != in.Title || ev.Body != in.Summary {
		t.Fatalf("event = %+v, want a task-less error alert with the fixed body", ev)
	}
}
