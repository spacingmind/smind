// Package stall is the absence timer of a task tree: a seat (a Lead or a task
// with live children) whose subtree has made no meaningful progress for its
// stuck-after threshold. Since E6 (#1275) the only activity source is the
// progress consumer's liveness (meaningful progress read from the event
// journal); this package holds no presence logic of its own and never reads a
// run's start or finish time. A finished tree is exempt (UAT A-07, #1077): when
// every task in a seat's subtree, the seat included, has run, its latest run
// ended 'done' with a normal stop reason (empty, "end_turn", or "completed")
// and nothing is queued, the tree's work is over and its silence is not a
// stall. Any other idle tree still alerts, and archiving it remains the way to
// end it.
//
// It only reports; it never wakes or archives anything itself. The alert path
// journals one task.stalled row per episode, from which the follow consumer
// wakes the follower (E3). The rules are in (removed 2026-12-09, see git history)
package stall

import (
	"context"
	"sort"
	"time"

	"github.com/spacingmind/smind/internal/profiles"
	"github.com/spacingmind/smind/internal/runs/failure"
	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/tasktree"
)

// Episode is one stall: the seat and the instant its subtree last made
// meaningful progress. A seat that stalls again after new progress has a new
// Since.
type Episode struct {
	TaskID int64
	Title  string
	Since  time.Time
	// AlreadyAlerted is true when the persisted marker equals Since.
	AlreadyAlerted bool
	// Covered is true when a live ancestor seat is stalled too: the whole tree
	// is silent, so only the topmost seat alerts (the marker still shows).
	Covered bool
}

// Detect returns the stalled seats among rows (live, kind='task' tasks), in
// task id order. liveness is the progress consumer's per-task meaningful
// progress time; a subtree's activity is the newest of its tasks' liveness,
// their queued holds and their creation. n <= 0 turns detection off. A seat's
// threshold is its profile's stuck-after (override or seat-kind default), else
// n.
func Detect(rows []store.StallRow, liveness map[int64]time.Time, now time.Time, n time.Duration) []Episode {
	if n <= 0 || len(rows) == 0 {
		return nil
	}
	byID := make(map[int64]*store.StallRow, len(rows))
	for i := range rows {
		byID[rows[i].TaskID] = &rows[i]
	}
	children := make(map[int64][]int64, len(rows))
	for i := range rows {
		r := &rows[i]
		if r.ParentID != nil {
			if _, live := byID[*r.ParentID]; live {
				children[*r.ParentID] = append(children[*r.ParentID], r.TaskID)
			}
		}
	}

	// finished[id]: the task and its whole live subtree have finished their
	// work (see taskFinished).
	finished := make(map[int64]bool, len(rows))
	memo := make(map[int64]time.Time, len(rows))
	visiting := make(map[int64]bool, len(rows))
	var walk func(id int64) time.Time
	walk = func(id int64) time.Time {
		if a, ok := memo[id]; ok {
			return a
		}
		if visiting[id] { // parent cycle: do not recurse into it again
			return time.Time{}
		}
		visiting[id] = true
		r := byID[id]
		done := taskFinished(r)
		activity := r.CreatedAt
		if t, ok := liveness[id]; ok && t.After(activity) {
			activity = t
		}
		if r.QueuedHold != nil && r.QueuedHold.After(activity) {
			activity = *r.QueuedHold
		}
		for _, c := range children[id] {
			if ca := walk(c); ca.After(activity) {
				activity = ca
			}
			done = done && finished[c]
		}
		visiting[id] = false
		memo[id] = activity
		finished[id] = done
		return activity
	}
	for i := range rows {
		walk(rows[i].TaskID)
	}

	var out []Episode
	for i := range rows {
		r := &rows[i]
		if r.AncestorArchived {
			continue // a closed tree: its root was archived
		}
		if len(children[r.TaskID]) == 0 && !r.ProfileOrchestration {
			continue // not a seat
		}
		if finished[r.TaskID] {
			continue // a finished tree: its work is over, so silence is not a stall (A-07)
		}
		threshold := time.Duration(n)
		if d := profiles.StuckAfter(store.AgentProfile{Name: r.ProfileName, StuckAfterMinutes: r.ProfileStuckAfter}, threshold); d > 0 {
			threshold = d
		}
		a := memo[r.TaskID]
		if failure.IsPlanLimit(r.LatestFailureKind) && r.ProfileOnRateLimit == "wait" &&
			r.LatestFailureResetAt != nil && r.LatestFailureResetAt.After(a) {
			a = *r.LatestFailureResetAt
		}
		if now.Sub(a) < threshold {
			continue
		}
		since := a.UTC().Truncate(time.Second)
		out = append(out, Episode{
			TaskID:         r.TaskID,
			Title:          r.Title,
			Since:          since,
			AlreadyAlerted: r.StallAlertedSince != nil && r.StallAlertedSince.UTC().Truncate(time.Second).Equal(since),
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].TaskID < out[j].TaskID })
	stalled := make(map[int64]bool, len(out))
	for _, ep := range out {
		stalled[ep.TaskID] = true
	}
	for i := range out {
		seen := map[int64]bool{out[i].TaskID: true}
		for p := byID[out[i].TaskID].ParentID; p != nil; {
			if _, live := byID[*p]; !live || seen[*p] {
				break
			}
			if stalled[*p] {
				out[i].Covered = true
				break
			}
			seen[*p] = true
			p = byID[*p].ParentID
		}
	}
	return out
}

