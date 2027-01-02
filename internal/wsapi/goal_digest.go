package wsapi

import (
	"context"
	"fmt"
	"log"
	"strings"
	"sync"
	"time"

	"github.com/spacingmind/smind/internal/config"
	"github.com/spacingmind/smind/internal/crash"
	"github.com/spacingmind/smind/internal/goal"
	"github.com/spacingmind/smind/internal/inbox"
	"github.com/spacingmind/smind/internal/push"
	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/toolsets"
)

// Daily goal digest and immediate goal alerts (#1582). One loop, every
// minute: it alerts once per goal, kind and day on a new budget or stalled
// decision (a push, besides the decision's own Inbox row), and at the
// Human-set time (orchestration.goalDigestTime) it writes each workspace's
// digest of the day, skipped when nothing moved.

// TopicGoalAlert carries one immediate goal alert.
const TopicGoalAlert = "goal.alert"

// goalAlertPayload is the payload of TopicGoalAlert.
type goalAlertPayload struct {
	GoalID     int64  `json:"goalId"`
	DecisionID int64  `json:"decisionId"`
	Kind       string `json:"kind"`
	Title      string `json:"title"`
	Day        string `json:"day"`
}

const (
	// GoalDigestInterval is how often the loop checks for alerts and a due
	// digest.
	GoalDigestInterval = time.Minute
	// goalDigestKeep is how long a digest stays in the Inbox.
	goalDigestKeep = 7 * 24 * time.Hour
	// goalAlertFresh is how old a decision may be and still alert, so a
	// decision left open does not alert again every day.
	goalAlertFresh = 24 * time.Hour
)

type goalDigester struct {
	db      *store.Store
	now     func() time.Time
	at      config.DigestTime
	publish func(Event)
	poke    func()

	mu      sync.Mutex
	checked map[string]bool // local days whose digest was already checked
}

func newGoalDigester(db *store.Store, publish func(Event), poke func()) *goalDigester {
	return &goalDigester{db: db, now: time.Now, publish: publish, poke: poke, checked: map[string]bool{}}
}

// StartGoalDigest starts the digest and alert loop with the digest at at
// (orchestration.goalDigestTime). Alerts run even when the digest is off.
func (a *API) StartGoalDigest(at config.DigestTime, interval time.Duration) {
	if a.digest == nil || interval <= 0 {
		return
	}
	a.digestMu.Lock()
	defer a.digestMu.Unlock()
	if a.digestStop != nil {
		return
	}
	d := a.digest
	d.mu.Lock()
	d.at = at
	d.mu.Unlock()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	a.digestStop = func() { cancel(); <-done }
	crash.Go("wsapi.goalDigest", func() {
		defer close(done)
		tick := time.NewTicker(interval)
		defer tick.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
				if a.Runs.ToolOn(toolsets.Goals) {
					d.pass()
				}
			}
		}
	})
}

// StopGoalDigest stops the loop.
func (a *API) StopGoalDigest() {
	a.digestMu.Lock()
	stop := a.digestStop
	a.digestStop = nil
	a.digestMu.Unlock()
	if stop != nil {
		stop()
	}
}

func (d *goalDigester) pass() {
	now := d.now()
	d.alert(now)
	d.digestDue(now)
}

// localDay is the day of t in the daemon's local time zone.
func localDay(t time.Time) string { return t.Local().Format("2006-01-02") }

// alert raises one push per goal, kind and day for budget and stalled
// decisions raised in the last day. It returns how many it sent.
func (d *goalDigester) alert(now time.Time) int {
	decs, err := d.db.ListOpenGoalDecisions()
	if err != nil {
		log.Printf("wsapi: goal alerts: %v", err)
		return 0
	}
	day, sent := localDay(now), 0
	for _, dec := range decs {
		if dec.Kind != goal.DecisionBudget && dec.Kind != goal.DecisionStalled {
			continue
		}
		if now.Sub(dec.CreatedAt) > goalAlertFresh {
			continue
		}
		first, err := d.db.NoteGoalAlert(dec.GoalID, string(dec.Kind), day)
		if err != nil {
			log.Printf("wsapi: goal %d alert: %v", dec.GoalID, err)
			continue
		}
		if !first {
			continue
		}
		title := ""
		if g, err := d.db.GetGoal(dec.GoalID); err == nil {
			title = g.Title
		}
		if d.publish != nil {
			d.publish(Event{Topic: TopicGoalAlert, Payload: goalAlertPayload{GoalID: dec.GoalID, DecisionID: dec.ID, Kind: string(dec.Kind), Title: title, Day: day}})
		}
		sent++
	}
	return sent
}

