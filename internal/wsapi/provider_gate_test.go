package wsapi

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/gate"
	"github.com/spacingmind/smind/internal/quota"
	"github.com/spacingmind/smind/internal/routing"
	"github.com/spacingmind/smind/internal/runs/failure"
)

func listProviders(t *testing.T, srv *httptest.Server, id string) []map[string]json.RawMessage {
	t.Helper()
	ws := dialWS(t, srv, "tok")
	sendRequest(t, ws, id, "provider.list", nil)
	resp := readEnvelopeFor(t, ws, id, 5*time.Second)
	if resp.Error != nil {
		t.Fatalf("provider.list error = %v", resp.Error.Message)
	}
	var raw struct {
		Providers []map[string]json.RawMessage `json:"providers"`
	}
	if err := json.Unmarshal(resp.Result, &raw); err != nil {
		t.Fatal(err)
	}
	return raw.Providers
}

func providerNamed(t *testing.T, ps []map[string]json.RawMessage, id string) map[string]json.RawMessage {
	t.Helper()
	for _, p := range ps {
		var got string
		_ = json.Unmarshal(p["id"], &got)
		if got == id {
			return p
		}
	}
	t.Fatalf("provider %q not listed", id)
	return nil
}

func newGateAPI(t *testing.T) (*API, *httptest.Server, func(provider string, until time.Time)) {
	t.Helper()
	wm, db := newTestWorkspaceManager(t)
	runner := newTestRunner(wm)
	api, err := New(wm, newTestAccountsRegistry(t), runner, db, "tok")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(api.Close)
	srv := httptest.NewServer(api.Handler)
	t.Cleanup(srv.Close)
	return api, srv, func(provider string, until time.Time) {
		if err := db.SetProviderCooldown(provider, until, "r", time.Now()); err != nil {
			t.Fatal(err)
		}
	}
}

func TestProviderList_CarriesGateAndModelGates(t *testing.T) {
	t.Parallel()
	api, srv, cool := newGateAPI(t)

	for _, p := range listProviders(t, srv, "1") {
		if _, ok := p["gate"]; ok {
			t.Fatalf("gate present with nothing gated: %v", p["id"])
		}
		if _, ok := p["modelGates"]; ok {
			t.Fatalf("modelGates present with nothing gated: %v", p["id"])
		}
	}

	until := time.Now().Add(time.Hour).UTC().Truncate(time.Second)
	cool("glm", until)
	var g gate.Gate
	if err := json.Unmarshal(providerNamed(t, listProviders(t, srv, "2"), "glm")["gate"], &g); err != nil {
		t.Fatalf("glm gate: %v", err)
	}
	if g.Reason != gate.ReasonCoolingDown || g.Until == nil || !g.Until.Equal(until) || g.Action == nil || g.Action.Kind != failure.ActionClearCooldown {
		t.Fatalf("glm gate = %+v", g)
	}
	if _, ok := providerNamed(t, listProviders(t, srv, "3"), "claude-native")["gate"]; ok {
		t.Fatal("claude-native gated by glm's cooldown")
	}

	// A model that just failed outside the plan gates that model only.
	info := api.runner.ProviderCatalog()
	var model string
	for _, p := range info {
		if string(p.ID) == "claude-native" && len(p.Models) > 0 {
			model = p.Models[0].ID
		}
	}
	if model == "" {
		t.Fatal("claude-native has no catalog model")
	}
	api.gate.onFailure("claude-native", model, failure.KindModelNotInPlan)
	var mg map[string]gate.Gate
	cn := providerNamed(t, listProviders(t, srv, "4"), "claude-native")
	if err := json.Unmarshal(cn["modelGates"], &mg); err != nil {
		t.Fatalf("modelGates: %v", err)
	}
	if len(mg) != 1 || mg[model].Reason != gate.ReasonModelNotInPlan || !mg[model].Advisory {
		t.Fatalf("modelGates = %+v", mg)
	}
	if _, ok := cn["gate"]; ok {
		t.Fatal("a model failure gated the provider")
	}
}

type fakeWindowReader struct{ v routing.Verdict }

func (f fakeWindowReader) Exhaustion(int64, string, time.Time) routing.Verdict { return f.v }

