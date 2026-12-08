package prwatch

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"sync"
	"time"

	"github.com/spacingmind/smind/internal/forge"
	"github.com/spacingmind/smind/internal/store"
)

const (
	// WatchHourlyCalls is the share of a host's 240 hourly forge calls the PR
	// watches may use: their own lane beside gitstate and the automations.
	WatchHourlyCalls    = 30
	hostHourlyCalls     = 240
	prwatchLedgerPrefix = "prwatch:"
	repoFloor           = 15 * time.Second
	rateLimitBackoff    = 10 * time.Minute
	maxBackoff          = 5 * time.Minute
	// DefaultPollMinutes is the default cadence of a watch; the floor is 2.
	DefaultPollMinutes = 5
	MinPollMinutes     = 2
	callTimeout        = 30 * time.Second
	repoCacheTTL       = time.Hour
	authRecheck        = 5 * time.Minute
)

// Sink receives the events a poll recorded (ids and enums only).
type Sink interface {
	// Events is called once per watch per poll with every fresh event, oldest
	// first, after they were stored. Coalescing is the caller's job.
	Events(w store.PRWatch, evs []store.PRWatchEvent)
	// Completed is called when the PR merged or closed and the watch ended.
	Completed(w store.PRWatch)
}

// Poller is the watch poller: Tick is unit-tested with a fake clock, Run is the
// thin ticker the daemon starts. It is the only forge caller for watches.
type Poller struct {
	DB       *store.Store
	Provider func() forge.Provider
	Now      func() time.Time
	Sink     Sink

	mu        sync.Mutex
	floor     map[string]time.Time // host/repo -> last list call
	repos     map[int64]cachedRepo // workspace -> repo
	suspended map[string]time.Time // host -> last status recheck
	inflight  map[string]bool
}

type cachedRepo struct {
	repo forge.Repo
	at   time.Time
}

func (p *Poller) now() time.Time {
	if p.Now != nil {
		return p.Now()
	}
	return time.Now()
}

// Run ticks every period until ctx is done.
func (p *Poller) Run(ctx context.Context, period time.Duration) {
	t := time.NewTicker(period)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			p.Tick(ctx)
		}
	}
}

func interval(w store.PRWatch) time.Duration {
	m := w.PollMinutes
	if m < MinPollMinutes {
		m = DefaultPollMinutes
	}
	return time.Duration(m) * time.Minute
}

func decode(w store.PRWatch) *Snapshot {
	if w.Observed == "" {
		return nil
	}
	var s Snapshot
	if json.Unmarshal([]byte(w.Observed), &s) != nil {
		return nil
	}
	return &s
}

// Tick polls every due watch: zero watches means zero calls, one list call per
// repo, the details call only for a PR whose list row changed.
func (p *Poller) Tick(ctx context.Context) {
	now := p.now().UTC()
	watches, err := p.DB.ListPRWatches(true)
	if err != nil {
		log.Printf("prwatch: list: %v", err)
		return
	}
	var due []store.PRWatch
	for _, w := range watches {
		// A watch ends with its task: a follow-up needs the worktree.
		if t, err := p.DB.GetTask(w.TaskID); err != nil || t.ArchivedAt != nil {
			_, _ = p.DB.EndPRWatch(w.TaskID, store.PRWatchEnded, now)
			continue
		}
		if w.NextAllowedAt != nil && now.Before(*w.NextAllowedAt) {
			continue
		}
		due = append(due, w)
	}
	if len(due) == 0 {
		return
	}
	prov := p.provider()
	if prov == nil {
		return
	}
	type group struct {
		repo    forge.Repo
		dir     string
		watches []store.PRWatch
	}
	groups := map[string]*group{}
	var order []string
	for _, w := range due {
		ws, err := p.DB.GetWorkspace(w.WorkspaceID)
		if err != nil {
			p.fail(w, now, "workspace_missing", 0)
			continue
		}
		repo, err := p.repoOf(ctx, prov, w.WorkspaceID, ws.Path, now)
		if err != nil {
			p.fail(w, now, errCode(err), 0)
			continue
		}
		key := repo.Host + "/" + repo.NameWithOwner
		g := groups[key]
		if g == nil {
			g = &group{repo: repo, dir: ws.Path}
			groups[key] = g
			order = append(order, key)
		}
		g.watches = append(g.watches, w)
	}
	for _, key := range order {
		g := groups[key]
		p.pollRepo(ctx, prov, g.repo, g.dir, g.watches, now)
	}
}

