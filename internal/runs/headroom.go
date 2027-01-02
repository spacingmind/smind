package runs

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/spacingmind/smind/internal/profiles"
	"github.com/spacingmind/smind/internal/providers"
	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/toolsets"
)

// Headroom block constants (#1430).
const (
	headroomBlockHeader       = "[quota headroom]"
	DefaultHeadroomStaleAfter = 15 * time.Minute
	MaxHeadroomLines          = 12
	MaxHeadroomLineChars      = 160
	defaultHeadroomExhaustPct = 100.0
)

// CachedQuotaWindow is one cached plan-usage window read from memory/store.
// Never fetched from the network during wake-ups or dispatch.
type CachedQuotaWindow struct {
	ID        string
	Label     string
	UsedPct   *float64   // nil = provider did not report
	ResetsAt  *time.Time // nil = unknown
	Scope     string     // "" (account-wide) | "model" | "surface" | "feature"
	ScopeName string
}

// CachedQuotaSnapshot is one (provider, model) pair's cached quota state.
// Implementations MUST read caches only and MUST NEVER call usage endpoints.
type CachedQuotaSnapshot struct {
	AccountLabel  string
	NoPlanQuota   bool
	SignedOut     bool
	HasReport     bool
	FetchedAt     time.Time
	Windows       []CachedQuotaWindow
	CooldownUntil time.Time
}

// QuotaHeadroomSource supplies cached-only plan-window and passive-cooldown
// snapshots for a (provider, model) pair. It must never trigger a network call.
type QuotaHeadroomSource interface {
	CachedQuota(provider, model string, now time.Time) CachedQuotaSnapshot
}

// HeadroomEntry is one child profile's cached quota headroom summary.
type HeadroomEntry struct {
	ProfileID     int64      `json:"profileId"`
	Seat          string     `json:"seat"`
	SeatClass     string     `json:"seatClass"`
	Provider      string     `json:"provider"`
	Account       string     `json:"account,omitempty"`
	Model         string     `json:"model,omitempty"`
	RateLimitOnly bool       `json:"rateLimitOnly,omitempty"`
	UsedPct       *float64   `json:"usedPct,omitempty"`
	RemainingPct  *float64   `json:"remainingPct,omitempty"`
	WindowLabel   string     `json:"windowLabel,omitempty"`
	ResetsAt      *time.Time `json:"resetsAt,omitempty"`
	Stale         bool       `json:"stale,omitempty"`
	CooldownUntil *time.Time `json:"cooldownUntil,omitempty"`
	Exhausted     bool       `json:"exhausted,omitempty"`
	LiveRuns      int        `json:"liveRuns"`
	LiveLimit     *int64     `json:"liveLimit,omitempty"`
}

// AutoPickRejected records why a candidate child profile was skipped during
// task_new profile: auto (#1430 AC4).
type AutoPickRejected struct {
	ProfileID   int64  `json:"profileId"`
	ProfileName string `json:"profileName"`
	Reason      string `json:"reason"`
}

// AutoPickResult is the outcome of task_new profile: auto (#1430 AC3).
type AutoPickResult struct {
	Profile  store.AgentProfile
	Entry    HeadroomEntry
	Reason   string
	Rejected []AutoPickRejected
}

// SetHeadroomSource wires the cache-only quota headroom source; nil clears it.
func (reg *Registry) SetHeadroomSource(src QuotaHeadroomSource) {
	reg.mu.Lock()
	reg.headroomSource = src
	reg.mu.Unlock()
}

// SetHeadroomStaleAfter sets the staleness threshold for cached headroom
// reports; <= 0 restores DefaultHeadroomStaleAfter (15m).
func (reg *Registry) SetHeadroomStaleAfter(d time.Duration) {
	reg.mu.Lock()
	reg.headroomStaleAfter = d
	reg.mu.Unlock()
}

// SetHeadroomScope sets which seats receive the headroom block: "supervisor"
// (default) or "all".
func (reg *Registry) SetHeadroomScope(scope string) {
	reg.mu.Lock()
	reg.headroomScope = scope
	reg.mu.Unlock()
}

