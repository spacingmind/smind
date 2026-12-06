package quota

import (
	"log"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/spacingmind/smind/internal/crash"
	"github.com/spacingmind/smind/internal/store"
)

// Passive is the real implementation behind the Observer and CooldownSource
// contracts (ADR-0028 §7, D14). It turns the upstream responses the proxy
// already receives into
//
//   - a routing signal: a declared hard rejection starts a persisted cooldown,
//     read through Cooldown (Poller.Cooldown answers from it);
//   - a display-only observation of the rate-limit headers, read through
//     Observed and never by Cooldown or any routing code.
//
// It makes zero network calls: it holds a narrow store view and nothing that
// can reach a usage endpoint. A fetched report never touches it; a cooldown
// ends only with time, or with ClearCooldown (credential changed).

var (
	_ Observer       = (*Passive)(nil)
	_ CooldownSource = (*Passive)(nil)
)

const (
	passiveProvider = "anthropic"

	// passiveMaxScoped bounds the model-keyed entries (cooldown rows and
	// bare-429 back-offs) kept per account: the model comes from the client's
	// request body, so it must not grow memory without limit. The account-wide
	// row does not count against it.
	passiveMaxScoped = 64
	// passiveMaxModelLen: a longer model is treated as unknown.
	passiveMaxModelLen = 128
	// passiveMaxLevel is the fallback level whose duration already hits the
	// 30 min cap (FallbackDuration(6) = 30 min).
	passiveMaxLevel = 6
	// passiveObsMinInterval is the minimum time between two observation
	// writes for one account, unless the verdict changes.
	passiveObsMinInterval = 60 * time.Second
	// passiveLoadRetry is how long a failed read of an account's persisted
	// cooldowns is not retried, so an unhealthy store costs one read and one log
	// line per window instead of one per Cooldown call.
	passiveLoadRetry = 5 * time.Second
	// passiveNotifyInterval is the minimum time between two onChange calls for
	// an observation change of one account, unless the verdict flips, so a
	// stream of utilization changes cannot flood the event bus. Cooldown
	// changes are never throttled.
	passiveNotifyInterval = 5 * time.Second
)

// PassiveStore is the narrow store view Passive needs, so tests can inject a
// slow or failing store. *store.Store satisfies it.
type PassiveStore interface {
	SaveQuotaCooldown(store.QuotaCooldown) error
	ListQuotaCooldowns(accountID int64) ([]store.QuotaCooldown, error)
	DeleteQuotaCooldowns(accountID int64) error
	DeleteQuotaCooldown(accountID int64, scopeModel string) error
	ReplaceQuotaSnapshot(store.QuotaSnapshot) (store.QuotaSnapshot, error)
	GetLatestQuotaSnapshotKind(accountID int64, kind string) (store.QuotaSnapshot, bool, error)
}

var _ PassiveStore = (*store.Store)(nil)

// PassiveOption configures a Passive.
type PassiveOption func(*Passive)

// WithPassiveEnabled turns the observer on or off (default on). Off, every
// method is a no-op that never touches the store.
func WithPassiveEnabled(enabled bool) PassiveOption { return func(p *Passive) { p.enabled = enabled } }

// WithPassiveClock injects the clock used when a Response has no At (tests).
func WithPassiveClock(now func() time.Time) PassiveOption { return func(p *Passive) { p.clock = now } }

// WithPassiveAfterFunc injects the timer behind the trailing observation
// notification (tests): it must run f once after d, and the returned stop must
// cancel it (reporting whether it did). The default is time.AfterFunc.
func WithPassiveAfterFunc(after func(d time.Duration, f func()) (stop func() bool)) PassiveOption {
	return func(p *Passive) { p.after = after }
}

// WithPassiveGrace injects the grace source added to a cooldown end (tests).
func WithPassiveGrace(g GraceFunc) PassiveOption { return func(p *Passive) { p.grace = g } }

// WithPassiveOnChange registers a callback invoked, outside every lock, when a
// cooldown starts, is extended or is cleared (ClearCooldown), or when the
// parsed observation changed in a way that is worth telling a surface: the
// verdict flipped, or at most once per passiveNotifyInterval per account (a
// change swallowed by that throttle is delivered once, when the interval is
// over, even if no further response arrives). It must not block. It is NOT
// invoked when a cooldown ends: that is time-based, so a caller that shows
// cooldown state must schedule its own refresh for Cooldown.Until.
func WithPassiveOnChange(fn func(accountID int64)) PassiveOption {
	return func(p *Passive) { p.onChange = fn }
}