// goalAlertPush maps a goal alert to its push: a daemon alert with fixed
// titles and the goal's title as the body.
func goalAlertPush(p goalAlertPayload) push.Input {
	title := "Goal reached its budget"
	if p.Kind == string(goal.DecisionStalled) {
		title = "Goal stalled"
	}
	return push.Input{
		Kind: push.KindError, Daemon: true,
		Key:     fmt.Sprintf("goal_alert:%d:%s:%s", p.GoalID, p.Kind, p.Day),
		Title:   title,
		Summary: clipRunes(strings.Join(strings.Fields(p.Title), " "), 120),
	}
}

// digestDue writes the day's digests once the Human-set time has passed. It
// checks each local day once, so a quiet day stays quiet even if something
// moves later that day; that change goes into the next digest.
func (d *goalDigester) digestDue(now time.Time) int {
	d.mu.Lock()
	at := d.at
	d.mu.Unlock()
	if !at.On {
		return 0
	}
	local := now.Local()
	due := time.Date(local.Year(), local.Month(), local.Day(), at.Hour, at.Minute, 0, 0, local.Location())
	if local.Before(due) {
		return 0
	}
	day := localDay(now)
	d.mu.Lock()
	done := d.checked[day]
	d.checked[day] = true
	d.mu.Unlock()
	if done {
		return 0
	}
	saved := d.writeDigests(now, day)
	if saved > 0 && d.poke != nil {
		d.poke()
	}
	return saved
}

// writeDigests writes the digest of every workspace whose goals moved.
func (d *goalDigester) writeDigests(now time.Time, day string) int {
	goals, err := d.db.ListGoals(store.GoalFilter{})
	if err != nil {
		log.Printf("wsapi: goal digest: %v", err)
		return 0
	}
	byWS := map[int64][]goal.Goal{}
	var order []int64
	taskWS := map[int64]int64{}
	for _, g := range goals {
		ws := d.goalWorkspaceID(g.ID, taskWS)
		if _, ok := byWS[ws]; !ok {
			order = append(order, ws)
		}
		byWS[ws] = append(byWS[ws], g)
	}
	saved := 0
	for _, ws := range order {
		body, err := d.buildDigest(ws, byWS[ws], now)
		if err != nil {
			log.Printf("wsapi: goal digest workspace %d: %v", ws, err)
			continue
		}
		if !body.Changed() {
			continue
		}
		if _, ok, err := d.db.SaveGoalDigest(ws, day, body, now); err != nil {
			log.Printf("wsapi: goal digest workspace %d: %v", ws, err)
		} else if ok {
			saved++
		}
	}
	return saved
}

// goalWorkspaceID is the workspace of the goal's first linked task, or 0
// when no linked task is in a workspace.
func (d *goalDigester) goalWorkspaceID(goalID int64, taskWS map[int64]int64) int64 {
	links, err := d.db.ListGoalTaskLinks(goalID)
	if err != nil {
		return 0
	}
	for _, l := range links {
		ws, ok := taskWS[l.TaskID]
		if !ok {
			if t, err := d.db.GetTask(l.TaskID); err == nil {
				ws = t.WorkspaceID
			}
			taskWS[l.TaskID] = ws
		}
		if ws != 0 {
			return ws
		}
	}
	return 0
}