// SetHeadroomExhaustThreshold sets the used % at or above which a window is
// treated as exhausted; <= 0 restores 100.
func (reg *Registry) SetHeadroomExhaustThreshold(pct float64) {
	reg.mu.Lock()
	reg.headroomExhaustPct = pct
	reg.mu.Unlock()
}

// SetHeadroomPreferenceOrder sets the optional profile-name preference order
// for task_new profile: auto.
func (reg *Registry) SetHeadroomPreferenceOrder(names []string) {
	cp := append([]string(nil), names...)
	reg.mu.Lock()
	reg.headroomPreference = cp
	reg.mu.Unlock()
}

func (reg *Registry) headroomConfig() (QuotaHeadroomSource, time.Duration, string, float64, []string) {
	reg.mu.Lock()
	src := reg.headroomSource
	stale := reg.headroomStaleAfter
	scope := reg.headroomScope
	exhaust := reg.headroomExhaustPct
	pref := append([]string(nil), reg.headroomPreference...)
	reg.mu.Unlock()
	if stale <= 0 {
		stale = DefaultHeadroomStaleAfter
	}
	if scope == "" {
		scope = "supervisor"
	}
	if exhaust <= 0 {
		exhaust = defaultHeadroomExhaustPct
	}
	return src, stale, scope, exhaust, pref
}

// LiveRunsByProfile counts currently StatusRunning runs per profile ID in
// memory (no store or network calls).
func (reg *Registry) LiveRunsByProfile() map[int64]int {
	counts := make(map[int64]int)
	reg.mu.Lock()
	for _, r := range reg.runs {
		if r.profileID == 0 {
			continue
		}
		r.mu.Lock()
		running := r.status == StatusRunning
		r.mu.Unlock()
		if running {
			counts[r.profileID]++
		}
	}
	reg.mu.Unlock()
	return counts
}

// seatGetsHeadroom reports whether seat should receive the headroom block under
// scope ("supervisor" default per #1430 Human decision, or "all").
func seatGetsHeadroom(seat store.AgentProfile, scope string) bool {
	kind := profiles.SeatKindOf(seat)
	if scope == "all" {
		return kind == profiles.SeatSupervisor || kind == profiles.SeatLead
	}
	return kind == profiles.SeatSupervisor
}

// childProfilesForSeat lists the child profiles seat may launch in configured
// order (for ChildPolicy "profiles", the order of ChildProfileIDs).
func (reg *Registry) childProfilesForSeat(seat store.AgentProfile) []store.AgentProfile {
	all, err := reg.st.ListAgentProfiles()
	if err != nil {
		return nil
	}
	byID := make(map[int64]store.AgentProfile, len(all))
	for _, p := range all {
		byID[p.ID] = p
	}
	var out []store.AgentProfile
	switch seat.ChildPolicy {
	case "profiles":
		seen := make(map[int64]bool, len(seat.ChildProfileIDs))
		for _, id := range seat.ChildProfileIDs {
			if seen[id] {
				continue
			}
			if p, ok := byID[id]; ok {
				seen[id] = true
				out = append(out, p)
			}
		}
	case "leaf":
		for _, p := range all {
			if p.OrchestrationTools != nil && !*p.OrchestrationTools {
				out = append(out, p)
			}
		}
	}
	return out
}

// isRateLimitOnlyModel reports whether a (provider, model) pair has no plan
// quota window (e.g., OpenCode Go / :free models).
func isRateLimitOnlyModel(provider, model string) bool {
	m := strings.ToLower(strings.TrimSpace(model))
	p := strings.ToLower(strings.TrimSpace(provider))
	return strings.HasPrefix(m, "opencode-go/") || strings.Contains(m, ":free") || p == "opencode"
}

// windowAppliesToModel mirrors quota.Window.AppliesTo on CachedQuotaWindow.
func windowAppliesToModel(w CachedQuotaWindow, model string) bool {
	if w.Scope == "" {
		return true
	}
	if w.Scope != "model" || model == "" {
		return false
	}
	tok := normalizeScopeToken(w.ScopeName)
	if tok == "" {
		return false
	}
	return strings.Contains(normalizeScopeToken(model), tok)
}