func (p *Poller) provider() forge.Provider {
	if p.Provider == nil {
		return nil
	}
	return p.Provider()
}

func errCode(err error) string {
	var fe *forge.Error
	if errors.As(err, &fe) {
		return fe.Code
	}
	return forge.CodeError
}

func (p *Poller) repoOf(ctx context.Context, prov forge.Provider, ws int64, dir string, now time.Time) (forge.Repo, error) {
	p.mu.Lock()
	if c, ok := p.repos[ws]; ok && now.Sub(c.at) < repoCacheTTL {
		p.mu.Unlock()
		return c.repo, nil
	}
	p.mu.Unlock()
	cctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	repo, err := prov.Repo(cctx, dir)
	if err != nil {
		return forge.Repo{}, err
	}
	p.mu.Lock()
	if p.repos == nil {
		p.repos = map[int64]cachedRepo{}
	}
	p.repos[ws] = cachedRepo{repo: repo, at: now}
	p.mu.Unlock()
	return repo, nil
}

// deferred is a call that must wait: not a failure, no counter bump.
type deferred struct{ until time.Time }

func (d *deferred) Error() string { return "deferred until " + d.until.Format(time.RFC3339) }

// reserve books one forge call on the prwatch lane and the host ledger. A
// list call (floor true) also honours the 15 s per-repo floor.
func (p *Poller) reserve(repo forge.Repo, now time.Time, floor bool) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.floor == nil {
		p.floor = map[string]time.Time{}
	}
	key := repo.Host + "/" + repo.NameWithOwner
	if floor {
		if last, ok := p.floor[key]; ok && now.Sub(last) < repoFloor {
			return &deferred{until: last.Add(repoFloor)}
		}
	}
	lanes := []struct {
		ledger string
		cap    int
	}{{prwatchLedgerPrefix + repo.Host, WatchHourlyCalls}, {repo.Host, hostHourlyCalls}}
	for _, l := range lanes {
		calls, start, err := p.DB.GetForgeBudget(l.ledger, now)
		if err != nil {
			return err
		}
		if calls >= l.cap && now.Sub(start) < time.Hour {
			return &deferred{until: start.Add(time.Hour)}
		}
	}
	for _, l := range lanes {
		if _, err := p.DB.AddForgeCalls(l.ledger, 1, now); err != nil {
			return err
		}
	}
	if floor {
		p.floor[key] = now
	}
	return nil
}

func (p *Poller) pollRepo(ctx context.Context, prov forge.Provider, repo forge.Repo, dir string, ws []store.PRWatch, now time.Time) {
	key := repo.Host + "/" + repo.NameWithOwner
	p.mu.Lock()
	if p.inflight == nil {
		p.inflight = map[string]bool{}
	}
	if p.inflight[key] {
		p.mu.Unlock()
		return
	}
	p.inflight[key] = true
	last, wasSuspended := p.suspended[repo.Host]
	p.mu.Unlock()
	defer func() {
		p.mu.Lock()
		delete(p.inflight, key)
		p.mu.Unlock()
	}()

	if wasSuspended {
		// forge_unauthenticated suspended the host: only forge.status (no
		// forge API call) may lift it.
		if now.Sub(last) < authRecheck {
			p.deferAll(ws, now, last.Add(authRecheck), forge.CodeUnauthenticated)
			return
		}
		st, err := prov.Status(ctx)
		p.mu.Lock()
		if err == nil && st.Authenticated(repo.Host) {
			delete(p.suspended, repo.Host)
		} else {
			p.suspended[repo.Host] = now
		}
		still := p.suspended[repo.Host]
		p.mu.Unlock()
		if !still.IsZero() {
			p.deferAll(ws, now, now.Add(authRecheck), forge.CodeUnauthenticated)
			return
		}
	}

	if err := p.reserve(repo, now, true); err != nil {
		p.handleCallErr(repo, ws, err, now)
		return
	}
	cctx, cancel := context.WithTimeout(ctx, callTimeout)
	open, err := prov.OpenPRs(cctx, dir)
	cancel()
	if err != nil {
		p.handleCallErr(repo, ws, err, now)
		return
	}
	byNumber := make(map[int]forge.PR, len(open))
	for _, pr := range open {
		byNumber[pr.Number] = pr
	}
	for _, w := range ws {
		cur, found := byNumber[w.PRNumber]
		if !found {
			// Gone from the open list: one final PR call tells merged from closed.
			if err := p.reserve(repo, now, false); err != nil {
				p.handleCallErr(repo, []store.PRWatch{w}, err, now)
				continue
			}
			cctx, cancel := context.WithTimeout(ctx, callTimeout)
			pr, err := prov.PR(cctx, dir, w.PRNumber)
			cancel()
			if err != nil {
				p.handleCallErr(repo, []store.PRWatch{w}, err, now)
				continue
			}
			cur = pr
		}
		p.observe(ctx, prov, repo, dir, w, cur, now)
	}
}

