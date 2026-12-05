// Package routing selects which account should handle a request for a given
// session, applying session affinity and per-policy account selection over
// internal/accounts and internal/quota. It does not serve HTTP.
package routing

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/spacingmind/smind/internal/accounts"
	"github.com/spacingmind/smind/internal/quota"
	"github.com/spacingmind/smind/internal/store"
)

// Policy names accepted by Route.
const (
	// PolicyHard routes to a single, fixed account with no failover: if that
	// account is exhausted, routing fails rather than falling back.
	PolicyHard = "hard"
	// PolicyPool fills from an ordered list of candidate accounts, routing to
	// the first one that isn't exhausted.
	PolicyPool = "pool"
)

const defaultRoutingTTL = 24 * time.Hour

// Router selects an account for a session, honoring session affinity and the
// given routing policy.
type Router struct {
	store    *store.Store
	registry *accounts.Registry
	reader   quota.Reader

	routingTTL time.Duration

	usageRouting bool
	thresholdPct int
	clock        func() time.Time
}

// RouteOption adjusts a single Route call.
type RouteOption func(*routeConfig)

type routeConfig struct {
	model string
}

// WithModel tells Route which model the request is for, so model-scoped
// usage windows (e.g. weekly Opus) count only for matching requests. Without
// it only account-wide windows count.
func WithModel(model string) RouteOption {
	return func(c *routeConfig) { c.model = model }
}

// Option configures a Router constructed via New.
type Option func(*Router)

// WithRoutingTTL overrides the session affinity window for routing
// decisions. Defaults to 24h.
func WithRoutingTTL(ttl time.Duration) Option {
	return func(r *Router) { r.routingTTL = ttl }
}

// WithUsageRouting toggles exhaustion-aware routing on cached usage windows.
// Defaults to true; when false the Reader is never consulted.
func WithUsageRouting(enabled bool) Option {
	return func(r *Router) { r.usageRouting = enabled }
}

// WithExhaustThresholdPct sets the used percentage at or above which a window
// counts as full. Defaults to 100; a value outside 1..100 is ignored, so a
// bad config can never make every account look exhausted.
func WithExhaustThresholdPct(pct int) Option {
	return func(r *Router) {
		if pct >= 1 && pct <= 100 {
			r.thresholdPct = pct
		}
	}
}

// WithClock overrides the clock used to compare window reset times.
func WithClock(now func() time.Time) Option {
	return func(r *Router) { r.clock = now }
}

// New returns a Router backed by s and reg. reader is the quota read view
// consulted for exhaustion (ADR-0028 §4). It holds a quota.Reader, which has
// no fetch method, so routing can never reach a usage endpoint.
func New(s *store.Store, reg *accounts.Registry, reader quota.Reader, opts ...Option) *Router {
	r := &Router{
		store:      s,
		registry:   reg,
		reader:     reader,
		routingTTL: defaultRoutingTTL,

		usageRouting: true,
		thresholdPct: 100,
		clock:        time.Now,
	}
	for _, opt := range opts {
		opt(r)
	}
	return r
}

// SetUsageRouting toggles exhaustion-aware routing live.
func (r *Router) SetUsageRouting(enabled bool) {
	r.usageRouting = enabled
}

// SetExhaustThresholdPct sets the threshold live (validated).
func (r *Router) SetExhaustThresholdPct(pct int) {
	if pct >= 1 && pct <= 100 {
		r.thresholdPct = pct
	}
}

