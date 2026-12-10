package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"sort"
	"strings"
	"time"

	"github.com/spacingmind/smind/internal/accounts"
	"github.com/spacingmind/smind/internal/codex"
	"github.com/spacingmind/smind/internal/providers"
	"github.com/spacingmind/smind/internal/quota"
	"github.com/spacingmind/smind/internal/runs"
	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/taskrunner"
	"github.com/spacingmind/smind/internal/wsapi"
)

// zaiInstanceSource lists the Z.AI provider instances that have a plan-usage
// source and resolves what a usage call for one needs. The key comes from the
// instance's stored secret and goes nowhere but the fetcher.
type zaiInstanceSource struct {
	reg     *providers.Registry
	secrets taskrunner.ProviderSecretSource
	// quotaURL derives the quota endpoint from a base URL; nil means
	// quota.ZaiQuotaURL.
	quotaURL func(base string) (string, bool)
}

var (
	_ quota.InstanceCreds          = (*zaiInstanceSource)(nil)
	_ wsapi.ProviderUsageInstances = (*zaiInstanceSource)(nil)
	_ runs.ProviderQuota           = (*providerQuotaAdapter)(nil)
	_ runs.QuotaHeadroomSource     = (*cachedHeadroomAdapter)(nil)
)

func (s *zaiInstanceSource) derive(base string) (string, bool) {
	if s.quotaURL != nil {
		return s.quotaURL(base)
	}
	return quota.ZaiQuotaURL(base)
}

func instanceBaseURL(spec providers.Spec) string {
	if v := spec.Env["ANTHROPIC_BASE_URL"]; v != "" {
		return v
	}
	return spec.Endpoint.BaseURL
}

// eligible returns the quota URL of spec when it is a Z.AI custom instance
// whose base URL maps to an allowlisted quota endpoint.
func (s *zaiInstanceSource) eligible(spec providers.Spec) (string, bool) {
	if !spec.Custom || spec.Vendor != providers.VendorZAI {
		return "", false
	}
	return s.derive(instanceBaseURL(spec))
}