// taskFinished reports whether one task's own work is over: it has run, its
// latest run ended 'done' with a normal stop reason (empty, ACP's "end_turn",
// or Codex's "completed" -- not max_turns, max_tokens, budget_exceeded, or
// another reason to continue) and no queued prompt waits. A running latest run
// is not 'done'.
func taskFinished(r *store.StallRow) bool {
	if !r.HasRun || r.HasQueued || r.LatestStatus != string(tasktree.StateDone) {
		return false
	}
	switch r.LatestStopReason {
	case "", "end_turn", "completed":
		return true
	default:
		return false
	}
}

// Deps are the detector's collaborators; every one is required.
type Deps struct {
	Snapshot func() ([]store.StallRow, error)
	// Liveness is the progress consumer's per-task meaningful progress times:
	// the absence timer's only activity input (E6, #1275).
	Liveness func() map[int64]time.Time
	// Mark persists the alerted episode; it runs before Alert so a crash
	// between them loses at most one alert and never repeats one.
	Mark  func(taskID int64, since time.Time) error
	Alert func(ep Episode, minutes int)
	Now   func() time.Time
	// Minutes is the fallback threshold for a seat with no profile default.
	Minutes func() int
}

// Detector runs Detect over a store snapshot once per Tick.
type Detector struct{ d Deps }

// New builds a Detector.
func New(d Deps) *Detector { return &Detector{d: d} }

func (dt *Detector) episodes() ([]Episode, int) {
	m := dt.d.Minutes()
	if m <= 0 {
		return nil, m
	}
	rows, err := dt.d.Snapshot()
	if err != nil {
		return nil, m
	}
	var live map[int64]time.Time
	if dt.d.Liveness != nil {
		live = dt.d.Liveness()
	}
	return Detect(rows, live, dt.d.Now(), time.Duration(m)*time.Minute), m
}

// Tick runs one detection pass: one snapshot, no per-task queries, and an
// alert for every stalled episode not yet alerted.
func (dt *Detector) Tick() {
	eps, m := dt.episodes()
	for _, ep := range eps {
		if ep.AlreadyAlerted || ep.Covered {
			continue
		}
		if err := dt.d.Mark(ep.TaskID, ep.Since); err != nil {
			continue // keep the episode unmarked and retry next tick
		}
		dt.d.Alert(ep, m)
	}
}

// Current maps each currently stalled seat to its stalledSince, for the
// task.tree marker. It uses the same Detect as Tick so the two agree.
func (dt *Detector) Current() map[int64]time.Time {
	eps, _ := dt.episodes()
	if len(eps) == 0 {
		return nil
	}
	out := make(map[int64]time.Time, len(eps))
	for _, ep := range eps {
		out[ep.TaskID] = ep.Since
	}
	return out
}

// Run ticks every period until ctx is done.
func (dt *Detector) Run(ctx context.Context, period time.Duration) {
	t := time.NewTicker(period)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			dt.Tick()
		}
	}
}