// Route returns the account that should handle a request for sessionKey.
//
// If a routing decision for sessionKey exists, hasn't expired, and its
// account isn't currently exhausted, that account is reused (session
// affinity). A pinned account that is only in a transient back-off is routed
// around for this request without rewriting the decision; when no other
// candidate can serve it (a single-account pool, or all the others exhausted)
// the pinned account is used anyway. Otherwise a new account is selected from
// candidateAccountIDs per policy, persisted as the new decision, and returned.
//
// Exhaustion is judged from the cached usage windows only; Route never
// fetches and never fails because usage data is missing or stale.
func (r *Router) Route(ctx context.Context, sessionKey string, policy string, candidateAccountIDs []int64, opts ...RouteOption) (accounts.Account, error) {
	var rc routeConfig
	for _, opt := range opts {
		opt(&rc)
	}
	decision, found, err := r.latestDecision(sessionKey)
	if err != nil {
		return accounts.Account{}, fmt.Errorf("latest routing decision for session %q: %w", sessionKey, err)
	}
	// Affinity only holds while the pinned account is still a candidate:
	// model-aware routing (ADR-0020 §5) narrows candidates per request, and
	// a pin to an account outside that set (e.g. a glm-* account for a
	// claude-* request) must not override it.
	if found && time.Now().UTC().Before(decision.ExpiresAt) && slices.Contains(candidateAccountIDs, decision.AccountID) {
		exhausted, transientOnly, _ := r.exhaustionDetail(decision.AccountID, rc.model, r.clock())
		if !exhausted {
			return r.registry.Get(decision.AccountID)
		}
		if transientOnly {
			// A bare-429 back-off lasts at most ~60 s. Route around the pinned
			// account for this request only and leave the stored decision
			// alone, so the session returns to its account (and its prompt
			// cache) once the back-off ends instead of moving for the full TTL.
			// With nowhere else to go (selectAccount fails: a single-account pool
			// or every candidate exhausted), keep the pinned account: the
			// upstream answers its own 429, which beats a smind-side 503 for up
			// to 60 s.
			accountID, err := r.selectAccount(policy, candidateAccountIDs, rc.model)
			if err != nil {
				accountID = decision.AccountID
			}
			return r.registry.Get(accountID)
		}
	}

	accountID, err := r.selectAccount(policy, candidateAccountIDs, rc.model)
	if err != nil {
		return accounts.Account{}, err
	}

	now := time.Now().UTC()
	if _, err := r.store.CreateRoutingDecision(store.RoutingDecision{
		SessionKey: sessionKey,
		AccountID:  accountID,
		Policy:     policy,
		DecidedAt:  now,
		ExpiresAt:  now.Add(r.routingTTL),
	}); err != nil {
		return accounts.Account{}, fmt.Errorf("persist routing decision for session %q: %w", sessionKey, err)
	}

	return r.registry.Get(accountID)
}

// selectAccount picks a new account for policy from candidateAccountIDs,
// without consulting or persisting any routing decision.
func (r *Router) selectAccount(policy string, candidateAccountIDs []int64, model string) (int64, error) {
	now := r.clock()
	switch policy {
	case PolicyHard:
		if len(candidateAccountIDs) != 1 {
			return 0, fmt.Errorf("routing: hard policy requires exactly one candidate account, got %d", len(candidateAccountIDs))
		}
		accountID := candidateAccountIDs[0]
		if exhausted, until := r.exhaustion(accountID, model, now); exhausted {
			return 0, fmt.Errorf("routing: account %d is exhausted until %s; hard policy has no failover", accountID, until.UTC().Format(time.RFC3339))
		}
		return accountID, nil

	case PolicyPool:
		var earliest time.Time
		for _, accountID := range candidateAccountIDs {
			exhausted, until := r.exhaustion(accountID, model, now)
			if !exhausted {
				return accountID, nil
			}
			if earliest.IsZero() || until.Before(earliest) {
				earliest = until
			}
		}
		if len(candidateAccountIDs) == 0 {
			return 0, errors.New("routing: no non-exhausted candidate accounts for pool policy (0 checked)")
		}
		return 0, fmt.Errorf("routing: all %d candidate accounts are exhausted; earliest reset %s", len(candidateAccountIDs), earliest.UTC().Format(time.RFC3339))

	default:
		return 0, fmt.Errorf("routing: unknown policy %q", policy)
	}
}

// Verdict is Exhaustion's answer: the cache-only exhaustion state of one
// account for one model.
type Verdict struct {
	Exhausted bool
	// TransientOnly: exhausted solely by a short bare-429 back-off (never a
	// plan problem; surfaces must not present it as a rate limit).
	TransientOnly bool
	// Until is when the account is usable again (zero when not exhausted).
	Until time.Time
}