// UsageInstances lists the eligible instances, sorted by id.
func (s *zaiInstanceSource) UsageInstances() []wsapi.ProviderUsageInstance {
	var out []wsapi.ProviderUsageInstance
	for _, spec := range s.reg.List() {
		if _, ok := s.eligible(spec); ok {
			out = append(out, wsapi.ProviderUsageInstance{ID: spec.ID, Label: spec.Label})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// Creds implements quota.InstanceCreds.
func (s *zaiInstanceSource) Creds(instanceID string) (string, string, error) {
	spec, ok := s.reg.Get(instanceID)
	if !ok {
		return "", "", quota.ErrInstanceUnsupported
	}
	url, ok := s.eligible(spec)
	if !ok {
		return "", "", quota.ErrInstanceUnsupported
	}
	name := spec.SecretEnv["ANTHROPIC_AUTH_TOKEN"]
	if name == "" {
		name = spec.SecretEnv["ANTHROPIC_API_KEY"]
	}
	if name == "" {
		return "", "", quota.ErrInstanceNoKey
	}
	val, found, err := s.secrets.GetProviderSecret(instanceID, name)
	if err != nil {
		// Deliberately no value and no underlying text.
		return "", "", fmt.Errorf("read provider secret")
	}
	if !found || strings.TrimSpace(val) == "" {
		return "", "", quota.ErrInstanceNoKey
	}
	return url, val, nil
}

// cliInstanceSource lists active provider instances for plan usage.
type cliInstanceSource struct {
	reg     *providers.Registry
	secrets taskrunner.ProviderSecretSource
}

func isPassiveClaudeUsageInstanceID(reg *providers.Registry, instanceID string) bool {
	if instanceID == providers.IDClaudeNative {
		return true
	}
	if reg == nil {
		return false
	}
	spec, ok := reg.Get(instanceID)
	if !ok {
		return false
	}
	return isPassiveClaudeUsageInstance(spec)
}

func isPassiveClaudeUsageInstance(spec providers.Spec) bool {
	if spec.ID == providers.IDClaudeNative {
		return true
	}
	if !spec.Custom || spec.Extends != providers.IDClaudeNative {
		return false
	}
	// Exclude gateway/recipe endpoints that point at a third-party API.
	if strings.TrimSpace(spec.Env["ANTHROPIC_BASE_URL"]) != "" {
		return false
	}
	return true
}

func isClaudeFamilyProvider(reg *providers.Registry, instanceID string) bool {
	if instanceID == providers.IDClaudeNative {
		return true
	}
	if reg == nil {
		return false
	}
	spec, ok := reg.Get(instanceID)
	if !ok {
		return false
	}
	return spec.Extends == providers.IDClaudeNative
}

func (s *cliInstanceSource) UsageInstances() []wsapi.ProviderUsageInstance {
	seen := map[string]bool{}
	var out []wsapi.ProviderUsageInstance
	for _, spec := range s.reg.List() {
		// Third-party gateway/recipe Claude endpoints are not Claude plan-usage
		// sources (Z.AI is handled by zaiInstanceSource).
		if spec.Extends == providers.IDClaudeNative && strings.TrimSpace(spec.Env["ANTHROPIC_BASE_URL"]) != "" {
			continue
		}
		if s.hasUnsetRequiredSecret(spec) {
			continue
		}
		if seen[spec.ID] {
			continue
		}
		label := spec.Label
		if label == "" {
			label = spec.ID
		}
		seen[spec.ID] = true
		out = append(out, wsapi.ProviderUsageInstance{ID: spec.ID, Label: label})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

func (s *cliInstanceSource) hasUnsetRequiredSecret(spec providers.Spec) bool {
	if s == nil || s.secrets == nil {
		return false
	}
	checked := false
	for _, slot := range spec.SecretSlots {
		if !slot.Required {
			continue
		}
		checked = true
		val, found, err := s.secrets.GetProviderSecret(spec.ID, slot.Name)
		if err != nil || !found || strings.TrimSpace(val) == "" {
			return true
		}
	}
	if checked {
		return false
	}
	// No required slot metadata: fall back to secret env bindings.
	for _, name := range spec.SecretEnv {
		name = strings.TrimSpace(name)
		if name == "" {
			continue
		}
		val, found, err := s.secrets.GetProviderSecret(spec.ID, name)
		if err != nil || !found || strings.TrimSpace(val) == "" {
			return true
		}
	}
	return false
}

// cliInstanceFetcher probes CLI providers for plan usage without reading
// their stored logins.
type cliInstanceFetcher struct {
	reg *providers.Registry
}

func (f *cliInstanceFetcher) Fetch(ctx context.Context, instanceID string) (quota.Report, error) {
	if isPassiveClaudeUsageInstanceID(f.reg, instanceID) {
		// Claude usage arrives passively via rate_limit_events; nothing to
		// probe. Report unavailable until a run records one.
		return quota.Report{Status: quota.StatusUnavailable, Problem: &quota.Problem{Kind: quota.ProblemNoQuota, Detail: "Updates automatically during Claude runs"}}, nil
	}
	switch instanceID {
	case providers.IDAntigravity:
		return quota.FetchAgy(ctx, nil)
	case providers.IDCodexNative:
		client, err := codex.New(codex.DefaultCommand())
		if err != nil {
			return quota.ErrorReport("error", time.Now()), quota.NewFetchError(err.Error())
		}
		if err := client.Initialize(ctx); err != nil {
			client.Close()
			return quota.ErrorReport("error", time.Now()), quota.NewFetchError(err.Error())
		}
		limits, err := client.GetAccountRateLimits(ctx)
		client.Close()
		if err != nil {
			return quota.ErrorReport("error", time.Now()), quota.NewFetchError(err.Error())
		}
		raw, err := json.Marshal(limits)
		if err != nil {
			return quota.ErrorReport("error", time.Now()), quota.NewFetchError(err.Error())
		}
		rep, ok := quota.ParseCodexRateLimits(raw, time.Now())
		if !ok {
			return quota.ErrorReport("error", time.Now()), quota.NewFetchError("codex app-server returned no rate limits")
		}
		return rep, nil
	}
	// No official plan-usage source for this provider. Never probe.
	return quota.Report{Status: quota.StatusUnavailable, Problem: &quota.Problem{Kind: quota.ProblemNoQuota, Detail: "No plan limits reported by this provider"}}, nil
}

// combinedUsageInstances merges several instance sources.
type combinedUsageInstances struct {
	sources []wsapi.ProviderUsageInstances
}

func (c *combinedUsageInstances) UsageInstances() []wsapi.ProviderUsageInstance {
	seen := map[string]bool{}
	var out []wsapi.ProviderUsageInstance
	for _, s := range c.sources {
		for _, in := range s.UsageInstances() {
			if seen[in.ID] {
				continue
			}
			seen[in.ID] = true
			out = append(out, in)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// combinedInstanceFetcher dispatches to the right fetcher by instance.
type combinedInstanceFetcher struct {
	reg *providers.Registry
	zai quota.InstanceFetcher
	cli quota.InstanceFetcher
}

func (f *combinedInstanceFetcher) Fetch(ctx context.Context, instanceID string) (quota.Report, error) {
	if spec, ok := f.reg.Get(instanceID); ok && spec.Custom && spec.Vendor == providers.VendorZAI {
		return f.zai.Fetch(ctx, instanceID)
	}
	return f.cli.Fetch(ctx, instanceID)
}

// providerUsageRecorderAdapter records Claude rate-limit signals into the
// ProviderUsage cache as per-instance plan usage.
type providerUsageRecorderAdapter struct {
	pu    *quota.ProviderUsage
	store *store.Store
	reg   *providers.Registry
}

func (a *providerUsageRecorderAdapter) RecordClaudeRateLimit(providerID string, sig *taskrunner.RateLimitSignal) {
	if a == nil || a.pu == nil || sig == nil {
		return
	}
	if !isClaudeFamilyProvider(a.reg, providerID) {
		return
	}
	existing := quota.Report{}
	if res := a.pu.Peek(providerID); res.Report != nil {
		existing = *res.Report
	}
	windows := make([]quota.ClaudeRateLimitWindow, 0, len(sig.Windows))
	for _, w := range sig.Windows {
		windows = append(windows, quota.ClaudeRateLimitWindow{Type: w.Type, Utilization: w.Utilization, ResetsAt: w.ResetsAt})
	}
	merged := quota.MergeClaudeRateLimitReport(existing, quota.ClaudeRateLimitSignal{
		Status:      sig.Status,
		Type:        sig.Type,
		Utilization: sig.Utilization,
		ResetsAt:    sig.ResetsAt,
		Windows:     windows,
	}, time.Now())
	a.pu.Record(providerID, merged)
	if a.store != nil {
		data, err := quota.EncodeReport(merged)
		if err != nil {
			log.Printf("provider usage: encode passive snapshot %s: %v", providerID, err)
			return
		}
		if err := a.store.SaveProviderUsagePassive(store.ProviderUsagePassive{
			InstanceID: providerID,
			ReportJSON: data,
			UpdatedAt:  time.Now().UTC(),
		}); err != nil {
			log.Printf("provider usage: persist passive snapshot %s: %v", providerID, err)
		}
	}
}

func newHydratedProviderUsage(st *store.Store, f quota.InstanceFetcher, opts ...quota.ProviderUsageOption) *quota.ProviderUsage {
	pu := quota.NewProviderUsage(f, opts...)
	hydratePassiveProviderUsage(st, pu)
	return pu
}

func hydratePassiveProviderUsage(st *store.Store, pu *quota.ProviderUsage) {
	if st == nil || pu == nil {
		return
	}
	rows, err := st.ListProviderUsagePassive()
	if err != nil {
		log.Printf("provider usage: load passive snapshots: %v", err)
		return
	}
	now := time.Now().UTC()
	for _, row := range rows {
		rep, ok := quota.DecodeReport(row.ReportJSON)
		if !ok {
			continue
		}
		rep = quota.PruneClaudeRateLimitReport(rep, now)
		if len(rep.Windows) == 0 {
			continue
		}
		pu.Record(row.InstanceID, rep)
	}
}

// providerQuotaAdapter feeds routing from the ProviderUsage cache only: it
// never fetches, so routing adds no usage call.
type providerQuotaAdapter struct {
	pu           *quota.ProviderUsage
	inst         *zaiInstanceSource
	routing      bool
	thresholdPct float64
}

func (a *providerQuotaAdapter) ExhaustedUntil(provider string, now time.Time) (time.Time, bool) {
	if !a.routing {
		return time.Time{}, false
	}
	for _, in := range a.inst.UsageInstances() {
		if in.ID == provider {
			return a.pu.Exhausted(provider, a.thresholdPct, now)
		}
	}
	return time.Time{}, false
}

func (a *providerQuotaAdapter) ExhaustedProviders(now time.Time) map[string]time.Time {
	out := map[string]time.Time{}
	if !a.routing {
		return out
	}
	for _, in := range a.inst.UsageInstances() {
		if at, ok := a.pu.Exhausted(in.ID, a.thresholdPct, now); ok {
			out[in.ID] = at
		}
	}
	return out
}

// cachedHeadroomAdapter implements runs.QuotaHeadroomSource using ONLY
// in-memory/stored caches (ProviderUsage.Peek, Poller.Peek, Passive.Active/
// Observed). It never calls Touch, Refresh, or any provider usage endpoint.
type cachedHeadroomAdapter struct {
	reg     *providers.Registry
	pu      *quota.ProviderUsage
	poller  *quota.Poller
	accts   *accounts.Registry
	passive wsapi.PassiveUsage
}

func (a *cachedHeadroomAdapter) CachedQuota(provider, model string, now time.Time) runs.CachedQuotaSnapshot {
	var snap runs.CachedQuotaSnapshot
	var bestReport *quota.Report

	if a.pu != nil {
		res := a.pu.Peek(provider)
		if res.Report != nil {
			bestReport = res.Report
		}
	}

	var spec providers.Spec
	if a.reg != nil {
		if s, ok := a.reg.Get(provider); ok {
			spec = s
			if s.Label != "" {
				snap.AccountLabel = s.Label
			}
		}
	}

	if a.accts != nil && spec.AccountProvider != "" {
		if list, err := a.accts.List(); err == nil {
			for _, acc := range list {
				if acc.Provider != spec.AccountProvider {
					continue
				}
				if a.passive != nil {
					for _, c := range a.passive.Active(acc.ID, now) {
						if c.Scope == quota.CooldownAccount || (c.Scope == quota.CooldownModel && (model == "" || strings.Contains(strings.ToLower(model), strings.ToLower(c.Model)))) {
							if c.Until.After(snap.CooldownUntil) {
								snap.CooldownUntil = c.Until
							}
						}
					}
				}
				if a.poller == nil {
					continue
				}
				res := a.poller.Peek(acc.ID)
				rep := res.Report
				if a.passive != nil {
					if obs, ok := a.passive.Observed(acc.ID); ok {
						if drep, ok := quota.DisplayReport(res, &obs, a.poller.TTL(), now); ok {
							rep = &drep
						}
					}
				}
				if rep == nil {
					continue
				}
				if bestReport == nil || (rep.Status == quota.StatusAvailable && (bestReport.Status != quota.StatusAvailable || rep.FetchedAt.After(bestReport.FetchedAt))) {
					bestReport = rep
					snap.AccountLabel = quota.DisplayName(acc)
				}
			}
		}
	}

	if bestReport == nil {
		return snap
	}
	if bestReport.Status == quota.StatusUnavailable && bestReport.Problem != nil && bestReport.Problem.Kind == quota.ProblemNoQuota {
		snap.NoPlanQuota = true
		return snap
	}
	if bestReport.Status != quota.StatusAvailable {
		return snap
	}
	snap.HasReport = true
	snap.FetchedAt = bestReport.FetchedAt
	for _, w := range bestReport.Windows {
		cw := runs.CachedQuotaWindow{
			ID:       w.ID,
			Label:    w.ShortLabel,
			UsedPct:  w.UsedPct,
			ResetsAt: w.ResetsAt,
		}
		if cw.Label == "" {
			cw.Label = w.Label
		}
		if w.Scope != nil {
			cw.Scope = string(w.Scope.Kind)
			cw.ScopeName = w.Scope.Name
		}
		snap.Windows = append(snap.Windows, cw)
	}
	return snap
}