// buildDigest is one workspace's digest since its last one (or the last day
// for the first).
func (d *goalDigester) buildDigest(ws int64, goals []goal.Goal, now time.Time) (goal.Digest, error) {
	var body goal.Digest
	since := now.Add(-24 * time.Hour)
	prevTotal := map[int64]float64{}
	last, ok, err := d.db.LastGoalDigest(ws)
	if err != nil {
		return body, err
	}
	if ok {
		since = last.CreatedAt
		body.Since = &since
		for _, g := range last.Body.Goals {
			prevTotal[g.GoalID] = g.TotalUSD
		}
	}
	for _, g := range goals {
		if g.State.Terminal() && !g.UpdatedAt.After(since) {
			continue
		}
		dg, err := d.digestGoal(g, since, prevTotal[g.ID])
		if err != nil {
			return body, err
		}
		body.Goals = append(body.Goals, dg)
	}
	return body, nil
}

func (d *goalDigester) digestGoal(g goal.Goal, since time.Time, prevTotal float64) (goal.DigestGoal, error) {
	dg := goal.DigestGoal{GoalID: g.ID, Title: g.Title, State: g.State}
	if g.UpdatedAt.After(since) {
		dg.Moved = append(dg.Moved, fmt.Sprintf("goal changed, now %s", g.State))
	}
	links, err := d.db.ListGoalTaskLinks(g.ID)
	if err != nil {
		return dg, err
	}
	for _, l := range links {
		if l.LinkedAt.After(since) {
			dg.Moved = append(dg.Moved, fmt.Sprintf("task #%d linked", l.TaskID))
		}
	}
	items, err := d.db.ListGoalPlanItems(g.ID)
	if err != nil {
		return dg, err
	}
	for _, it := range items {
		if !it.CreatedAt.After(since) {
			continue
		}
		switch {
		case it.IssueNumber != nil && it.Linked:
			dg.Moved = append(dg.Moved, fmt.Sprintf("plan item linked to issue #%d", *it.IssueNumber))
		case it.IssueNumber != nil:
			dg.Moved = append(dg.Moved, fmt.Sprintf("plan item opened issue #%d", *it.IssueNumber))
		case it.TaskID != nil:
			dg.Moved = append(dg.Moved, fmt.Sprintf("plan item became task #%d", *it.TaskID))
		}
	}
	decs, err := d.db.ListGoalDecisions(g.ID)
	if err != nil {
		return dg, err
	}
	for _, dec := range decs {
		if dec.CreatedAt.After(since) {
			dg.Moved = append(dg.Moved, fmt.Sprintf("asked you: %s", dec.Kind))
		}
		if dec.AnsweredAt != nil && dec.AnsweredAt.After(since) {
			dg.Moved = append(dg.Moved, fmt.Sprintf("you answered %s: %s", dec.Kind, dec.Answer))
		}
		if dec.State != goal.DecisionOpen {
			continue
		}
		ref := goal.DigestDecision{ID: dec.ID, Kind: dec.Kind, Question: dec.Question}
		if dec.Kind == goal.DecisionDraftApproval {
			dg.Drafts = append(dg.Drafts, ref)
		} else {
			dg.Waiting = append(dg.Waiting, ref)
		}
	}
	ledger, err := d.db.GoalLedger(g.ID)
	if err != nil {
		return dg, err
	}
	dg.TotalUSD = ledger.Total.CountedUSD()
	dg.SpentUSD = max(0, dg.TotalUSD-prevTotal)
	return dg, nil
}

// goalDigestItems lists the recent digests for the Inbox.
func goalDigestItems(db *store.Store) []inbox.GoalDigest {
	rows, err := db.ListGoalDigestsSince(time.Now().Add(-goalDigestKeep))
	if err != nil {
		return nil
	}
	out := make([]inbox.GoalDigest, 0, len(rows))
	titles := map[int64]string{}
	for _, r := range rows {
		title, ok := titles[r.WorkspaceID]
		if !ok && r.WorkspaceID != 0 {
			if ws, err := db.GetWorkspace(r.WorkspaceID); err == nil {
				title = ws.Title
			}
			titles[r.WorkspaceID] = title
		}
		out = append(out, inbox.GoalDigest{ID: r.ID, WorkspaceID: r.WorkspaceID, WorkspaceTitle: title, Day: r.Day, Body: r.Body, At: r.CreatedAt})
	}
	return out
}
