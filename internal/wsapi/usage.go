package wsapi

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/spacingmind/smind/internal/store"
)

// usageSummaryEntry is the wire shape of one usage.summary row --
// store.RunUsageSummary field-for-field, camelCase. Scope is always "runs"
// since the model proxy and its request log were removed (#1442).
type usageSummaryEntry struct {
	Scope            string   `json:"scope"`
	Key              string   `json:"key"`
	Count            int64    `json:"count"`
	InputTokens      int64    `json:"inputTokens"`
	OutputTokens     int64    `json:"outputTokens"`
	CacheReadTokens  int64    `json:"cacheReadTokens"`
	CacheWriteTokens int64    `json:"cacheWriteTokens"`
	ReasoningTokens  int64    `json:"reasoningTokens"`
	CostUSD          *float64 `json:"costUsd,omitempty"`
	Unreported       []string `json:"unreported,omitempty"`
	// Providers is only carried by runs rows: the distinct providers behind the group.
	Providers []string `json:"providers,omitempty"`
}

func runUsageSummaryEntryFrom(u store.RunUsageSummary) usageSummaryEntry {
	return usageSummaryEntry{
		Scope: usageScopeRuns,
		Key:   u.Key, Count: u.Count, InputTokens: u.InputTokens, OutputTokens: u.OutputTokens,
		CacheReadTokens: u.CacheReadTokens, CacheWriteTokens: u.CacheWriteTokens,
		ReasoningTokens: u.ReasoningTokens, CostUSD: u.CostUSD, Unreported: u.Unreported, Providers: u.Providers,
	}
}

// usage.summary scopes: per-run usage reported by agents (run_usage).
// "all" is kept as a synonym of "runs" for existing callers; "proxy" (the
// model proxy's request log) was removed with the proxy (#1442).
const (
	usageScopeRuns = "runs"
	usageScopeAll  = "all"
)

// handleUsageSummary aggregates per-run usage matching since/until (since
// inclusive, until exclusive) into one row per distinct value of groupBy
// (workspace|task|chat|run|provider|model). The result is always an
// array, each row tagged with its scope.
func handleUsageSummary(db *store.Store) handlerFunc {
	return func(_ context.Context, _ *requestContext, raw json.RawMessage) (any, error) {
		if db == nil {
			return nil, fmt.Errorf("usage.summary: store is unavailable")
		}
		var p struct {
			Since   string `json:"since"`
			Until   string `json:"until"`
			GroupBy string `json:"groupBy"`
			Scope   string `json:"scope"`
		}
		if err := json.Unmarshal(raw, &p); err != nil {
			return nil, fmt.Errorf("usage.summary: invalid params: %w", err)
		}
		if p.GroupBy == "" {
			return nil, fmt.Errorf("usage.summary: groupBy is required")
		}
		switch p.Scope {
		case "", usageScopeRuns, usageScopeAll:
		case "proxy":
			return nil, fmt.Errorf("usage.summary: scope proxy was removed with the model proxy; use runs")
		default:
			return nil, fmt.Errorf("usage.summary: invalid scope %q (want runs or all)", p.Scope)
		}
		if !store.IsRunUsageGroupBy(p.GroupBy) {
			return nil, fmt.Errorf("usage.summary: invalid groupBy %q (want workspace, task, chat, run, provider or model)", p.GroupBy)
		}

		since, err := parseUsageTime("usage.summary", "since", p.Since)
		if err != nil {
			return nil, err
		}
		until, err := parseUsageTime("usage.summary", "until", p.Until)
		if err != nil {
			return nil, err
		}

		result := []usageSummaryEntry{}
		rows, err := db.SummarizeRunUsage(since, until, p.GroupBy)
		if err != nil {
			return nil, fmt.Errorf("usage.summary: %w", err)
		}
		for _, r := range rows {
			result = append(result, runUsageSummaryEntryFrom(r))
		}
		return result, nil
	}
}

// learningUsageResult is usage.learning's result: the "Learning" bucket
// (ADR-0026) -- usage of system runs, which usage.summary excludes.
type learningUsageResult struct {
	Runs         int     `json:"runs"`
	InputTokens  int64   `json:"inputTokens"`
	OutputTokens int64   `json:"outputTokens"`
	CostUSD      float64 `json:"costUsd"`
}

// handleUsageLearning totals system-run usage over since/until (same
// semantics as usage.summary). It is its own method because usage.summary's
// result is a bare array, so an additive object field would break every
// existing consumer (CLI, MCP, UI).
func handleUsageLearning(db *store.Store) handlerFunc {
	return func(_ context.Context, _ *requestContext, raw json.RawMessage) (any, error) {
		if db == nil {
			return nil, fmt.Errorf("usage.learning: store is unavailable")
		}
		var p struct {
			Since string `json:"since"`
			Until string `json:"until"`
		}
		if len(raw) > 0 {
			if err := json.Unmarshal(raw, &p); err != nil {
				return nil, fmt.Errorf("usage.learning: invalid params: %w", err)
			}
		}
		since, err := parseUsageTime("usage.learning", "since", p.Since)
		if err != nil {
			return nil, err
		}
		until, err := parseUsageTime("usage.learning", "until", p.Until)
		if err != nil {
			return nil, err
		}
		n, in, out, cost, err := db.SummarizeLearningUsageWindow(since, until)
		if err != nil {
			return nil, fmt.Errorf("usage.learning: %w", err)
		}
		return learningUsageResult{Runs: n, InputTokens: in, OutputTokens: out, CostUSD: cost}, nil
	}
}

// handleUsageProbe totals probe-run usage over since/until: the "Probe" bucket
// (ADR-0037 section 5), separate from the Learning bucket and the user
// buckets. Same params and result shape as usage.learning.
func handleUsageProbe(db *store.Store) handlerFunc {
	return func(_ context.Context, _ *requestContext, raw json.RawMessage) (any, error) {
		if db == nil {
			return nil, fmt.Errorf("usage.probe: store is unavailable")
		}
		var p struct {
			Since string `json:"since"`
			Until string `json:"until"`
		}
		if len(raw) > 0 {
			if err := json.Unmarshal(raw, &p); err != nil {
				return nil, fmt.Errorf("usage.probe: invalid params: %w", err)
			}
		}
		since, err := parseUsageTime("usage.probe", "since", p.Since)
		if err != nil {
			return nil, err
		}
		until, err := parseUsageTime("usage.probe", "until", p.Until)
		if err != nil {
			return nil, err
		}
		n, in, out, cost, err := db.SummarizeProbeUsageWindow(since, until)
		if err != nil {
			return nil, fmt.Errorf("usage.probe: %w", err)
		}
		return learningUsageResult{Runs: n, InputTokens: in, OutputTokens: out, CostUSD: cost}, nil
	}
}

// parseUsageTime parses an optional RFC3339 timestamp param (empty ->
// nil, an open bound), naming method/field in any error so
// usage.summary's since/until both report which one failed.
func parseUsageTime(method, field, value string) (*time.Time, error) {
	if value == "" {
		return nil, nil
	}
	t, err := time.Parse(time.RFC3339, value)
	if err != nil {
		return nil, fmt.Errorf("%s: invalid %s: %w", method, field, err)
	}
	return &t, nil
}