func normalizeScopeToken(s string) string {
	var b strings.Builder
	sep := false
	for _, r := range strings.ToLower(s) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			if sep && b.Len() > 0 {
				b.WriteByte('-')
			}
			sep = false
			b.WriteRune(r)
		} else {
			sep = true
		}
	}
	return b.String()
}

// headroomEntryForProfile builds one cached-only HeadroomEntry for p.
func (reg *Registry) headroomEntryForProfile(p store.AgentProfile, now time.Time, src QuotaHeadroomSource, staleAfter time.Duration, exhaustPct float64, liveCounts map[int64]int) HeadroomEntry {
	e := HeadroomEntry{
		ProfileID: p.ID,
		Seat:      p.Name,
		SeatClass: string(profiles.SeatKindOf(p)),
		Provider:  p.Provider,
		Model:     p.Model,
		LiveRuns:  liveCounts[p.ID],
		LiveLimit: p.MaxConcurrentRuns,
	}

	var snap CachedQuotaSnapshot
	if src != nil {
		snap = src.CachedQuota(p.Provider, p.Model, now)
		e.Account = snap.AccountLabel
	}

	// Merge stored/provider cooldown with passive account cooldown.
	if until, ok := reg.activeProviderCooldownAt(p.Provider, now); ok && until.After(now) {
		u := until
		e.CooldownUntil = &u
	}
	e.applyCachedQuota(snap, now, staleAfter, exhaustPct)
	return e
}

// applyCachedQuota shares the passive cooldown and binding window rules
// between seat headroom and model suggestions.
func (e *HeadroomEntry) applyCachedQuota(snap CachedQuotaSnapshot, now time.Time, staleAfter time.Duration, exhaustPct float64) {
	if !snap.CooldownUntil.IsZero() && snap.CooldownUntil.After(now) {
		if e.CooldownUntil == nil || snap.CooldownUntil.After(*e.CooldownUntil) {
			u := snap.CooldownUntil
			e.CooldownUntil = &u
		}
	}

	if snap.NoPlanQuota || (!snap.HasReport && isRateLimitOnlyModel(e.Provider, e.Model)) {
		e.RateLimitOnly = true
		return
	}

	if !snap.HasReport {
		return
	}

	if !snap.FetchedAt.IsZero() && now.Sub(snap.FetchedAt) > staleAfter {
		e.Stale = true
	}

	// Pick the tightest applicable window (highest UsedPct; tie-break by
	// earliest future reset so the binding window is shown).
	var best *CachedQuotaWindow
	for i := range snap.Windows {
		w := &snap.Windows[i]
		if !windowAppliesToModel(*w, e.Model) || w.UsedPct == nil {
			continue
		}
		if w.ResetsAt != nil && !w.ResetsAt.After(now) {
			continue
		}
		if best == nil || *w.UsedPct > *best.UsedPct {
			best = w
		}
	}
	if best != nil && best.UsedPct != nil {
		u := *best.UsedPct
		if u < 0 {
			u = 0
		}
		if u > 100 {
			u = 100
		}
		rem := 100 - u
		e.UsedPct = &u
		e.RemainingPct = &rem
		e.WindowLabel = best.Label
		if best.ResetsAt != nil {
			rt := *best.ResetsAt
			e.ResetsAt = &rt
		}
		if u >= exhaustPct && (best.ResetsAt == nil || best.ResetsAt.After(now)) {
			e.Exhausted = true
		}
	}
}

// activeProviderCooldownAt is activeProviderCooldown with an explicit clock
// (so tests with injected wakeMeterNow stay deterministic).
func (reg *Registry) activeProviderCooldownAt(provider string, now time.Time) (time.Time, bool) {
	until, ok, err := reg.st.GetProviderCooldown(provider, now)
	if err != nil || !ok {
		until, ok = time.Time{}, false
	}
	if q := reg.providerQuotaSource(); q != nil {
		if w, wok := q.ExhaustedUntil(provider, now); wok && w.After(now) {
			if w = capCooldown(w, now); !ok || w.After(until) {
				until, ok = w, true
			}
		}
	}
	return until, ok
}

