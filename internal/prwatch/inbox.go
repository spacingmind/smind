package prwatch

import (
	"encoding/json"
	"fmt"
	"log"
	"time"

	"github.com/spacingmind/smind/internal/inbox"
	"github.com/spacingmind/smind/internal/store"
)

// laterPass reports whether evs holds a check_passed after ev: green again
// clears a failed row.
func laterPass(evs []store.PRWatchEvent, ev store.PRWatchEvent) bool {
	for _, e := range evs {
		if e.Event == EvCheckPassed && e.ID > ev.ID {
			return true
		}
	}
	return false
}

func payloadOf(ev store.PRWatchEvent) map[string]any {
	m := map[string]any{}
	_ = json.Unmarshal([]byte(ev.Payload), &m)
	return m
}

func str(m map[string]any, k string) string {
	s, _ := m[k].(string)
	return s
}

// Summary is the inbox line of one event: ids, counts and enums only.
func Summary(prNumber int, ev store.PRWatchEvent) (summary, attention string) {
	m := payloadOf(ev)
	attention = "normal"
	switch ev.Event {
	case EvCheckFailed:
		attention = "high"
		n, _ := m["failedCount"].(float64)
		if escalated, _ := m["escalated"].(bool); escalated && str(m, "classification") == ClassInfra {
			if n >= 1 {
				return fmt.Sprintf("PR #%d: CI infra failure persisted (%d check%s, re-run cap reached)", prNumber, int(n), plural(int(n))), attention
			}
			return fmt.Sprintf("PR #%d: CI infra failure persisted (re-run cap reached)", prNumber), attention
		}
		if n >= 1 {
			return fmt.Sprintf("PR #%d: CI failed (%d check%s)", prNumber, int(n), plural(int(n))), attention
		}
		return fmt.Sprintf("PR #%d: CI failed", prNumber), attention
	case EvReview:
		who := str(m, "reviewAuthor")
		switch str(m, "reviewState") {
		case "changes_requested":
			attention = "high"
			return fmt.Sprintf("PR #%d: changes requested by %s", prNumber, who), attention
		case "approved":
			return fmt.Sprintf("PR #%d: approved by %s", prNumber, who), attention
		}
		return fmt.Sprintf("PR #%d: new review from %s", prNumber, who), attention
	case EvComment:
		return fmt.Sprintf("PR #%d: new review comment from %s", prNumber, str(m, "commentAuthor")), attention
	case EvConflict:
		attention = "high"
		base := str(m, "baseRef")
		if base == "" {
			base = "the base branch"
		}
		return fmt.Sprintf("PR #%d: merge conflict with %s", prNumber, base), attention
	case EvMerged:
		return fmt.Sprintf("PR #%d: merged", prNumber), "high"
	case EvClosed:
		return fmt.Sprintf("PR #%d: closed without merging", prNumber), attention
	}
	return fmt.Sprintf("PR #%d: %s", prNumber, ev.Event), attention
}

func plural(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}

// Changes derives the inbox's pr items: for every watch that is not ended, the
// newest event past the acknowledged cursor that still matters. A
// check_passed never lists (it only clears the failed row it follows); a
// watch that ended (unwatched, task archived) lists nothing.
func Changes(db *store.Store) []inbox.PRChange {
	watches, err := db.ListPRWatches(false)
	if err != nil {
		log.Printf("prwatch: inbox: %v", err)
		return nil
	}
	var out []inbox.PRChange
	for _, w := range watches {
		if w.Status == store.PRWatchEnded {
			continue
		}
		evs, err := db.ListPRWatchEvents(w.ID, 0)
		if err != nil {
			continue
		}
		var newest *store.PRWatchEvent
		for i := range evs {
			ev := evs[i]
			if ev.ID <= w.AckedEventID {
				continue
			}
			if ev.Event == EvCheckPassed {
				continue
			}
			if ev.Event == EvCheckFailed && laterPass(evs, ev) {
				continue
			}
			newest = &evs[i]
		}
		if newest == nil {
			continue
		}
		sum, att := Summary(w.PRNumber, *newest)
		out = append(out, inbox.PRChange{WatchID: w.ID, TaskID: w.TaskID, PRNumber: w.PRNumber, EventID: newest.ID,
			Summary: sum, Attention: att, At: newest.CreatedAt})
	}
	return out
}

// Ack advances a watch's acknowledged cursor (what resolving a pr item does).
func Ack(db *store.Store, now func() time.Time) func(watchID, eventID int64) error {
	return func(watchID, eventID int64) error {
		return db.AckPRWatch(watchID, eventID, now())
	}
}