// Exhaustion is the read-only verdict the routing path itself uses, for
// callers that must not re-implement the threshold, overage and TTL rules
// (the picker gate, internal/gate). Memory only; it never fetches.
func (r *Router) Exhaustion(accountID int64, model string, now time.Time) Verdict {
	exhausted, transientOnly, until := r.exhaustionDetail(accountID, model, now)
	return Verdict{Exhausted: exhausted, TransientOnly: transientOnly, Until: until}
}

// exhaustion reports whether accountID cannot serve model right now, and if so
// the time it becomes usable again. Two independent sources are combined:
//
//   - a passive cooldown (ADR-0028 §7), a hard rejection or short bare-429
//     back-off seen on a proxied request. It applies whatever the fetched
//     report says (cold, stale, unavailable, overage) and a newer report does
//     not clear it; only its end time does;
//   - the cached usage report: the latest reset among the windows that
//     exhaust it. Anything unknown (cold, error, unavailable, legacy,
//     disabled) is not exhausted.
//
// Both only read memory; nothing here fetches.
func (r *Router) exhaustion(accountID int64, model string, now time.Time) (exhausted bool, until time.Time) {
	exhausted, _, until = r.exhaustionDetail(accountID, model, now)
	return exhausted, until
}

// exhaustionDetail is exhaustion plus transientOnly: the account is exhausted
// solely by a transient bare-429 back-off, with no fetched-window exhaustion
// and no rejected/fallback cooldown. Only then may session affinity survive.
func (r *Router) exhaustionDetail(accountID int64, model string, now time.Time) (exhausted, transientOnly bool, until time.Time) {
	if !r.usageRouting {
		return false, false, time.Time{}
	}
	if cd, ok := r.reader.Cooldown(accountID, model, now); ok && cd.Until.After(now) {
		exhausted, until = true, cd.Until
		transientOnly = cd.Transient()
	}
	if fetched, reset := r.windowExhaustion(accountID, model, now); fetched {
		exhausted = true
		transientOnly = false
		if reset.After(until) {
			until = reset
		}
	}
	return exhausted, transientOnly, until
}

// windowExhaustion evaluates the cached fetched report only.
func (r *Router) windowExhaustion(accountID int64, model string, now time.Time) (exhausted bool, until time.Time) {
	res := r.reader.Peek(accountID)
	rep := res.Report
	if !res.Enabled || rep == nil || rep.Status != quota.StatusAvailable {
		return false, time.Time{}
	}
	// Extra usage lets the account keep serving past its windows (ADR-0028 D9).
	if rep.OverageEnabled != nil && *rep.OverageEnabled {
		return false, time.Time{}
	}
	threshold := float64(r.thresholdPct)
	for _, w := range rep.Windows {
		if !w.AppliesTo(model) {
			continue
		}
		full := (w.UsedPct != nil && *w.UsedPct >= threshold) || (w.RemainingPct != nil && *w.RemainingPct <= 0)
		if !full {
			continue
		}
		var reset time.Time
		if w.ResetsAt != nil {
			// A passed reset means the window rolled over; trust that
			// without refetching.
			if !now.Before(*w.ResetsAt) {
				continue
			}
			reset = *w.ResetsAt
		} else {
			reset = rep.FetchedAt.Add(2 * r.reader.TTL())
			if now.After(reset) {
				continue
			}
		}
		exhausted = true
		if reset.After(until) {
			until = reset
		}
	}
	return exhausted, until
}

// latestDecision returns the most recent routing decision for sessionKey.
// store only exposes ListRoutingDecisions (all sessions, ordered by id), so
// the latest decision for one session is found by scanning for the highest
// DecidedAt among matching rows — mirrors quota.Poller.latestSnapshot.
func (r *Router) latestDecision(sessionKey string) (store.RoutingDecision, bool, error) {
	decisions, err := r.store.ListRoutingDecisions()
	if err != nil {
		return store.RoutingDecision{}, false, err
	}

	var latest store.RoutingDecision
	found := false
	for _, d := range decisions {
		if d.SessionKey != sessionKey {
			continue
		}
		// Not After: the list is ordered by id, so on equal timestamps (two
		// decisions inside one clock tick, ~0.5-15 ms on Windows) the later one
		// must win or the session goes back to the account it just left.
		if !found || !d.DecidedAt.Before(latest.DecidedAt) {
			latest = d
			found = true
		}
	}
	return latest, found, nil
}
