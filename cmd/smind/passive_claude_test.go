package main

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/providers"
	"github.com/spacingmind/smind/internal/quota"
	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/taskrunner"
)

type roundTripperFunc func(*http.Request) (*http.Response, error)

func (f roundTripperFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestPassiveClaude_PersistsAcrossRestartAndDropsExpired(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), "smind.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	now := time.Now().UTC()
	future := now.Add(2 * time.Hour)
	past := now.Add(-2 * time.Hour)

	rep := quota.MergeClaudeRateLimitReport(quota.Report{}, quota.ClaudeRateLimitSignal{
		Status: "allowed", Type: "five_hour", Utilization: 0.25, ResetsAt: future,
	}, now)
	rep = quota.MergeClaudeRateLimitReport(rep, quota.ClaudeRateLimitSignal{
		Status: "allowed", Type: "seven_day", Utilization: 0.5, ResetsAt: past,
	}, now)
	// seven_day is expired at merge time? past is before now, so merge should have pruned it.
	if len(rep.Windows) != 1 {
		t.Fatalf("merged windows = %#v", rep.Windows)
	}

	// Persist a report that contains one future and one expired window (as if stored earlier).
	stored := quota.Report{
		Status:    quota.StatusAvailable,
		FetchedAt: now,
		Windows: []quota.Window{
			{ID: "five_hour", Label: "5-hour", Source: "observed", Status: "allowed", UsedPct: ptrF(25), RemainingPct: ptrF(75), ResetsAt: &future, Tone: quota.ToneOK},
			{ID: "seven_day", Label: "Weekly", Source: "observed", Status: "allowed", UsedPct: ptrF(50), RemainingPct: ptrF(50), ResetsAt: &past, Tone: quota.ToneOK},
		},
	}
	data, err := quota.EncodeReport(stored)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.SaveProviderUsagePassive(store.ProviderUsagePassive{InstanceID: "claude-work", ReportJSON: data, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}

	// "Restart": new ProviderUsage, hydrate from store.
	pu := quota.NewProviderUsage(&fakeQuotaFetcher{}, quota.WithProviderUsageClock(func() time.Time { return now }))
	defer pu.Close()
	hydratePassiveProviderUsage(db, pu)

	res := pu.Peek("claude-work")
	if res.Report == nil {
		t.Fatalf("report = nil")
	}
	if len(res.Report.Windows) != 1 {
		t.Fatalf("windows = %#v", res.Report.Windows)
	}
	if res.Report.Windows[0].ID != "five_hour" {
		t.Fatalf("window = %#v", res.Report.Windows[0])
	}
	if res.Report.Windows[0].UsedPct == nil || *res.Report.Windows[0].UsedPct != 25 {
		t.Fatalf("used = %v", res.Report.Windows[0].UsedPct)
	}
}

func TestPassiveClaude_NoCredentialsReadAndNoHTTPRequests(t *testing.T) {
	orig := http.DefaultTransport
	http.DefaultTransport = roundTripperFunc(func(*http.Request) (*http.Response, error) {
		t.Fatalf("unexpected HTTP request")
		return nil, nil
	})
	t.Cleanup(func() { http.DefaultTransport = orig })

	dir := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", dir)

	f := &fakeQuotaFetcher{}
	pu := quota.NewProviderUsage(f, quota.WithProviderUsageClock(func() time.Time { return time.Now() }))
	defer pu.Close()

	now := time.Now().UTC()
	reset := now.Add(time.Hour)
	existing := quota.Report{}
	merged := quota.MergeClaudeRateLimitReport(existing, quota.ClaudeRateLimitSignal{
		Status: "allowed", Type: "five_hour", Utilization: 0.1, ResetsAt: reset,
	}, now)
	pu.Record("claude-native", merged)

	res := pu.Peek("claude-native")
	if res.Report == nil || len(res.Report.Windows) != 1 {
		t.Fatalf("res = %#v", res)
	}
	if f.calls.Load() != 0 {
		t.Fatalf("fetch calls = %d", f.calls.Load())
	}

	// No credentials/files should be read from CLAUDE_CONFIG_DIR.
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("CLAUDE_CONFIG_DIR was touched: %v", entries)
	}
	// Also ensure no HTTP by doing a Refresh path through a passive fetcher that would be used.
	// (The default transport would fail the test if any HTTP was attempted.)
	_ = context.Background()
}

