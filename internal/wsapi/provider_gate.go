package wsapi

import (
	"encoding/json"
	"sync"
	"sync/atomic"
	"time"

	"github.com/spacingmind/smind/internal/accounts"
	"github.com/spacingmind/smind/internal/crash"
	"github.com/spacingmind/smind/internal/gate"
	"github.com/spacingmind/smind/internal/plugins"
	"github.com/spacingmind/smind/internal/runs"
	"github.com/spacingmind/smind/internal/runs/failure"
	"github.com/spacingmind/smind/internal/taskrunner"
)

// gateEdgeSlack schedules the window-edge wakeup just past until, since
// gate.Derive and quota.ProviderUsage.Exhausted test until.After(now).
const gateEdgeSlack = 10 * time.Millisecond

// windowHolder lets the router be attached after construction (serve.go).
type windowHolder struct{ w gate.WindowReader }

// gateSource builds the gate.Inputs of this daemon from live, read-only state
// (accounts store, provider registry, cooldowns, the cached plan windows). It
// never fetches usage (ADR-0028): see internal/gate.
type gateSource struct {
	acctReg  *accounts.Registry
	runner   *taskrunner.Runner
	reg      *runs.Registry
	bus      *eventBus
	recent   *gate.Recent
	inactive func() []plugins.InactiveProvider
	windows  atomic.Pointer[windowHolder]
	closing  atomic.Bool

	mu        sync.Mutex
	lastSig   string
	edgeTimer *time.Timer
}

func newGateSource(acctReg *accounts.Registry, runner *taskrunner.Runner, reg *runs.Registry, bus *eventBus) *gateSource {
	return &gateSource{acctReg: acctReg, runner: runner, reg: reg, bus: bus, recent: gate.NewRecent(), lastSig: "{}"}
}

// SetWindows attaches the account window reader (the router) and arms any
// pending window edge.
func (g *gateSource) SetWindows(w gate.WindowReader) {
	g.windows.Store(&windowHolder{w: w})
	g.notifyIfChanged()
}

type lazyWindows struct{ g *gateSource }

func (l lazyWindows) Exhaustion(id int64, model string, now time.Time) (v gate.Verdict) {
	if h := l.g.windows.Load(); h != nil && h.w != nil {
		return h.w.Exhaustion(id, model, now)
	}
	return v
}

// inputs builds one derivation's inputs; the account list is read once per
// call (decoding credentials is not free), not once per provider.
func (g *gateSource) inputs() gate.Inputs {
	var (
		once sync.Once
		all  []accounts.Account
	)
	return gate.Inputs{
		Provider: g.provider,
		Accounts: func(ap string) []gate.Account {
			once.Do(func() {
				if g.acctReg != nil {
					all, _ = g.acctReg.List()
				}
			})
			var out []gate.Account
			for _, a := range all {
				if a.Provider == ap {
					out = append(out, gate.Account{ID: a.ID, Label: a.Label})
				}
			}
			return out
		},
		Windows: lazyWindows{g},
		ProviderWindow: func(p string, now time.Time) (time.Time, bool) {
			if g.reg == nil {
				return time.Time{}, false
			}
			return g.reg.ProviderWindowEnd(p, now)
		},
		Cooldown: func(p string, now time.Time) (time.Time, bool) {
			if g.reg == nil {
				return time.Time{}, false
			}
			return g.reg.ProviderCooldownAt(p, now)
		},
		Recent: g.recent,
	}
}

func (g *gateSource) provider(id string) (gate.Provider, bool) {
	spec, ok := g.runner.Providers().Get(id)
	if !ok {
		if g.inactive != nil {
			for _, ip := range g.inactive() {
				if ip.ID == id {
					return gate.Provider{
						ID: ip.ID, Label: ip.Label, Harness: "acp",
						Plugin: ip.Plugin, Inactive: true, PluginState: ip.State,
					}, true
				}
			}
		}
		return gate.Provider{}, false
	}
	p := gate.Provider{
		ID: spec.ID, Label: spec.Label, Harness: string(spec.Harness()),
		EndpointKind: string(spec.Endpoint.Kind), AccountProvider: spec.AccountProvider,
		Plugin: spec.Plugin,
	}
	for _, s := range providerSecretViews(g.runner, id) {
		if s.Required && !s.Set {
			p.UnsetSecrets = append(p.UnsetSecrets, s.Name)
		}
	}
	return p, true
}

// deriveFn is runs.Registry's gate source.
func (g *gateSource) deriveFn(provider string, now time.Time) *gate.Gate {
	return gate.Derive(g.inputs(), provider, "", now)
}

// fill sets entry's gate and model gates from one shared derivation.
func (g *gateSource) fill(in gate.Inputs, e *providerListEntry, now time.Time) {
	id := string(e.ID)
	e.Gate = gate.Derive(in, id, "", now)
	models := make([]string, 0, len(e.Models))
	for _, m := range e.Models {
		models = append(models, m.ID)
	}
	e.ModelGates = gate.ModelGates(in, id, models, now)
}

// isRecentAuthExpired reports whether provider has an unexpired auth_expired mark.
func (g *gateSource) isRecentAuthExpired(provider string, now time.Time) bool {
	if g == nil {
		return false
	}
	return g.recent.Has(provider, "", gate.ReasonNotSignedIn, now)
}

