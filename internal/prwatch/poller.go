package prwatch

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"strings"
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
	// NotifyOwner reports test/build failures (#1421 AC3) with bounded logs,
	// or a store error that prevented safely dispatching an infrastructure rerun.
	NotifyOwner func(OwnerNotice) error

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
	var fresh []store.PRWatchEvent
	var ownerNotices []OwnerNotice
	for i := range evs {
		e := evs[i]
		var pendingNotice *OwnerNotice
		if e.Name == EvCheckFailed {
			if seen, err := p.DB.HasPRWatchEvent(w.ID, e.Fingerprint); err == nil && seen {
				// Already handled: no re-run can be pending for it.
				next.RerunAwaiting = false
				continue
			}
			var emit bool
			emit, pendingNotice = p.handleCheckFailure(ctx, prov, repo, dir, w, cur, det, &next, &e, now)
			if !emit {
				continue
			}
		}
		payload, _ := json.Marshal(e.Payload)
		row, ok, err := p.DB.InsertPRWatchEvent(store.PRWatchEvent{WatchID: w.ID, Fingerprint: e.Fingerprint, Event: e.Name, HeadSha: e.HeadSha, Payload: string(payload)}, now)
		if err != nil {
			log.Printf("prwatch %d: store event: %v", w.ID, err)
			continue
		}
		if ok {
			fresh = append(fresh, row)
			if pendingNotice != nil {
				pendingNotice.EventID = row.ID
				ownerNotices = append(ownerNotices, *pendingNotice)
			}
		}
	}
	if row, ok := p.ensureEscalation(w, cur, det, &next, terminal, now); ok {
		fresh = append(fresh, row)
	}
	enc, _ := json.Marshal(next)
	nextAt := now.Add(interval(w))
	if err := p.DB.SetPRWatchPoll(w.ID, string(enc), &nextAt, 0, "", now); err != nil {
		log.Printf("prwatch %d: save poll: %v", w.ID, err)
	}
	if p.Sink != nil && len(fresh) > 0 {
		p.Sink.Events(w, fresh)
	}
	if p.NotifyOwner != nil {
		for _, n := range ownerNotices {
			if err := p.NotifyOwner(n); err != nil {
				log.Printf("prwatch %d: notify owner: %v", w.ID, err)
			}
		}
	}
	if terminal {
		if ok, _ := p.DB.EndPRWatch(w.TaskID, store.PRWatchCompleted, now); ok && p.Sink != nil {
			w.Status = store.PRWatchCompleted
			p.Sink.Completed(w)
		}
	}
}

// ensureEscalation makes the "infra failure persisted" escalation durable: it
// is derived from stored state on every poll, not from an in-memory
// transition. While the head's checks are red, its one automatic re-run was
// already used, no re-run is pending, and no stored check_failed event for the
// head is still uncleared by a later check_passed, one escalation event is
// stored. The inbox then keeps it until the head changes or the checks go
// green (a later check_passed).
func (p *Poller) ensureEscalation(w store.PRWatch, cur forge.PR, det *forge.PRDetails, next *Snapshot, terminal bool, now time.Time) (store.PRWatchEvent, bool) {
	if terminal || cur.Checks == nil || cur.Checks.State != forge.ChecksFailure || next.RerunAwaiting {
		return store.PRWatchEvent{}, false
	}
	headCount, _, err := p.DB.CountPRWatchReruns(w.Repo, w.PRNumber, cur.HeadSha)
	if err != nil || headCount < MaxRerunsPerHead {
		return store.PRWatchEvent{}, false
	}
	stored, err := p.DB.ListPRWatchEvents(w.ID, 0)
	if err != nil {
		return store.PRWatchEvent{}, false
	}
	open, episode := false, 0
	for _, e := range stored {
		switch {
		case e.Event == EvCheckPassed:
			open = false
			episode++
		case e.Event == EvCheckFailed && e.HeadSha == cur.HeadSha:
			open = true
		}
	}
	if open {
		return store.PRWatchEvent{}, false
	}
	payload := map[string]any{
		"repo": w.Repo, "prNumber": cur.Number, "prUrl": cur.URL, "event": EvCheckFailed, "headSha": cur.HeadSha,
		"baseRef": cur.BaseRef, "mergeable": cur.Mergeable, "failedCount": cur.Checks.Failed,
		"classification": ClassInfra, "escalated": true, "escalationReason": "head_rerun_cap",
	}
	if det != nil {
		var names []string
		for _, c := range det.Checks.Items {
			if c.State == forge.CheckFailure {
				names = append(names, c.Name)
			}
		}
		payload["checks"] = clean(strings.Join(names, ", "))
	}
	enc, _ := json.Marshal(payload)
	fp := fmt.Sprintf("ghpr:%s:%d:checks:%s:escalated:%d", w.Repo, cur.Number, cur.HeadSha, episode)
	row, ok, err := p.DB.InsertPRWatchEvent(store.PRWatchEvent{WatchID: w.ID, Fingerprint: fp, Event: EvCheckFailed, HeadSha: cur.HeadSha, Payload: string(enc)}, now)
	if err != nil || !ok {
		return store.PRWatchEvent{}, false
	}
	next.HadFailure = true
	p.auditCheckDecision(w, cur.HeadSha, ClassInfra, "escalate", "head_rerun_cap:derived", 0, nil, now)
	return row, true
}

