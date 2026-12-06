package runs

import (
	"strings"
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/events"
	"github.com/spacingmind/smind/internal/store"
)

// TestProgress_StallWakesFollowerOnce: one stall episode wakes the follower
// once through the E3 notice queue; a new episode after progress wakes again.
// Named scenario StallWakesFollowerOnce (#1275).
func TestProgress_StallWakesFollowerOnce(t *testing.T) {
	e := newNotifyEnv(t)
	e.reg.SetNotifyDebounce(time.Hour) // hold the child event so it can be read
	c := e.reg.FollowConsumer()
	since := time.Now().UTC().Truncate(time.Second)

	stallEvent := func(at time.Time) events.Event {
		ev, err := events.New(events.KindTaskStalled, map[string]any{
			"title": "worker", "minutes": 15, "since": at.Format(time.RFC3339),
		})
		if err != nil {
			t.Fatalf("build stall event: %v", err)
		}
		ev.TaskID = e.child.ID
		return ev
	}
	noticeRows := func(at time.Time) int {
		var n int
		if err := e.st.DB().QueryRow(`SELECT COUNT(*) FROM follow_notices WHERE notice_id = ?`,
			store.StallNoticeID(e.child.ID, at)).Scan(&n); err != nil {
			t.Fatalf("read follow_notices: %v", err)
		}
		return n
	}

	for i := 0; i < 2; i++ { // the same episode twice (a repeated tick or a replay)
		if err := c.noticeStall(stallEvent(since)); err != nil {
			t.Fatalf("noticeStall() error = %v", err)
		}
	}
	if n := noticeRows(since); n != 1 {
		t.Fatalf("notices for one episode = %d, want 1", n)
	}
	items := e.events(t, e.parentChat.ID)
	if len(items) != 1 {
		t.Fatalf("child_event items = %d, want 1: %+v", len(items), items)
	}
	if got := strings.Count(items[0].Prompt, "is stalled"); got != 1 {
		t.Fatalf("stall block queued %d times, want once: %q", got, items[0].Prompt)
	}

	// Progress, then a new episode: a new notice.
	next := since.Add(time.Minute)
	if err := c.noticeStall(stallEvent(next)); err != nil {
		t.Fatalf("noticeStall(new episode) error = %v", err)
	}
	if n := noticeRows(next); n != 1 {
		t.Fatalf("notices for the new episode = %d, want 1", n)
	}
}