// isRecentModelNotInPlan reports whether (provider, model) has an unexpired model_not_in_plan mark.
func (g *gateSource) isRecentModelNotInPlan(provider, model string, now time.Time) bool {
	if g == nil || model == "" {
		return false
	}
	return g.recent.Has(provider, model, gate.ReasonModelNotInPlan, now)
}

// planWindowExhausted reports whether provider's plan window (or cooldown, or
// every smind account window for the provider) is known exhausted at now,
// returning the reset time when known. Cache/DB only; never fetches.
func (g *gateSource) planWindowExhausted(provider, model string, now time.Time) (time.Time, bool) {
	if g == nil {
		return time.Time{}, false
	}
	in := g.inputs()
	in.Recent = nil
	origProvider := in.Provider
	in.Provider = func(id string) (gate.Provider, bool) {
		p, ok := origProvider(id)
		if !ok {
			return p, false
		}
		p.Inactive = false
		p.UnsetSecrets = nil
		return p, true
	}
	dg := gate.Derive(in, provider, model, now)
	if dg == nil || (dg.Reason != gate.ReasonOutOfPlan && dg.Reason != gate.ReasonCoolingDown) {
		return time.Time{}, false
	}
	if dg.Until != nil {
		return *dg.Until, true
	}
	return time.Time{}, true
}

// onFailure is runs.Registry's failure hook: a run that failed signed out, or
// on a model outside the plan, gates the row right away (advisory, in memory),
// and any plan-limit class may have set a cooldown.
func (g *gateSource) onFailure(provider, model, kind string) {
	now := time.Now()
	switch kind {
	case failure.KindAuthExpired:
		g.recent.Mark(provider, "", gate.ReasonNotSignedIn, 0, now)
	case failure.KindModelNotInPlan:
		if model != "" {
			g.recent.Mark(provider, model, gate.ReasonModelNotInPlan, 0, now)
		}
	}
	g.notifyIfChanged()
}

// credentialChanged drops the recent-failure marks (an account was added,
// replaced or removed) and refreshes open pickers.
func (g *gateSource) credentialChanged() {
	g.recent.ClearAll()
	g.notifyIfChanged()
}

// seed records the initial gate signature and arms any persisted cooldown edge
// without publishing provider.updated before clients connect.
func (g *gateSource) seed() {
	if g == nil || g.runner == nil || g.closing.Load() {
		return
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.closing.Load() {
		return
	}
	now := time.Now()
	b, earliest := g.snapshot(now)
	g.lastSig = string(b)
	g.armEdgeLocked(earliest, now)
}

func (g *gateSource) close() {
	if g == nil {
		return
	}
	g.closing.Store(true)
	g.mu.Lock()
	if g.edgeTimer != nil {
		g.edgeTimer.Stop()
		g.edgeTimer = nil
	}
	g.mu.Unlock()
}

func (g *gateSource) snapshot(now time.Time) ([]byte, time.Time) {
	in := g.inputs()
	type row struct {
		Gate *gate.Gate
		M    map[string]gate.Gate
	}
	sig := map[string]row{}
	var earliest time.Time
	fold := func(u time.Time) {
		if u.After(now) && (earliest.IsZero() || u.Before(earliest)) {
			earliest = u
		}
	}
	for _, info := range g.runner.ProviderCatalog() {
		e := providerListEntry{ProviderInfo: info}
		g.fill(in, &e, now)
		if e.Gate != nil || len(e.ModelGates) > 0 {
			sig[string(info.ID)] = row{e.Gate, e.ModelGates}
		}
		if e.Gate != nil && e.Gate.Until != nil {
			fold(*e.Gate.Until)
		}
		for _, mg := range e.ModelGates {
			if mg.Until != nil {
				fold(*mg.Until)
			}
		}
	}
	b, _ := json.Marshal(sig)
	return b, earliest
}

func (g *gateSource) armEdgeLocked(earliest, now time.Time) {
	if g.edgeTimer != nil {
		g.edgeTimer.Stop()
		g.edgeTimer = nil
	}
	if g.closing.Load() || earliest.IsZero() {
		return
	}
	d := earliest.Sub(now) + gateEdgeSlack
	if d < 0 {
		d = 0
	}
	g.edgeTimer = time.AfterFunc(d, func() {
		defer crash.RecordAndRepanic("wsapi.gateEdge")
		g.notifyIfChanged()
	})
}

// notifyIfChanged publishes provider.updated (id "": clients re-read
// provider.list) when any provider's gate differs from the last publish, so an
// open picker follows without a poll and an unchanged state is never re-sent.
// When a gate carries a future window or cooldown end, a single timer is armed
// at the earliest edge so expiry clears the gate without user action or fetch.
func (g *gateSource) notifyIfChanged() {
	if g == nil || g.bus == nil || g.runner == nil || g.closing.Load() {
		return
	}
	g.mu.Lock()
	if g.closing.Load() {
		g.mu.Unlock()
		return
	}
	now := time.Now()
	b, earliest := g.snapshot(now)
	changed := string(b) != g.lastSig
	g.lastSig = string(b)
	g.armEdgeLocked(earliest, now)
	g.mu.Unlock()
	if changed {
		g.bus.Publish(Event{Topic: TopicProviderUpdated, Payload: providerUpdatedPayload{}})
	}
}