// HeadroomForSeat computes cached-only headroom entries for seat's child
// profiles. Zero usage-endpoint calls.
func (reg *Registry) HeadroomForSeat(seat store.AgentProfile) []HeadroomEntry {
	children := reg.childProfilesForSeat(seat)
	if len(children) == 0 {
		return nil
	}
	now := reg.wakeMeterClock()
	src, staleAfter, _, exhaustPct, _ := reg.headroomConfig()
	liveCounts := reg.LiveRunsByProfile()
	entries := make([]HeadroomEntry, 0, len(children))
	for _, p := range children {
		entries = append(entries, reg.headroomEntryForProfile(p, now, src, staleAfter, exhaustPct, liveCounts))
	}
	return entries
}

// HeadroomBlockForSeat returns the rendered headroom block for seat, or "" if
// seat is not eligible under the configured scope (default: Supervisor only)
// or has no child profiles.
func (reg *Registry) HeadroomBlockForSeat(seat store.AgentProfile) string {
	_, _, scope, _, _ := reg.headroomConfig()
	if !seatGetsHeadroom(seat, scope) {
		return ""
	}
	entries := reg.HeadroomForSeat(seat)
	if len(entries) == 0 {
		return ""
	}
	return RenderHeadroomBlock(entries, reg.wakeMeterClock())
}

// wakeHeadroomBlock resolves the receiving chat's profile and renders the
// headroom block when that profile is eligible (Supervisor only by default).
// Cache/store reads only: never calls any usage endpoint or starts a run.
func (reg *Registry) wakeHeadroomBlock(chatID, profileID int64) string {
	pid := profileID
	if pid == 0 {
		pid = reg.InheritedProfile(chatID)
	}
	if pid == 0 {
		return ""
	}
	prof, err := reg.st.GetAgentProfile(pid)
	if err != nil {
		return ""
	}
	return reg.HeadroomBlockForSeat(prof)
}

// formatHeadroomUsage formats the usage/staleness portion of one headroom line.
func formatHeadroomUsage(e HeadroomEntry, now time.Time) string {
	if e.RateLimitOnly {
		return "rate-limit only"
	}
	if e.UsedPct == nil {
		return "unknown"
	}
	var b strings.Builder
	if e.Stale {
		b.WriteString("stale, ")
	}
	fmt.Fprintf(&b, "%d%% used", int(math.Round(*e.UsedPct)))
	if e.WindowLabel != "" {
		fmt.Fprintf(&b, " (%s)", e.WindowLabel)
	}
	if e.ResetsAt != nil && e.ResetsAt.After(now) {
		fmt.Fprintf(&b, ", resets %s", e.ResetsAt.In(now.Location()).Format("15:04"))
	}
	return b.String()
}

// RenderHeadroomBlock renders a fixed-size headroom block: header + at most
// MaxHeadroomLines short lines (each capped at MaxHeadroomLineChars).
func RenderHeadroomBlock(entries []HeadroomEntry, now time.Time) string {
	if len(entries) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString(headroomBlockHeader)
	shown := len(entries)
	extra := 0
	if shown > MaxHeadroomLines {
		extra = shown - MaxHeadroomLines
		shown = MaxHeadroomLines
	}
	for i := 0; i < shown; i++ {
		e := entries[i]
		target := e.Provider
		if e.Account != "" && !strings.EqualFold(e.Account, e.Provider) {
			target = e.Provider + "/" + e.Account
		}
		var line strings.Builder
		fmt.Fprintf(&line, "- %s (%s): %s", e.Seat, target, formatHeadroomUsage(e, now))
		if e.CooldownUntil != nil && e.CooldownUntil.After(now) {
			fmt.Fprintf(&line, ", cooldown until %s", e.CooldownUntil.In(now.Location()).Format("15:04"))
		}
		if e.LiveLimit != nil {
			fmt.Fprintf(&line, ", live %d/%d", e.LiveRuns, *e.LiveLimit)
		}
		b.WriteByte('\n')
		b.WriteString(capHeadroomLine(line.String()))
	}
	if extra > 0 {
		fmt.Fprintf(&b, "\n- … +%d more", extra)
	}
	return b.String()
}

func capHeadroomLine(s string) string {
	r := []rune(s)
	if len(r) <= MaxHeadroomLineChars {
		return s
	}
	return string(r[:MaxHeadroomLineChars-1]) + "…"
}