// handleCheckFailure classifies a check_failed transition as infra vs test
// (#1421), enforces the 1-per-head / 5-per-PR re-run cap, audits every
// decision, and returns whether EvCheckFailed should be stored/emitted plus
// any owner notice for a test failure.
func (p *Poller) handleCheckFailure(
	ctx context.Context,
	prov forge.Provider,
	repo forge.Repo,
	dir string,
	w store.PRWatch,
	cur forge.PR,
	det *forge.PRDetails,
	next *Snapshot,
	ev *Event,
	now time.Time,
) (bool, *OwnerNotice) {
	reserveOne := func() error { return p.reserve(repo, now, false) }
	cls := classifyChecks(ctx, prov, dir, det, reserveOne)
	checkNames := make([]string, 0, len(cls.FailedChecks))
	for _, c := range cls.FailedChecks {
		if c.Name != "" {
			checkNames = append(checkNames, c.Name)
		}
	}
	ev.Payload["classification"] = cls.Class

	if cls.Class == ClassInfra {
		emit := p.handleInfraFailure(ctx, prov, repo, dir, w, cur, cls, checkNames, next, ev, now)
		if !emit {
			return false, nil
		}
		reason, _ := ev.Payload["escalationReason"].(string)
		if reason != "store_error" {
			return true, nil
		}
		return true, &OwnerNotice{WatchID: w.ID, TaskID: w.TaskID, PRNumber: w.PRNumber, Repo: w.Repo,
			HeadSha: cur.HeadSha, Checks: checkNames, EscalationReason: reason}
	}

	// Test/build failure: never re-run; notify the owning task with the check
	// name(s) and a bounded log excerpt.
	next.RerunAwaiting = false
	var excerpt string
	if p.NotifyOwner != nil {
		excerpt = p.fetchTestLogExcerpt(ctx, prov, repo, dir, cls.FailedChecks, now)
	}
	p.auditCheckDecision(w, cur.HeadSha, ClassTest, "notify_owner", cls.Detail, 0, checkNames, now)
	if len(checkNames) > 0 {
		ev.Payload["checks"] = clean(strings.Join(checkNames, ", "))
	}
	notice := &OwnerNotice{
		WatchID:    w.ID,
		TaskID:     w.TaskID,
		PRNumber:   w.PRNumber,
		Repo:       w.Repo,
		HeadSha:    cur.HeadSha,
		Checks:     checkNames,
		FailedStep: cls.FailedStep,
		LogExcerpt: excerpt,
	}
	return true, notice
}

