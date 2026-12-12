package runs

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/events"
)

// TestWatch_EventsReachFollowers: one poll's changes of a watched PR reach the
// task's follower as ONE coalesced child_event notice, once, however often the
// journal event replays (#1385 AC10).
func TestWatch_EventsReachFollowers(t *testing.T) {
	e := newNotifyEnv(t)
	e.reg.SetNotifyDebounce(time.Hour)
	c := e.reg.FollowConsumer()
	ev, err := events.New(events.KindWatchPR, map[string]any{
		"watchId": 3, "prNumber": 42, "repo": "o/r",
		"events": []map[string]any{
			{"id": 10, "event": "check_failed"},
			{"id": 11, "event": "review"},
			{"id": 12, "event": "comment", "headSha": "abc"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	ev.TaskID = e.child.ID
	for i := 0; i < 2; i++ { // a replay enqueues nothing twice
		if err := c.Process(context.Background(), []events.Event{ev}); err != nil {
			t.Fatal(err)
		}
	}
	items := e.events(t, e.parentChat.ID)
	if len(items) != 1 {
		t.Fatalf("child_event items = %d, want 1 coalesced notice: %+v", len(items), items)
	}
	for _, want := range []string{"PR #42", "a CI check failed", "a new review", "a new review comment"} {
		if !strings.Contains(items[0].Prompt, want) {
			t.Fatalf("notice %q lacks %q", items[0].Prompt, want)
		}
	}
}

func TestWatch_NotifyTaskPRFailure_DeliversOnceToOwner(t *testing.T) {
	e := newNotifyEnv(t)
	e.reg.SetNotifyDebounce(time.Hour)
	block := "[pr watch #3] PR #42 CI test failure on abc123: unit."
	for i := 0; i < 2; i++ {
		if err := e.reg.NotifyTaskPRFailure(e.task.ID, "prwatch-owner:3:99", block); err != nil {
			t.Fatalf("NotifyTaskPRFailure[%d]: %v", i, err)
		}
	}
	items := e.events(t, e.parentChat.ID)
	if len(items) != 1 {
		t.Fatalf("owner items = %d, want 1: %+v", len(items), items)
	}
	if !strings.Contains(items[0].Prompt, "PR #42 CI test failure") || !strings.Contains(items[0].Prompt, "unit") {
		t.Fatalf("owner prompt = %q", items[0].Prompt)
	}
}