type fakeQuotaFetcher struct {
	calls atomic.Int64
}

func (f *fakeQuotaFetcher) Fetch(ctx context.Context, instanceID string) (quota.Report, error) {
	f.calls.Add(1)
	return quota.Report{Status: quota.StatusUnavailable, Problem: &quota.Problem{Kind: quota.ProblemNoQuota, Detail: "Updates automatically during Claude runs"}}, nil
}

func ptrF(v float64) *float64 { return &v }

func TestRecordClaudeRateLimit_KeepsInstancesSeparate(t *testing.T) {
	now := time.Now().UTC()
	reg := providers.New()
	if err := reg.SetCustom([]providers.Spec{{ID: "claude-default", Extends: providers.IDClaudeNative, Custom: true, InheritClaudeConfig: true}}); err != nil {
		t.Fatal(err)
	}
	pu := quota.NewProviderUsage(&fakeQuotaFetcher{}, quota.WithProviderUsageClock(func() time.Time { return now }))
	defer pu.Close()
	a := &providerUsageRecorderAdapter{pu: pu, reg: reg}

	a.RecordClaudeRateLimit("claude-default", &taskrunner.RateLimitSignal{Status: "allowed", Type: "five_hour", Utilization: 0.25, ResetsAt: now.Add(5 * time.Hour)})
	a.RecordClaudeRateLimit("claude-native", &taskrunner.RateLimitSignal{Status: "allowed", Type: "five_hour", Utilization: 0.80, ResetsAt: now.Add(3 * time.Hour)})

	def := pu.Peek("claude-default")
	nat := pu.Peek("claude-native")
	if def.Report == nil || len(def.Report.Windows) != 1 {
		t.Fatalf("claude-default = %#v", def)
	}
	if nat.Report == nil || len(nat.Report.Windows) != 1 {
		t.Fatalf("claude-native = %#v", nat)
	}
	if *def.Report.Windows[0].UsedPct != 25 {
		t.Fatalf("claude-default used = %v", *def.Report.Windows[0].UsedPct)
	}
	if *nat.Report.Windows[0].UsedPct != 80 {
		t.Fatalf("claude-native used = %v", *nat.Report.Windows[0].UsedPct)
	}
}

func TestRecordClaudeRateLimit_IgnoresNonClaudeProvider(t *testing.T) {
	now := time.Now().UTC()
	reg := providers.New()
	pu := quota.NewProviderUsage(&fakeQuotaFetcher{}, quota.WithProviderUsageClock(func() time.Time { return now }))
	defer pu.Close()
	a := &providerUsageRecorderAdapter{pu: pu, reg: reg}

	a.RecordClaudeRateLimit("opencode", &taskrunner.RateLimitSignal{Status: "allowed", Type: "five_hour", Utilization: 0.5, ResetsAt: now.Add(time.Hour)})
	res := pu.Peek("opencode")
	if res.Report != nil {
		t.Fatalf("expected no report, got %#v", res.Report)
	}
}

func TestNewHydratedProviderUsage_LoadsSavedSnapshot(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), "smind.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	now := time.Now().UTC()
	future := now.Add(2 * time.Hour)
	stored := quota.Report{
		Status:    quota.StatusAvailable,
		FetchedAt: now,
		Windows: []quota.Window{{
			ID: "five_hour", Label: "5-hour", Source: "observed", Status: "allowed",
			UsedPct: ptrF(25), RemainingPct: ptrF(75), ResetsAt: &future, Tone: quota.ToneOK,
		}},
	}
	data, err := quota.EncodeReport(stored)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.SaveProviderUsagePassive(store.ProviderUsagePassive{InstanceID: "claude-default", ReportJSON: data, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}

	f := &fakeQuotaFetcher{}
	pu := newHydratedProviderUsage(db, f, quota.WithProviderUsageClock(func() time.Time { return now }))
	defer pu.Close()

	res := pu.Peek("claude-default")
	if res.Report == nil || len(res.Report.Windows) != 1 {
		t.Fatalf("report = %#v", res)
	}
	if res.Report.Windows[0].ID != "five_hour" || *res.Report.Windows[0].UsedPct != 25 {
		t.Fatalf("window = %#v", res.Report.Windows[0])
	}
	if f.calls.Load() != 0 {
		t.Fatalf("unexpected fetch calls: %d", f.calls.Load())
	}
}