func TestProviderList_Gates_OutOfPlanFromCachedWindowsIsAdvisory(t *testing.T) {
	t.Parallel()
	wm, db := newTestWorkspaceManager(t)
	acctReg := newTestAccountsRegistry(t)
	api, err := New(wm, acctReg, newTestRunner(wm), db, "tok")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(api.Close)
	srv := httptest.NewServer(api.Handler)
	t.Cleanup(srv.Close)
	if _, err := acctReg.AddAPIKey("anthropic", "main", "sk-ant-x"); err != nil {
		t.Fatal(err)
	}
	reset := time.Now().Add(2 * time.Hour).UTC().Truncate(time.Second)
	api.AttachGateWindows(fakeWindowReader{routing.Verdict{Exhausted: true, Until: reset}})
	var g gate.Gate
	if err := json.Unmarshal(providerNamed(t, listProviders(t, srv, "1"), "claude-native")["gate"], &g); err != nil {
		t.Fatalf("gate: %v", err)
	}
	if g.Reason != gate.ReasonOutOfPlan || !g.Advisory || g.Until == nil || !g.Until.Equal(reset) {
		t.Fatalf("gate = %+v", g)
	}
	// No account for the provider: nothing known, nothing gated (runs use the CLI login).
	if _, ok := providerNamed(t, listProviders(t, srv, "2"), "codex-native")["gate"]; ok {
		t.Fatal("codex-native gated without an account")
	}
}

func TestProviderUpdated_PublishedOnGateEdges(t *testing.T) {
	t.Parallel()
	api, _, cool := newGateAPI(t)
	var mu sync.Mutex
	n := 0
	api.bus.setTap(func(e Event) {
		if e.Topic == TopicProviderUpdated {
			mu.Lock()
			n++
			mu.Unlock()
		}
	})
	count := func() int { mu.Lock(); defer mu.Unlock(); return n }

	api.gate.notifyIfChanged() // establishes the baseline (no gates): no event
	base := count()
	api.gate.notifyIfChanged()
	if count() != base {
		t.Fatal("event published with no change")
	}
	cool("glm", time.Now().Add(time.Hour))
	api.gate.notifyIfChanged()
	if count() != base+1 {
		t.Fatalf("events = %d, want one for the cooldown edge", count()-base)
	}
	api.gate.notifyIfChanged()
	if count() != base+1 {
		t.Fatal("unchanged gate re-published (not coalesced)")
	}
	api.gate.onFailure("kimi", "", failure.KindAuthExpired)
	if count() != base+2 {
		t.Fatalf("events = %d, want one for the auth failure edge", count()-base)
	}
}

func TestProviderGate_AccountChangeClearsRecentFailures(t *testing.T) {
	t.Parallel()
	wm, db := newTestWorkspaceManager(t)
	acctReg := newTestAccountsRegistry(t)
	api, err := New(wm, acctReg, newTestRunner(wm), db, "tok")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(api.Close)
	acct, err := acctReg.AddAPIKey("kimi", "k", "sk-k")
	if err != nil {
		t.Fatal(err)
	}
	api.gate.onFailure("kimi", "", failure.KindAuthExpired)
	if g := api.gate.deriveFn("kimi", time.Now()); g == nil || g.Reason != gate.ReasonNotSignedIn {
		t.Fatalf("gate = %+v, want not_signed_in after an auth failure", g)
	}
	if _, err := acctReg.ReplaceCredential(acct.ID, "sk-new", ""); err != nil {
		t.Fatal(err)
	}
	if g := api.gate.deriveFn("kimi", time.Now()); g != nil {
		t.Fatalf("gate = %+v, want cleared by the credential change", g)
	}
}

type windowEdgeFetcher struct {
	mu      sync.Mutex
	usedPct float64
	dur     time.Duration
	forbid  atomic.Bool
	calls   atomic.Int32
}

func (f *windowEdgeFetcher) set(usedPct float64, dur time.Duration) {
	f.mu.Lock()
	f.usedPct = usedPct
	f.dur = dur
	f.mu.Unlock()
}

func (f *windowEdgeFetcher) Fetch(context.Context, string) (quota.Report, error) {
	f.calls.Add(1)
	if f.forbid.Load() {
		return quota.Report{}, context.Canceled
	}
	f.mu.Lock()
	used := f.usedPct
	resets := time.Now().Add(f.dur)
	f.mu.Unlock()
	return quota.Report{
		Version: 1,
		Status:  quota.StatusAvailable,
		Windows: []quota.Window{{ID: "five_hour", Label: "5 hours", UsedPct: &used, ResetsAt: &resets}},
	}, nil
}