func (p *Poller) observe(ctx context.Context, prov forge.Provider, repo forge.Repo, dir string, w store.PRWatch, cur forge.PR, now time.Time) {
	prev := decode(w)
	var det *forge.PRDetails
	terminal := cur.State == forge.PRStateMerged || cur.State == forge.PRStateClosed
	if !terminal && coarseChanged(prev, cur) {
		// The details payload is two gh calls (the view and the GraphQL
		// threads): both are booked.
		for i := 0; i < 2; i++ {
			if err := p.reserve(repo, now, false); err != nil {
				p.handleCallErr(repo, []store.PRWatch{w}, err, now)
				return
			}
		}
		cctx, cancel := context.WithTimeout(ctx, callTimeout)
		d, err := prov.PRDetails(cctx, dir, w.PRNumber)
		cancel()
		if err != nil {
			p.handleCallErr(repo, []store.PRWatch{w}, err, now)
			return
		}
		det = &d
	}
	next, evs := MapEvents(repo.NameWithOwner, prev, cur, det)
	enc, _ := json.Marshal(next)
	var fresh []store.PRWatchEvent
	for _, e := range evs {
		payload, _ := json.Marshal(e.Payload)
		row, ok, err := p.DB.InsertPRWatchEvent(store.PRWatchEvent{WatchID: w.ID, Fingerprint: e.Fingerprint, Event: e.Name, HeadSha: e.HeadSha, Payload: string(payload)}, now)
		if err != nil {
			log.Printf("prwatch %d: store event: %v", w.ID, err)
			continue
		}
		if ok {
			fresh = append(fresh, row)
		}
	}
	nextAt := now.Add(interval(w))
	if err := p.DB.SetPRWatchPoll(w.ID, string(enc), &nextAt, 0, "", now); err != nil {
		log.Printf("prwatch %d: save poll: %v", w.ID, err)
	}
	if p.Sink != nil && len(fresh) > 0 {
		p.Sink.Events(w, fresh)
	}
	if terminal {
		if ok, _ := p.DB.EndPRWatch(w.TaskID, store.PRWatchCompleted, now); ok && p.Sink != nil {
			w.Status = store.PRWatchCompleted
			p.Sink.Completed(w)
		}
	}
}

func (p *Poller) deferAll(ws []store.PRWatch, now, until time.Time, code string) {
	for _, w := range ws {
		u := until.UTC()
		_ = p.DB.SetPRWatchPoll(w.ID, "", &u, w.ConsecutiveFailures, code, now)
	}
}

// handleCallErr applies the budget lane's error rules: a deferral waits, a
// rate limit backs off at least ten minutes, forge_unauthenticated suspends
// the host, anything else doubles the backoff up to five minutes.
func (p *Poller) handleCallErr(repo forge.Repo, ws []store.PRWatch, err error, now time.Time) {
	var d *deferred
	if errors.As(err, &d) {
		p.deferAll(ws, now, d.until, "")
		return
	}
	code := errCode(err)
	switch code {
	case forge.CodeRateLimited:
		p.deferAll(ws, now, now.Add(rateLimitBackoff), code)
		return
	case forge.CodeUnauthenticated:
		p.mu.Lock()
		if p.suspended == nil {
			p.suspended = map[string]time.Time{}
		}
		p.suspended[repo.Host] = now
		p.mu.Unlock()
		p.deferAll(ws, now, now.Add(authRecheck), code)
		return
	}
	for _, w := range ws {
		p.fail(w, now, code, 0)
	}
}

func (p *Poller) fail(w store.PRWatch, now time.Time, code string, _ int) {
	fails := w.ConsecutiveFailures + 1
	back := interval(w) << min(fails, 6)
	if back > maxBackoff {
		back = maxBackoff
	}
	if back < time.Minute {
		back = time.Minute
	}
	until := now.Add(back)
	_ = p.DB.SetPRWatchPoll(w.ID, "", &until, fails, code, now)
}