// cooldownRow is one cooldown entry: credential-wide (scope "") or one model.
type cooldownRow struct {
	until      time.Time
	reason     CooldownReason
	level      int
	window     string // Rejection.Window of the rejection that set it; display only
	observedAt time.Time
}

// cooldownKey addresses a persisted cooldown row.
type cooldownKey struct {
	account int64
	scope   string // "" credential-wide, else the lower-cased model
}

// passiveAcct is the per-account state. mu guards every field; it is held only
// for memory work, never across a store call.
type passiveAcct struct {
	mu sync.Mutex

	// gen is bumped by ClearCooldown; a write that started under an older
	// generation is skipped or undone.
	gen uint64
	// loaded: the persisted rows were merged into rows (or the account was
	// cleared). A failed read leaves it false; see loadRetryAt.
	loaded bool
	// loadRetryAt: a failed read is not retried before this time (zero = no
	// failure pending).
	loadRetryAt time.Time
	// resetPending: a non-rejected response arrived before the persisted rows
	// were loaded, so their fallback level must be reset when they are.
	resetPending bool
	resetAt      time.Time

	rows    map[string]cooldownRow // scope -> row
	backoff map[string]time.Time   // lower-cased model -> end of a bare-429 back-off (memory only)
	failed  map[string]struct{}    // scopes whose last write failed; retried with the next write

	// Observation (display only).
	obs                 *Observation
	obsLoaded           bool
	obsLoadRetryAt      time.Time    // a failed snapshot read is not retried before this time
	obsPending          *Observation // handed to the writer, not yet written
	obsPersisted        *Observation // last observation queued for writing; nil = unknown
	obsPersistedVerdict string
	obsLastWrite        time.Time
	obsNotifyAt         time.Time // last onChange for an observation change (throttle)
	// obsNotifyDirty: an observation change was swallowed by the throttle and
	// not delivered yet; obsNotifyStop cancels the timer that will deliver it
	// (nil = none armed).
	obsNotifyDirty bool
	obsNotifyStop  func() bool
}

func newPassiveAcct() *passiveAcct {
	return &passiveAcct{
		rows:    map[string]cooldownRow{},
		backoff: map[string]time.Time{},
		failed:  map[string]struct{}{},
	}
}

// Passive implements Observer and CooldownSource. See the file comment.
type Passive struct {
	store    PassiveStore
	enabled  bool
	clock    func() time.Time
	grace    GraceFunc
	onChange func(accountID int64)
	after    func(d time.Duration, f func()) (stop func() bool)

	mu    sync.RWMutex // guards accts only
	accts map[int64]*passiveAcct

	// Async writer. wmu guards the dirty sets and the lifecycle flags; it is
	// taken while holding an account lock (never the other way round).
	wmu      sync.Mutex
	dirtyCD  map[cooldownKey]struct{}
	dirtyObs map[int64]struct{}
	started  bool
	closed   bool
	busy     bool          // the writer holds a batch it has not finished (tests wait on it)
	wake     chan struct{} // cap 1
	stop     chan struct{}
	done     chan struct{}

	// unnamedModelOnly counts model-scoped (overage-only or 7d_oi) rejections not recorded because the
	// request's model is unknown (tests).
	unnamedModelOnly atomic.Int64
}

// NewPassive builds a Passive over s. It starts no goroutine until the first
// write is queued.
func NewPassive(s PassiveStore, opts ...PassiveOption) *Passive {
	p := &Passive{
		store:   s,
		enabled: true,
		clock:   time.Now,
		grace:   DefaultGrace,
		after: func(d time.Duration, f func()) func() bool {
			return time.AfterFunc(d, f).Stop
		},
		accts:    map[int64]*passiveAcct{},
		dirtyCD:  map[cooldownKey]struct{}{},
		dirtyObs: map[int64]struct{}{},
		wake:     make(chan struct{}, 1),
		stop:     make(chan struct{}),
		done:     make(chan struct{}),
	}
	for _, o := range opts {
		o(p)
	}
	return p
}