type puQuota struct{ pu *quota.ProviderUsage }

func (q puQuota) ExhaustedUntil(provider string, now time.Time) (time.Time, bool) {
	if provider != "glm" {
		return time.Time{}, false
	}
	return q.pu.Exhausted("glm", 100, now)
}

func (q puQuota) ExhaustedProviders(now time.Time) map[string]time.Time {
	if u, ok := q.pu.Exhausted("glm", 100, now); ok {
		return map[string]time.Time{"glm": u}
	}
	return map[string]time.Time{}
}

func TestProviderWindowEdgePublishesOneProviderUpdated(t *testing.T) {
	t.Parallel()
	api, srv, _ := newGateAPI(t)

	fetcher := &windowEdgeFetcher{}
	pu := quota.NewProviderUsage(fetcher)
	t.Cleanup(pu.Close)
	api.AttachProviderUsage(pu, fakeUsageInstances{{ID: "glm", Label: "GLM"}})
	api.Runs.SetProviderQuota(puQuota{pu: pu})

	events := make(chan struct{}, 16)
	var total atomic.Int32
	api.bus.setTap(func(e Event) {
		if e.Topic == TopicProviderUpdated {
			total.Add(1)
			events <- struct{}{}
		}
	})
	waitEvent := func(step string) {
		t.Helper()
		select {
		case <-events:
		case <-time.After(3 * time.Second):
			t.Fatalf("%s: timed out waiting for provider.updated", step)
		}
	}

	// No pending edge: neither a gate check nor a below-threshold fetch publishes.
	api.gate.notifyIfChanged()
	fetcher.set(42, time.Hour)
	pu.Touch(context.Background(), "glm")
	pu.Forget("glm")
	if got := total.Load(); got != 0 {
		t.Fatalf("events with no pending edge = %d, want 0", got)
	}

	// An exhausted window whose end is still in the future publishes once on
	// entry and nothing early on subsequent ticks before the edge.
	fetcher.set(100, time.Hour)
	pu.Touch(context.Background(), "glm")
	waitEvent("enter future window")
	if got := total.Load(); got != 1 {
		t.Fatalf("events after entering future window = %d, want 1", got)
	}
	var g gate.Gate
	if err := json.Unmarshal(providerNamed(t, listProviders(t, srv, "1"), "glm")["gate"], &g); err != nil {
		t.Fatalf("glm gate while exhausted: %v", err)
	}
	if g.Reason != gate.ReasonOutOfPlan {
		t.Fatalf("glm gate reason = %q, want %q", g.Reason, gate.ReasonOutOfPlan)
	}
	api.gate.notifyIfChanged()
	api.gate.notifyIfChanged()
	if got := total.Load(); got != 1 || len(events) != 0 {
		t.Fatalf("future edge published early: total = %d, queued = %d", got, len(events))
	}

	// A window whose end passes clears the gate on its own with exactly one
	// provider.updated, zero fetches, and nothing more on a second tick past the edge.
	pu.Forget("glm")
	fetcher.set(100, 150*time.Millisecond)
	pu.Touch(context.Background(), "glm")
	waitEvent("enter short window")
	if got := total.Load(); got != 2 {
		t.Fatalf("events after arming short window = %d, want 2", got)
	}

	callsBeforeEdge := fetcher.calls.Load()
	fetcher.forbid.Store(true)

	waitEvent("window edge expiry")
	if got := total.Load(); got != 3 || len(events) != 0 {
		t.Fatalf("events after window edge = %d (queued %d), want 3 (one for the edge)", got, len(events))
	}
	if got := fetcher.calls.Load(); got != callsBeforeEdge {
		t.Fatalf("fetcher calls across window edge = %d, want %d (cache-only)", got, callsBeforeEdge)
	}
	if _, ok := providerNamed(t, listProviders(t, srv, "2"), "glm")["gate"]; ok {
		t.Fatal("glm still gated in provider.list after window edge passed")
	}

	// A second tick past the same edge publishes nothing more.
	api.gate.notifyIfChanged()
	api.gate.notifyIfChanged()
	if got := total.Load(); got != 3 || len(events) != 0 {
		t.Fatalf("second tick past edge published again: total = %d, queued = %d", got, len(events))
	}
}