func (p *Poller) handleInfraFailure(
	ctx context.Context,
	prov forge.Provider,
	repo forge.Repo,
	dir string,
	w store.PRWatch,
	cur forge.PR,
	cls CheckClassification,
	checkNames []string,
	next *Snapshot,
	ev *Event,
	now time.Time,
) bool {
	headCount, prCount, err := p.DB.CountPRWatchReruns(w.Repo, w.PRNumber, cur.HeadSha)
	if err != nil {
		log.Printf("prwatch %d: count reruns: %v", w.ID, err)
		next.RerunAwaiting = false
		ev.Payload["escalated"] = true
		ev.Payload["escalationReason"] = "store_error"
		p.auditCheckDecision(w, cur.HeadSha, ClassInfra, "escalate", "store_error:"+cls.Detail, 0, checkNames, now)
		return true
	}
	if headCount >= MaxRerunsPerHead {
		next.RerunAwaiting = false
		ev.Payload["escalated"] = true
		ev.Payload["escalationReason"] = "head_rerun_cap"
		p.auditCheckDecision(w, cur.HeadSha, ClassInfra, "escalate", fmt.Sprintf("head_rerun_cap(%d/%d):%s", headCount, MaxRerunsPerHead, cls.Detail), 0, checkNames, now)
		return true
	}
	if prCount >= MaxRerunsPerPR {
		next.RerunAwaiting = false
		ev.Payload["escalated"] = true
		ev.Payload["escalationReason"] = "pr_rerun_cap"
		p.auditCheckDecision(w, cur.HeadSha, ClassInfra, "escalate", fmt.Sprintf("pr_rerun_cap(%d/%d):%s", prCount, MaxRerunsPerPR, cls.Detail), 0, checkNames, now)
		return true
	}
	rerunner, ok := prov.(forge.WorkflowRerunner)
	if !ok || len(cls.RerunRunIDs) == 0 {
		reason := "no_run_id"
		if !ok {
			reason = "rerun_unsupported"
		}
		next.RerunAwaiting = false
		ev.Payload["escalated"] = true
		ev.Payload["escalationReason"] = reason
		p.auditCheckDecision(w, cur.HeadSha, ClassInfra, "escalate", reason+":"+cls.Detail, 0, checkNames, now)
		return true
	}

	// Consume the allowance before any remote side effect. A crash after this
	// insert may leave an undispatched claim, but can never grant a second run.
	claimID, err := p.DB.RecordPRWatchRerun(store.PRWatchRerun{
		WatchID: w.ID, Repo: w.Repo, PRNumber: w.PRNumber, HeadSha: cur.HeadSha,
		RunID: cls.RerunRunIDs[0], Reason: "dispatch_claimed:" + cls.Detail,
	}, now)
	if err != nil {
		log.Printf("prwatch %d: claim rerun: %v", w.ID, err)
		next.RerunAwaiting = false
		ev.Payload["escalated"] = true
		ev.Payload["escalationReason"] = "store_error"
		p.auditCheckDecision(w, cur.HeadSha, ClassInfra, "escalate", "store_error:"+cls.Detail, 0, checkNames, now)
		return true
	}
	var succeededRunID int64
	var failedRunIDs []string
	for _, runID := range cls.RerunRunIDs {
		if err := p.reserve(repo, now, false); err != nil {
			log.Printf("prwatch %d: reserve rerun %d: %v", w.ID, runID, err)
			failedRunIDs = append(failedRunIDs, fmt.Sprint(runID))
			continue
		}
		cctx, cancel := context.WithTimeout(ctx, callTimeout)
		rerr := rerunner.RerunFailed(cctx, dir, runID)
		cancel()
		if rerr != nil {
			log.Printf("prwatch %d: rerun %d: %v", w.ID, runID, rerr)
			failedRunIDs = append(failedRunIDs, fmt.Sprint(runID))
			continue
		}
		if succeededRunID == 0 {
			succeededRunID = runID
		}
	}
	result := "dispatched:" + cls.Detail
	if len(failedRunIDs) > 0 {
		result = "dispatch_failed_runs=" + strings.Join(failedRunIDs, ",") + ":" + cls.Detail
	}
	if err := p.DB.SetPRWatchRerunResult(claimID, result); err != nil {
		// The claim remains consumed even when recording the outcome fails.
		log.Printf("prwatch %d: record rerun result: %v", w.ID, err)
	}
	if succeededRunID == 0 {
		next.RerunAwaiting = false
		ev.Payload["escalated"] = true
		ev.Payload["escalationReason"] = "rerun_failed"
		p.auditCheckDecision(w, cur.HeadSha, ClassInfra, "rerun_failed", cls.Detail, cls.RerunRunIDs[0], checkNames, now)
		return true
	}

	next.RerunAwaiting = true
	p.auditCheckDecision(w, cur.HeadSha, ClassInfra, "rerun", cls.Detail, succeededRunID, checkNames, now)
	return false
}

func (p *Poller) fetchTestLogExcerpt(ctx context.Context, prov forge.Provider, repo forge.Repo, dir string, checks []forge.CheckItem, now time.Time) string {
	for _, c := range checks {
		runID, jobID, ok := forge.ParseCheckID(c.ID)
		if !ok {
			continue
		}
		if err := p.reserve(repo, now, false); err != nil {
			return ""
		}
		cctx, cancel := context.WithTimeout(ctx, callTimeout)
		raw, err := prov.CheckLog(cctx, dir, runID, jobID)
		cancel()
		if err != nil {
			log.Printf("prwatch: check log run=%d job=%d: %v", runID, jobID, err)
			return ""
		}
		return boundLogExcerpt(raw)
	}
	return ""
}

func (p *Poller) auditCheckDecision(w store.PRWatch, headSha, class, action, detail string, runID int64, checks []string, now time.Time) {
	sha := headSha
	if len(sha) > 12 {
		sha = sha[:12]
	}
	parts := []string{
		fmt.Sprintf("pr=#%d", w.PRNumber),
		"head=" + sha,
		"class=" + class,
		"action=" + action,
	}
	if runID > 0 {
		parts = append(parts, fmt.Sprintf("runId=%d", runID))
	}
	if len(checks) > 0 {
		parts = append(parts, "checks="+clean(strings.Join(checks, ",")))
	}
	if detail != "" {
		parts = append(parts, "detail="+clean(detail))
	}
	if _, err := p.DB.AppendTaskAudit(store.TaskAuditRow{
		TaskID:    w.TaskID,
		Kind:      AuditKindCheckFailure,
		Reason:    strings.Join(parts, " "),
		CreatedAt: now,
	}); err != nil {
		log.Printf("prwatch %d: audit: %v", w.ID, err)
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