// appendWakeHeadroom appends the headroom block once after the prompt.
func appendWakeHeadroom(prompt, block string) string {
	if block == "" {
		return prompt
	}
	if strings.TrimSpace(prompt) == "" {
		return block
	}
	return prompt + "\n\n" + block
}

// stripTrailingWakeHeadroom removes one trailing [quota headroom] block so a
// retry or failover never duplicates it.
func stripTrailingWakeHeadroom(prompt string) string {
	trimmed := strings.TrimRight(prompt, " \t\n")
	i := strings.LastIndex(trimmed, headroomBlockHeader)
	if i < 0 || (i > 0 && trimmed[i-1] != '\n') {
		return prompt
	}
	rest := trimmed[i+len(headroomBlockHeader):]
	for _, line := range strings.Split(rest, "\n") {
		if line == "" {
			continue
		}
		if !strings.HasPrefix(line, "- ") {
			return prompt
		}
	}
	return strings.TrimRight(trimmed[:i], " \t\n")
}

// AutoPickProfile selects the best eligible child profile for seatClass
// ("lead", "peer", "validator") in workspaceID (#1430 AC3, AC4, AC5).
//
// Ranking (Human decision 2026-12-09): most headroom first within preference
// order. Models with no plan quota ("rate-limit only") are ranked by
// preference order alone.
//
// Skips profiles that are:
//   - disallowed by workspace policy;
//   - in active cooldown;
//   - at or above the exhausted window threshold;
//   - at their per-profile live limit (MaxConcurrentRuns).
//
// If no profile is eligible, returns an error naming every candidate profile
// and its skip reason.
func (reg *Registry) AutoPickProfile(workspaceID int64, seat *store.AgentProfile, seatClass string) (AutoPickResult, error) {
	class := profiles.SeatKind(strings.ToLower(strings.TrimSpace(seatClass)))
	switch class {
	case profiles.SeatLead, profiles.SeatPeer, profiles.SeatValidator:
	default:
		return AutoPickResult{}, fmt.Errorf("profile auto: seatClass must be one of lead, peer, validator, got %q", seatClass)
	}

	ws, err := reg.st.GetWorkspace(workspaceID)
	if err != nil {
		return AutoPickResult{}, fmt.Errorf("profile auto: load workspace %d: %w", workspaceID, err)
	}

	var candidates []store.AgentProfile
	if seat != nil && reg.ToolOn(toolsets.SeatRules) {
		candidates = reg.childProfilesForSeat(*seat)
	} else {
		all, err := reg.st.ListAgentProfiles()
		if err != nil {
			return AutoPickResult{}, fmt.Errorf("profile auto: list profiles: %w", err)
		}
		candidates = all
	}

	now := reg.wakeMeterClock()
	src, staleAfter, _, exhaustPct, prefOrder := reg.headroomConfig()
	liveCounts := reg.LiveRunsByProfile()

	// Filter to requested seat class.
	var matching []store.AgentProfile
	for _, p := range candidates {
		if profiles.SeatKindOf(p) == class {
			matching = append(matching, p)
		}
	}
	if len(matching) == 0 {
		return AutoPickResult{}, fmt.Errorf("no eligible %s profile: no child profiles match seat class %q", class, class)
	}

	// Build preference rank map: configured preferenceOrder first, then the
	// order candidates arrived in (which is ChildProfileIDs order for a seat).
	prefRank := make(map[string]int, len(prefOrder))
	for i, name := range prefOrder {
		if _, exists := prefRank[name]; !exists {
			prefRank[name] = i
		}
	}
	rankOf := func(p store.AgentProfile, fallbackIdx int) int {
		if idx, ok := prefRank[p.Name]; ok {
			return idx
		}
		return len(prefOrder) + fallbackIdx
	}

	type scored struct {
		profile store.AgentProfile
		entry   HeadroomEntry
		prefIdx int
	}
	var eligible []scored
	var rejected []AutoPickRejected

	for idx, p := range matching {
		provTrains := false
		if spec, ok := providers.Default().Get(p.Provider); ok {
			provTrains = spec.TrainsOnData
		}
		if avail, polReason := ProfilePolicyAvailability(ws.Policy, p, provTrains); !avail {
			rejected = append(rejected, AutoPickRejected{
				ProfileID:   p.ID,
				ProfileName: p.Name,
				Reason:      "workspace policy: " + polReason,
			})
			continue
		}

		e := reg.headroomEntryForProfile(p, now, src, staleAfter, exhaustPct, liveCounts)

		if e.CooldownUntil != nil && e.CooldownUntil.After(now) {
			rejected = append(rejected, AutoPickRejected{
				ProfileID:   p.ID,
				ProfileName: p.Name,
				Reason:      fmt.Sprintf("in cooldown until %s", e.CooldownUntil.In(now.Location()).Format("15:04")),
			})
			continue
		}
		if e.Exhausted {
			msg := fmt.Sprintf("window exhausted (%d%% used)", int(math.Round(*e.UsedPct)))
			if e.ResetsAt != nil && e.ResetsAt.After(now) {
				msg = fmt.Sprintf("window exhausted (%d%% used, resets %s)", int(math.Round(*e.UsedPct)), e.ResetsAt.In(now.Location()).Format("15:04"))
			}
			rejected = append(rejected, AutoPickRejected{
				ProfileID:   p.ID,
				ProfileName: p.Name,
				Reason:      msg,
			})
			continue
		}
		if e.LiveLimit != nil && int64(e.LiveRuns) >= *e.LiveLimit {
			rejected = append(rejected, AutoPickRejected{
				ProfileID:   p.ID,
				ProfileName: p.Name,
				Reason:      fmt.Sprintf("at live limit (%d/%d)", e.LiveRuns, *e.LiveLimit),
			})
			continue
		}

		eligible = append(eligible, scored{
			profile: p,
			entry:   e,
			prefIdx: rankOf(p, idx),
		})
	}

	if len(eligible) == 0 {
		parts := make([]string, 0, len(rejected))
		for _, r := range rejected {
			parts = append(parts, fmt.Sprintf("%s (%s)", r.ProfileName, r.Reason))
		}
		return AutoPickResult{Rejected: rejected}, fmt.Errorf("no eligible %s profile: %s", class, strings.Join(parts, "; "))
	}

	// Tier 0: known plan-quota headroom -> higher RemainingPct first, tie-break by prefIdx.
	// Tier 1: rate-limit only -> ranked by prefIdx alone (AC5).
	// Tier 2: unknown plan-quota headroom -> ranked by prefIdx.
	tierOf := func(e HeadroomEntry) int {
		if !e.RateLimitOnly && e.RemainingPct != nil {
			return 0
		}
		if e.RateLimitOnly {
			return 1
		}
		return 2
	}
	sort.SliceStable(eligible, func(i, j int) bool {
		ti, tj := tierOf(eligible[i].entry), tierOf(eligible[j].entry)
		if ti != tj {
			return ti < tj
		}
		if ti == 0 && *eligible[i].entry.RemainingPct != *eligible[j].entry.RemainingPct {
			return *eligible[i].entry.RemainingPct > *eligible[j].entry.RemainingPct
		}
		return eligible[i].prefIdx < eligible[j].prefIdx
	})

	best := eligible[0]
	var reason strings.Builder
	switch {
	case best.entry.RateLimitOnly:
		fmt.Fprintf(&reason, "auto-picked %s (rate-limit only, preference #%d)", best.profile.Name, best.prefIdx+1)
	case best.entry.RemainingPct != nil:
		fmt.Fprintf(&reason, "auto-picked %s (%d%% remaining)", best.profile.Name, int(math.Round(*best.entry.RemainingPct)))
	default:
		fmt.Fprintf(&reason, "auto-picked %s (headroom unknown, preference #%d)", best.profile.Name, best.prefIdx+1)
	}
	if len(rejected) > 0 {
		parts := make([]string, 0, len(rejected))
		for _, r := range rejected {
			parts = append(parts, fmt.Sprintf("%s: %s", r.ProfileName, r.Reason))
		}
		fmt.Fprintf(&reason, "; skipped %s", strings.Join(parts, ", "))
	}

	return AutoPickResult{
		Profile:  best.profile,
		Entry:    best.entry,
		Reason:   reason.String(),
		Rejected: rejected,
	}, nil
}