func (p *Passive) acct(id int64) *passiveAcct {
	p.mu.RLock()
	a := p.accts[id]
	p.mu.RUnlock()
	if a != nil {
		return a
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if a = p.accts[id]; a == nil {
		a = newPassiveAcct()
		p.accts[id] = a
	}
	return a
}

// normalizeModel is the cooldown key of a model: lower-cased and trimmed, ""
// when unknown, absurdly long or not printable ASCII (0x20..0x7e). The model
// comes from the client's request body and ends up in a store column and in
// Cooldown.Model, so anything else counts as an unknown model.
func normalizeModel(m string) string {
	m = strings.ToLower(strings.TrimSpace(m))
	if len(m) > passiveMaxModelLen {
		return ""
	}
	for i := 0; i < len(m); i++ {
		if m[i] < 0x20 || m[i] > 0x7e {
			return ""
		}
	}
	return m
}

// Observe implements Observer. It parses the header synchronously, updates
// memory so the very next Cooldown sees a new cooldown, queues persistence and
// returns; it never waits for the store. The one exception is a declared
// rejection on an account whose persisted rows were not read yet: it reads them
// once, to continue the fallback level and to never shorten a persisted
// cooldown. See reject.
func (p *Passive) Observe(r Response) {
	if !p.enabled || r.Provider != passiveProvider {
		return
	}
	at := r.At
	if at.IsZero() {
		at = p.clock()
	}
	rej := ClassifyRejection(r.Status, r.Header)
	model := normalizeModel(r.Model)
	obs, hasObs := ParseAnthropicObservation(r.Header, at)

	a := p.acct(r.AccountID)
	changed := false
	if rej.Rejected {
		changed = p.reject(r, a, rej, model, at)
	} else {
		var backoff time.Duration
		var ok bool
		if r.Status == 429 {
			backoff, ok = RetryAfterBackoff(r.Header, at)
		}
		p.notRejected(r.AccountID, a, model, at, backoff, ok)
	}
	if hasObs && p.observe(r.AccountID, a, obs, at) {
		changed = true
	}
	if fn := p.onChange; changed && fn != nil {
		fn(r.AccountID)
	}
}

// SetOnChange registers (or, with nil, removes) the callback described at
// WithPassiveOnChange. Like Poller.SetOnFetch it is not safe to call while
// the Passive is serving: set it once, before the first Observe, so the
// callback is read without a lock.
func (p *Passive) SetOnChange(fn func(accountID int64)) { p.onChange = fn }

// SetEnabled updates the passive observer's enabled flag live.
func (p *Passive) SetEnabled(enabled bool) { p.enabled = enabled }

// reject starts or extends a cooldown for a declared rejection. It reports
// whether a cooldown changed.
func (p *Passive) reject(r Response, a *passiveAcct, rej Rejection, model string, at time.Time) bool {
	scope := ""
	if rej.ModelOnly {
		if model == "" {
			// Fail open: never park a whole account for a model we cannot name.
			p.unnamedModelOnly.Add(1)
			return false
		}
		scope = model
	}
	deadline, window, hasDeadline := RejectionDeadlineWindow(r.Header, at, rej)
	var grace time.Duration
	if hasDeadline {
		grace = p.grace()
	}
	// Merge the persisted rows first, on both branches, so a rejection right
	// after a restart neither restarts the fallback level nor shortens a
	// persisted cooldown. This is the one place Observe can wait for the store,
	// and only on the first rejection of an account whose rows were never loaded
	// (the router's Cooldown() normally loads them before any request is sent,
	// so this is a no-op there; it bites when accountUsage.routing is off or an
	// earlier load failed). It is bounded by the store's busy timeout.
	p.ensureLoaded(r.AccountID, a)

	a.mu.Lock()
	defer a.mu.Unlock()
	cur, have := a.rows[scope]
	active := have && cur.until.After(at)

	var next cooldownRow
	if hasDeadline {
		next = cooldownRow{until: CooldownEnd(deadline, at, grace), reason: ReasonRejected, window: window}
	} else {
		if active {
			// A second rejection while a cooldown runs must not escalate.
			return false
		}
		level := 1
		if have {
			level = min(cur.level+1, passiveMaxLevel)
		}
		next = cooldownRow{until: at.Add(FallbackDuration(level)), reason: ReasonFallback, level: level, window: rej.Window}
	}
	if active && !next.until.After(cur.until) {
		return false // never shorten
	}
	if !have && !a.roomForLocked(scope, at) {
		return false
	}
	next.observedAt = at
	a.rows[scope] = next
	p.markCooldownLocked(r.AccountID, a, scope)
	return true
}

// notRejected handles every response that is not a declared rejection: a bare
// 429 with Retry-After records a transient in-memory back-off, and any such
// response resets the fallback level without touching an active cooldown.
func (p *Passive) notRejected(id int64, a *passiveAcct, model string, at time.Time, backoff time.Duration, hasBackoff bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if hasBackoff && model != "" {
		until := at.Add(backoff)
		cur, have := a.backoff[model]
		if !have || until.After(cur) {
			if !have {
				a.pruneBackoffLocked(at)
			}
			if have || len(a.backoff) < passiveMaxScoped {
				a.backoff[model] = until
			}
		}
	}
	if !a.loaded {
		a.resetPending, a.resetAt = true, at
	}
	for scope, row := range a.rows {
		if row.level == 0 {
			continue
		}
		row.level = 0
		if row.until.After(at) {
			a.rows[scope] = row
		} else {
			delete(a.rows, scope)
		}
		p.markCooldownLocked(id, a, scope)
	}
}

// modelRowsLocked counts the model-scoped rows; the account-wide row does not
// count against passiveMaxScoped. a.mu must be held.
func (a *passiveAcct) modelRowsLocked() int {
	n := len(a.rows)
	if _, ok := a.rows[""]; ok {
		n--
	}
	return n
}

// roomForLocked reports whether a row for scope (not yet in rows) fits,
// dropping expired rows that carry no level when it does not at first. The
// account-wide row always fits. a.mu must be held.
func (a *passiveAcct) roomForLocked(scope string, now time.Time) bool {
	if scope == "" || a.modelRowsLocked() < passiveMaxScoped {
		return true
	}
	for s, row := range a.rows {
		if row.level == 0 && !row.until.After(now) {
			delete(a.rows, s)
		}
	}
	return a.modelRowsLocked() < passiveMaxScoped
}

func (a *passiveAcct) pruneBackoffLocked(now time.Time) {
	for m, until := range a.backoff {
		if !until.After(now) {
			delete(a.backoff, m)
		}
	}
}

// Cooldown implements CooldownSource. It answers the applicable entry with the
// latest end among the credential-wide row, the row of model and the bare-429
// back-off of model; entries that ended by now are ignored and an end beyond
// now+MaxCooldown (a clock jump) is clamped. It never makes a request; its only
// store access is reading the account's persisted rows once.
func (p *Passive) Cooldown(accountID int64, model string, now time.Time) (Cooldown, bool) {
	if !p.enabled {
		return Cooldown{}, false
	}
	a := p.acct(accountID)
	p.ensureLoaded(accountID, a)
	m := normalizeModel(model)

	a.mu.Lock()
	defer a.mu.Unlock()
	limit := now.Add(MaxCooldown)
	var best Cooldown
	found := false
	consider := func(c Cooldown) {
		if !c.Until.After(now) {
			return
		}
		if c.Until.After(limit) {
			c.Until = limit
		}
		if !found || c.Until.After(best.Until) {
			best, found = c, true
		}
	}
	if row, ok := a.rows[""]; ok {
		consider(Cooldown{Until: row.until, Scope: CooldownAccount, Reason: row.reason, Level: row.level, Window: row.window})
	}
	if m != "" {
		if row, ok := a.rows[m]; ok {
			consider(Cooldown{Until: row.until, Scope: CooldownModel, Model: m, Reason: row.reason, Level: row.level, Window: row.window})
		}
		if until, ok := a.backoff[m]; ok {
			consider(Cooldown{Until: until, Scope: CooldownModel, Model: m, Reason: ReasonBackoff})
		}
	}
	return best, found
}

// Active lists the account's un-expired rate-limit cooldowns for display: the
// account-wide one first, then the model-scoped ones, latest end first. Bare-429
// back-offs (transient) are left out. Like Cooldown it answers from memory
// after reading the persisted rows once (sharing Cooldown's negative cache on a
// failed read), clamps an end beyond now+MaxCooldown and never makes a request.
// It starts no cooldown and changes no end; the only write it can cause is the
// one that reading the persisted rows may queue, a level reset or the removal of
// an expired row that a non-rejected response made obsolete (mergeStoredLocked).
// Disabled, it answers nil.
func (p *Passive) Active(accountID int64, now time.Time) []Cooldown {
	if !p.enabled {
		return nil
	}
	a := p.acct(accountID)
	p.ensureLoaded(accountID, a)

	a.mu.Lock()
	defer a.mu.Unlock()
	limit := now.Add(MaxCooldown)
	var wide []Cooldown
	var scoped []Cooldown
	for scope, row := range a.rows {
		if !row.until.After(now) {
			continue
		}
		c := Cooldown{Until: row.until, Scope: CooldownAccount, Reason: row.reason, Level: row.level, Window: row.window}
		if c.Until.After(limit) {
			c.Until = limit
		}
		if scope == "" {
			wide = append(wide, c)
			continue
		}
		c.Scope, c.Model = CooldownModel, scope
		scoped = append(scoped, c)
	}
	sort.Slice(scoped, func(i, j int) bool {
		if !scoped[i].Until.Equal(scoped[j].Until) {
			return scoped[i].Until.After(scoped[j].Until)
		}
		return scoped[i].Model < scoped[j].Model
	})
	return append(wide, scoped...)
}

// ensureLoaded merges the account's persisted rows into memory, once. A read
// error is negative-cached for passiveLoadRetry (the answer comes from memory
// only meanwhile), then retried. The store read happens without any lock held.
func (p *Passive) ensureLoaded(id int64, a *passiveAcct) {
	now := p.clock()
	a.mu.Lock()
	skip := a.loaded || now.Before(a.loadRetryAt)
	a.mu.Unlock()
	if skip {
		return
	}
	rows, err := p.store.ListQuotaCooldowns(id)
	if err != nil {
		a.mu.Lock()
		a.loadRetryAt = now.Add(passiveLoadRetry)
		a.mu.Unlock()
		log.Printf("quota: account %d passive cooldown read failed", id)
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.loaded { // loaded concurrently, or cleared meanwhile
		return
	}
	p.mergeStoredLocked(id, a, rows)
	a.loaded, a.loadRetryAt = true, time.Time{}
}

// mergeStoredLocked folds persisted rows into memory. Memory is newer than the
// store for anything recorded since startup, but an end is never shortened, so
// the later end of the two wins. a.mu must be held.
func (p *Passive) mergeStoredLocked(id int64, a *passiveAcct, rows []store.QuotaCooldown) {
	for _, r := range rows {
		row := cooldownRow{
			until:      r.Until,
			reason:     sanitizeReason(r.Reason),
			level:      max(0, min(r.Level, passiveMaxLevel)),
			window:     sanitizeWindow(r.RejectedWindow),
			observedAt: r.ObservedAt,
		}
		scope := r.ScopeModel
		reset := a.resetPending && row.level > 0
		if reset {
			row.level = 0
		}
		expired := reset && !row.until.After(a.resetAt)
		if cur, have := a.rows[scope]; have {
			if row.until.After(cur.until) && !expired {
				a.rows[scope] = row
				p.markCooldownLocked(id, a, scope) // the store may hold the shorter in-memory row by now
			}
			continue
		}
		if expired {
			p.markCooldownLocked(id, a, scope) // no row in memory: the writer deletes it
			continue
		}
		if scope != "" && a.modelRowsLocked() >= passiveMaxScoped {
			continue
		}
		a.rows[scope] = row
		if reset {
			p.markCooldownLocked(id, a, scope)
		}
	}
	a.resetPending = false
}

func sanitizeReason(r string) CooldownReason {
	if CooldownReason(r) == ReasonFallback {
		return ReasonFallback
	}
	return ReasonRejected
}

// sanitizeWindow keeps only a known rejected-window name from the store.
func sanitizeWindow(w string) string {
	switch w {
	case WindowFiveHour, WindowWeekly, WindowWeeklyModel, WindowUnified:
		return w
	}
	return ""
}

// ClearCooldown drops the account's cooldowns and back-offs from memory, the
// persisted rows, and any queued write, because its credential changed. A write
// already running is undone by the writer (generation check), so nothing can
// resurrect a cleared cooldown. The store delete is synchronous; this is not a
// proxy-path call. It is a no-op while the observer is disabled.
func (p *Passive) ClearCooldown(accountID int64) {
	if !p.enabled {
		return
	}
	a := p.acct(accountID)
	now := p.clock()
	a.mu.Lock()
	had := false
	for _, row := range a.rows {
		if row.until.After(now) {
			had = true
		}
	}
	a.gen++
	pendingNotify := a.stopObsNotifyLocked()
	a.rows = map[string]cooldownRow{}
	a.backoff = map[string]time.Time{}
	a.failed = map[string]struct{}{}
	a.loaded, a.resetPending = true, false
	p.dropPending(accountID)
	a.mu.Unlock()

	if err := p.store.DeleteQuotaCooldowns(accountID); err != nil {
		log.Printf("quota: account %d passive cooldown delete failed", accountID)
	}
	// A rejection recorded after the generation bump may have been written
	// before this delete ran, and the delete wiped it from the store while memory
	// keeps it. Queue every row memory holds again so the two agree.
	a.mu.Lock()
	for scope := range a.rows {
		p.markCooldownLocked(accountID, a, scope)
	}
	a.mu.Unlock()
	// A pending trailing observation notification is consumed here: this call's
	// own notification covers it.
	if fn := p.onChange; (had || pendingNotify) && fn != nil {
		fn(accountID)
	}
}

// --- async persistence -----------------------------------------------------
//
// One writer goroutine, started lazily, drains a coalescing dirty set: the key
// of a cooldown row (or of an account's observation) is queued, and the writer
// reads the CURRENT in-memory value when it gets to it, so a burst becomes one
// write and a cooldown write is never dropped. Observe only touches the dirty
// set (a mutex and a cap-1 channel), so a slow store never delays the proxy.
//
// After Close, new writes are skipped (memory is still updated): Close runs at
// shutdown, and blocking a late response on the store is worse than losing the
// write of a response that arrives after the drain.

// markCooldownLocked queues the row at scope (and any row whose last write
// failed) for writing. A scope with no row in memory is a delete. a.mu must be
// held.
func (p *Passive) markCooldownLocked(id int64, a *passiveAcct, scope string) {
	p.wmu.Lock()
	if p.closed {
		p.wmu.Unlock()
		return
	}
	for s := range a.failed {
		p.dirtyCD[cooldownKey{id, s}] = struct{}{}
	}
	clear(a.failed)
	p.dirtyCD[cooldownKey{id, scope}] = struct{}{}
	p.startLocked()
	p.wmu.Unlock()
	p.signal()
}

// markObservationLocked queues the account's pending observation. a.mu must be
// held.
func (p *Passive) markObservationLocked(id int64) {
	p.wmu.Lock()
	if p.closed {
		p.wmu.Unlock()
		return
	}
	p.dirtyObs[id] = struct{}{}
	p.startLocked()
	p.wmu.Unlock()
	p.signal()
}

// dropPending forgets the queued cooldown writes of an account. a.mu is held by
// the caller.
func (p *Passive) dropPending(id int64) {
	p.wmu.Lock()
	for k := range p.dirtyCD {
		if k.account == id {
			delete(p.dirtyCD, k)
		}
	}
	p.wmu.Unlock()
}

func (p *Passive) startLocked() {
	if !p.started {
		p.started = true
		crash.GoFatal("quota.passiveRun", func() { p.run() })
	}
}

func (p *Passive) signal() {
	select {
	case p.wake <- struct{}{}:
	default:
	}
}

// run is the writer goroutine. After Close it still drains what was queued
// before Close, then exits.
func (p *Passive) run() {
	defer close(p.done)
	for {
		p.wmu.Lock()
		cds, obs := p.dirtyCD, p.dirtyObs
		if len(cds) == 0 && len(obs) == 0 {
			closed := p.closed
			p.wmu.Unlock()
			if closed {
				return
			}
			select {
			case <-p.wake:
			case <-p.stop:
			}
			continue
		}
		p.dirtyCD, p.dirtyObs = map[cooldownKey]struct{}{}, map[int64]struct{}{}
		p.busy = true
		p.wmu.Unlock()

		for k := range cds {
			p.writeCooldown(k)
		}
		for id := range obs {
			p.writeObservation(id)
		}
		p.wmu.Lock()
		p.busy = false
		p.wmu.Unlock()
	}
}

// writeCooldown persists the current in-memory state of one row (a missing row
// is deleted). If ClearCooldown ran while the write was in flight, the write is
// undone so it cannot resurrect the cleared cooldown.
func (p *Passive) writeCooldown(k cooldownKey) {
	a := p.acct(k.account)
	a.mu.Lock()
	gen := a.gen
	row, have := a.rows[k.scope]
	a.mu.Unlock()

	var err error
	if have {
		err = p.store.SaveQuotaCooldown(store.QuotaCooldown{
			AccountID:      k.account,
			ScopeModel:     k.scope,
			Until:          row.until,
			Reason:         string(row.reason),
			Level:          row.level,
			RejectedWindow: row.window,
			ObservedAt:     row.observedAt,
		})
	} else {
		err = p.store.DeleteQuotaCooldown(k.account, k.scope)
	}

	a.mu.Lock()
	stale := a.gen != gen
	if err != nil && !stale {
		a.failed[k.scope] = struct{}{}
	}
	a.mu.Unlock()

	if err != nil {
		log.Printf("quota: account %d passive cooldown write failed", k.account)
		return
	}
	if stale && have {
		if err := p.store.DeleteQuotaCooldown(k.account, k.scope); err != nil {
			log.Printf("quota: account %d passive cooldown undo failed", k.account)
		}
	}
}

// writeObservation persists the account's pending observation as its observed
// snapshot row. On failure the "persisted" baseline is forgotten so the next
// response with a signal retries.
func (p *Passive) writeObservation(id int64) {
	a := p.acct(id)
	a.mu.Lock()
	o := a.obsPending
	a.obsPending = nil
	a.mu.Unlock()
	if o == nil {
		return
	}
	data, err := EncodeReport(o.Report())
	if err == nil {
		_, err = p.store.ReplaceQuotaSnapshot(store.QuotaSnapshot{
			AccountID: id,
			UsageData: data,
			PolledAt:  o.At,
			ExpiresAt: o.At,
			Kind:      store.QuotaKindObserved,
		})
	}
	if err != nil {
		a.mu.Lock()
		a.obsPersisted = nil
		a.mu.Unlock()
		log.Printf("quota: account %d passive observation write failed", id)
	}
}

// Close flushes everything queued so far, then stops the writer. It blocks
// until the store accepted (or refused) those writes, and is idempotent.
func (p *Passive) Close() {
	p.wmu.Lock()
	if !p.closed {
		p.closed = true
		close(p.stop)
	}
	started := p.started
	p.wmu.Unlock()

	p.mu.RLock()
	accts := make([]*passiveAcct, 0, len(p.accts))
	for _, a := range p.accts {
		accts = append(accts, a)
	}
	p.mu.RUnlock()
	for _, a := range accts {
		a.mu.Lock()
		a.stopObsNotifyLocked()
		a.mu.Unlock()
	}
	if started {
		<-p.done
	}
}

// --- observation ------------------------------------------------------------

// observe replaces the account's in-memory observation at once (replaced, not
// merged) and decides whether to persist it: only when the parsed values differ
// from what was last queued for writing, and then at most once per
// passiveObsMinInterval unless the verdict changed. It reports whether a
// surface should be told: the parsed values changed and either the verdict
// flipped or passiveNotifyInterval passed since the last such notification.
// Display only: nothing here reads or writes a cooldown.
func (p *Passive) observe(id int64, a *passiveAcct, obs Observation, at time.Time) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	o := cloneObservation(obs)
	changed := a.obs == nil || !a.obs.Equal(o)
	flipped := a.obs != nil && a.obs.Verdict() != o.Verdict()
	a.obs, a.obsLoaded = &o, true
	notify := false
	if changed {
		since := at.Sub(a.obsNotifyAt)
		if flipped || a.obsNotifyAt.IsZero() || since >= passiveNotifyInterval || since < 0 {
			notify, a.obsNotifyAt = true, at
			a.stopObsNotifyLocked() // this notification covers the pending one
		} else {
			p.armObsNotifyLocked(id, a, passiveNotifyInterval-since)
		}
	}

	prev := a.obsPersisted
	if prev == nil ||
		(!o.Equal(*prev) && (at.Sub(a.obsLastWrite) >= passiveObsMinInterval || o.Verdict() != a.obsPersistedVerdict)) {
		a.obsPersisted, a.obsPersistedVerdict, a.obsLastWrite = &o, o.Verdict(), at
		a.obsPending = &o
		p.markObservationLocked(id)
	}
	return notify
}

// stopObsNotifyLocked cancels the trailing notification timer and clears the
// dirty flag; it reports whether a notification was pending. a.mu must be held.
func (a *passiveAcct) stopObsNotifyLocked() bool {
	pending := a.obsNotifyDirty
	a.obsNotifyDirty = false
	if a.obsNotifyStop != nil {
		a.obsNotifyStop()
		a.obsNotifyStop = nil
	}
	return pending
}

// armObsNotifyLocked records that a change was swallowed by the throttle and
// makes sure one timer will deliver it d from now (one timer per account, however
// many changes are swallowed meanwhile). After Close it does nothing. a.mu must
// be held.
func (p *Passive) armObsNotifyLocked(id int64, a *passiveAcct, d time.Duration) {
	p.wmu.Lock()
	closed := p.closed
	p.wmu.Unlock()
	if closed {
		return
	}
	a.obsNotifyDirty = true
	if a.obsNotifyStop != nil {
		return
	}
	a.obsNotifyStop = p.after(d, func() { p.fireObsNotify(id, a) })
}

// fireObsNotify delivers the swallowed observation notification, outside every
// lock. It does nothing when the notification was delivered or cancelled in the
// meantime.
func (p *Passive) fireObsNotify(id int64, a *passiveAcct) {
	a.mu.Lock()
	if a.obsNotifyStop == nil || !a.obsNotifyDirty {
		a.mu.Unlock()
		return
	}
	a.obsNotifyStop, a.obsNotifyDirty = nil, false
	a.obsNotifyAt = p.clock()
	a.mu.Unlock()
	if fn := p.onChange; fn != nil {
		fn(id)
	}
}

// Observed returns the account's latest observation for display: the one in
// memory, else the stored observed snapshot (read once; an error is
// negative-cached for passiveLoadRetry, like ensureLoaded's). Routing never calls
// it, and Reader has no such method.
func (p *Passive) Observed(accountID int64) (Observation, bool) {
	if !p.enabled {
		return Observation{}, false
	}
	a := p.acct(accountID)
	now := p.clock()
	a.mu.Lock()
	if a.obs != nil || a.obsLoaded {
		defer a.mu.Unlock()
		return a.observedLocked()
	}
	if now.Before(a.obsLoadRetryAt) {
		a.mu.Unlock()
		return Observation{}, false
	}
	a.mu.Unlock()

	snap, ok, err := p.store.GetLatestQuotaSnapshotKind(accountID, store.QuotaKindObserved)
	if err != nil {
		a.mu.Lock()
		a.obsLoadRetryAt = now.Add(passiveLoadRetry)
		a.mu.Unlock()
		log.Printf("quota: account %d passive observation read failed", accountID)
		return Observation{}, false
	}
	var stored *Observation
	if ok {
		if rep, decoded := DecodeReport(snap.UsageData); decoded {
			if o, has := ObservationFromReport(rep); has {
				stored = &o
			}
		}
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.obs == nil && !a.obsLoaded {
		a.obs, a.obsLoaded, a.obsLoadRetryAt = stored, true, time.Time{}
	}
	return a.observedLocked()
}

func (a *passiveAcct) observedLocked() (Observation, bool) {
	if a.obs == nil {
		return Observation{}, false
	}
	return cloneObservation(*a.obs), true
}

// cloneObservation deep-copies the windows so a stored or returned observation
// is never shared.
func cloneObservation(o Observation) Observation {
	o.Windows = cloneReport(Report{Windows: o.Windows}).Windows
	return o
}
