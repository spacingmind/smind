package runs

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/events"
	"github.com/spacingmind/smind/internal/stall"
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
			store.StallNoticeID(e.task.ID, e.child.ID, at)).Scan(&n); err != nil {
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

// TestProgress_LiveStallWakesFollower is the live check recorded in the PR:
// the whole E6 chain on the sandbox daemon core (real store, journal,
// dispatcher, progress consumer, absence timer, follow consumer) with the
// fake agent. A supervisor-shaped busy loop (25m of the same read with a 15m
// stuck-after) is replayed as journal summaries; one absence tick must wake
// the follower with a stall notice naming the stalled seat.
func TestProgress_LiveStallWakesFollower(t *testing.T) {
	e := newNotifyEnv(t)
	e.reg.SetNotifyDebounce(time.Hour) // hold the notice so it can be read
	parent, child := e.task, e.child
	now := time.Now().UTC()
	// The child is a seat of its own (it has a worker), so it is the stalled
	// seat; the parent stays live. The worker's creation is backdated so the
	// subtree's only activity is the child's last meaningful progress.
	grand := e.newChild(t, child.ID, "worker")
	for _, id := range []int64{child.ID, grand.ID} {
		if _, err := e.st.DB().Exec(`UPDATE tasks SET created_at = ? WHERE id = ?`, now.Add(-25*time.Minute), id); err != nil {
			t.Fatalf("backdate task %d: %v", id, err)
		}
	}

	ctx := context.Background()
	disp := events.NewDispatcher(e.st.DB(), events.Retention{})
	progressC := e.reg.ProgressConsumer()
	followC := e.reg.FollowConsumer()
	if err := disp.Register(ctx, progressC, events.FromBeginning); err != nil {
		t.Fatalf("register progress: %v", err)
	}
	if err := disp.Register(ctx, followC, events.FromBeginning); err != nil {
		t.Fatalf("register follows: %v", err)
	}

	// The parent made progress a minute ago; the child has looped the same
	// read for 25 minutes.
	if err := e.st.JournalRunProgress(parent.ID, "parent-run", ProgressSummary{
		RunID: "parent-run", TaskID: parent.ID, State: "running",
		Calls:             []ProgressCall{{Key: progressCallKey("read:plan"), Kind: "r", At: now.Add(-time.Minute)}},
		StuckAfterSeconds: 900, At: now.Add(-time.Minute),
	}); err != nil {
		t.Fatalf("journal parent progress: %v", err)
	}
	loop := make([]ProgressCall, 0, noProgressWindow)
	for i := 0; i < noProgressWindow; i++ {
		loop = append(loop, ProgressCall{Key: progressCallKey("sleep 90; smind validation show 250"), Kind: "r", At: now.Add(-25*time.Minute + time.Duration(i)*time.Second)})
	}
	// The first summary opens the loop (liveness at -25m); the second, a
	// minute ago, repeats the same window and is not progress.
	for _, at := range []time.Time{now.Add(-25 * time.Minute), now.Add(-time.Minute)} {
		if err := e.st.JournalRunProgress(child.ID, "child-run", ProgressSummary{
			RunID: "child-run", TaskID: child.ID, State: "running", Calls: loop,
			StuckAfterSeconds: 900, At: at,
		}); err != nil {
			t.Fatalf("journal child progress: %v", err)
		}
	}
	if _, err := disp.DispatchOnce(ctx); err != nil {
		t.Fatalf("dispatch progress: %v", err)
	}

	// The absence timer: one tick over the progress consumer's liveness. Its
	// alert is exactly serve.go's: journal the episode, publish the bus event.
	det := stall.New(stall.Deps{
		Snapshot: e.st.StallSnapshot,
		Liveness: progressC.Liveness,
		Mark:     e.st.MarkStallAlerted,
		Alert: func(ep stall.Episode, minutes int) {
			if err := e.st.JournalTaskStalled(ep.TaskID, ep.Title, minutes, ep.Since); err != nil {
				t.Errorf("journal stalled: %v", err)
			}
		},
		Now:     func() time.Time { return now },
		Minutes: func() int { return 15 },
	})
	det.Tick()
	if _, err := disp.DispatchOnce(ctx); err != nil {
		t.Fatalf("dispatch stall: %v", err)
	}

	items := e.events(t, e.parentChat.ID)
	if len(items) != 1 {
		t.Fatalf("child_event items = %d, want the stall wake: %+v", len(items), items)
	}
	if !strings.Contains(items[0].Prompt, fmt.Sprintf("task #%d", child.ID)) || !strings.Contains(items[0].Prompt, "is stalled") {
		t.Fatalf("wake = %q, want a stall notice for task %d", items[0].Prompt, child.ID)
	}
	// The episode's Since is the last meaningful progress, so the notice went
	// out on the first tick past stuck-after, not an interval later.
	var payload string
	if err := e.st.DB().QueryRow(`SELECT payload FROM events WHERE kind = ? AND task_id = ?`,
		events.KindTaskStalled, child.ID).Scan(&payload); err != nil {
		t.Fatalf("read task.stalled row: %v", err)
	}
	var p struct {
		Since string `json:"since"`
	}
	if err := json.Unmarshal([]byte(payload), &p); err != nil {
		t.Fatalf("decode task.stalled payload: %v", err)
	}
	wantSince := now.Add(-25 * time.Minute).UTC().Truncate(time.Second).Format(time.RFC3339)
	if p.Since != wantSince {
		t.Fatalf("stall since = %q, want %q (last meaningful progress)", p.Since, wantSince)
	}
}
