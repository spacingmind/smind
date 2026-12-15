package runs

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/taskrunner"
)

// EfficiencyGapThreshold is the inter-turn gap above which prompt-cache misses
// spike (issue #1171: > 60s, e.g. waiting on a permission prompt or a long command).
const EfficiencyGapThreshold = 60 * time.Second

// RunEfficiency is the per-run efficiency summary computed from stored run
// metadata, run_events, run_usage, and (when present) request_log TTFB samples
// (issue #1171). Every metric whose underlying data is missing is nil
// ("unknown") and never guessed.
type RunEfficiency struct {
	RunID                string     `json:"runId"`
	TaskID               int64      `json:"taskId"`
	ChatID               int64      `json:"chatId,omitempty"`
	Provider             string     `json:"provider"`
	Model                string     `json:"model,omitempty"`
	ProfileID            *int64     `json:"profileId,omitempty"`
	ProfileName          string     `json:"profileName,omitempty"`
	Status               string     `json:"status"`
	StartedAt            time.Time  `json:"startedAt"`
	FinishedAt           *time.Time `json:"finishedAt,omitempty"`
	DurationMs           *int64     `json:"durationMs,omitempty"`
	HistoryPruned        bool       `json:"historyPruned,omitempty"`
	UsageReported        bool       `json:"usageReported"`
	PerTurnUsageReported bool       `json:"perTurnUsageReported"`

	Turns         *int   `json:"turns"`
	TTFTMedianMs  *int64 `json:"ttftMedianMs"`
	TTFTP90Ms     *int64 `json:"ttftP90Ms"`
	TTFTEstimated bool   `json:"ttftEstimated"`

	ToolCalls             *int     `json:"toolCalls"`
	ToolCallsPerTurn      *float64 `json:"toolCallsPerTurn"`
	SameFileEditSplits    *int     `json:"sameFileEditSplits"`
	ReadOnlyShellSearches *int     `json:"readOnlyShellSearches"`
	ReadBytes             *int64   `json:"readBytes"`

	CacheHitRatio  *float64 `json:"cacheHitRatio"`
	LongGaps       *int     `json:"longGaps"`
	MaxGapMs       *int64   `json:"maxGapMs"`
	GapCacheMisses *int     `json:"gapCacheMisses"`

	// Internal fields retained for exact group-level pooling in AggregateRunEfficiency.
	ttftSamples []int64
	cacheNum    int64
	cacheDenom  int64
}

// EfficiencyAggregate summarizes efficiency across completed runs grouped by
// profile or provider. Missing data across a group stays nil ("unknown").
type EfficiencyAggregate struct {
	GroupBy        string `json:"groupBy"`
	Key            string `json:"key"`
	Label          string `json:"label"`
	Provider       string `json:"provider,omitempty"`
	Runs           int    `json:"runs"`
	RunsWithUsage  int    `json:"runsWithUsage"`
	RunsWithEvents int    `json:"runsWithEvents"`

	AvgTurns              *float64 `json:"avgTurns"`
	TTFTMedianMs          *int64   `json:"ttftMedianMs"`
	TTFTP90Ms             *int64   `json:"ttftP90Ms"`
	TTFTEstimated         bool     `json:"ttftEstimated"`
	AvgToolCallsPerTurn   *float64 `json:"avgToolCallsPerTurn"`
	TotalToolCalls        *int     `json:"totalToolCalls"`
	SameFileEditSplits    *int     `json:"sameFileEditSplits"`
	ReadOnlyShellSearches *int     `json:"readOnlyShellSearches"`
	ReadBytes             *int64   `json:"readBytes"`
	CacheHitRatio         *float64 `json:"cacheHitRatio"`
	LongGaps              *int     `json:"longGaps"`
	GapCacheMisses        *int     `json:"gapCacheMisses"`
}

// EfficiencyReport is the response payload for aggregate/profile/provider
// efficiency queries.
type EfficiencyReport struct {
	GroupBy    string                `json:"groupBy"`
	Aggregates []EfficiencyAggregate `json:"aggregates"`
	Runs       []RunEfficiency       `json:"runs"`
	Truncated  bool                  `json:"truncated,omitempty"`
}

// EfficiencyForRun loads runID and computes its per-run efficiency summary.
func EfficiencyForRun(db *store.Store, runID string) (RunEfficiency, error) {
	run, err := db.GetRun(runID)
	if err != nil {
		return RunEfficiency{}, err
	}
	if run.Status == string(StatusRunning) {
		return RunEfficiency{}, fmt.Errorf("run %q is still running; efficiency is computed for completed runs", runID)
	}
	var usage *store.RunUsage
	u, err := db.GetRunUsage(runID)
	if err == nil {
		usage = &u
	} else if !errors.Is(err, sql.ErrNoRows) {
		return RunEfficiency{}, fmt.Errorf("get run usage for %q: %w", runID, err)
	}
	var rawEvents []store.RunEvent
	if run.HistoryPrunedAt == nil {
		rawEvents, err = db.ListRunEventsRaw(runID)
		if err != nil {
			return RunEfficiency{}, fmt.Errorf("list run events for %q: %w", runID, err)
		}
	}
	ttfb, err := db.ListRequestLogTTFBBySession(runID)
	if err != nil {
		return RunEfficiency{}, err
	}
	profileName := ""
	if run.ProfileID != 0 {
		if prof, err := db.GetAgentProfile(run.ProfileID); err == nil {
			profileName = prof.Name
		}
	}
	eff := ComputeRunEfficiency(run, rawEvents, usage, ttfb)
	eff.ProfileName = profileName
	return eff, nil
}

// EfficiencySummary computes per-run efficiency and per-profile/provider
// aggregates for completed user runs matching filter.
func EfficiencySummary(db *store.Store, filter store.CompletedRunsFilter, groupBy string) (EfficiencyReport, error) {
	if groupBy == "" {
		groupBy = "profile"
	}
	if groupBy != "profile" && groupBy != "provider" {
		return EfficiencyReport{}, fmt.Errorf("invalid groupBy %q (want profile or provider)", groupBy)
	}
	completed, truncated, err := db.ListCompletedRuns(filter)
	if err != nil {
		return EfficiencyReport{}, err
	}
	profileNames := map[int64]string{}
	if profiles, err := db.ListAgentProfiles(); err == nil {
		for _, p := range profiles {
			profileNames[p.ID] = p.Name
		}
	}
	ids := make([]string, len(completed))
	for i, r := range completed {
		ids[i] = r.ID
	}
	usageByRun, err := db.ListRunUsage(ids)
	if err != nil {
		return EfficiencyReport{}, err
	}

	items := make([]RunEfficiency, 0, len(completed))
	for _, r := range completed {
		var u *store.RunUsage
		if row, ok := usageByRun[r.ID]; ok {
			cp := row
			u = &cp
		}
		var rawEvents []store.RunEvent
		if r.HistoryPrunedAt == nil {
			rawEvents, err = db.ListRunEventsRaw(r.ID)
			if err != nil {
				return EfficiencyReport{}, fmt.Errorf("list run events for %q: %w", r.ID, err)
			}
		}
		ttfb, err := db.ListRequestLogTTFBBySession(r.ID)
		if err != nil {
			return EfficiencyReport{}, err
		}
		eff := ComputeRunEfficiency(r, rawEvents, u, ttfb)
		if r.ProfileID != 0 {
			eff.ProfileName = profileNames[r.ProfileID]
		}
		items = append(items, eff)
	}

	aggs := AggregateRunEfficiency(items, groupBy)
	return EfficiencyReport{
		GroupBy:    groupBy,
		Aggregates: aggs,
		Runs:       items,
		Truncated:  truncated,
	}, nil
}

type effToolRecord struct {
	name            string
	title           string
	isEdit          bool
	editPath        string
	isRead          bool
	isReadOnlyShell bool
	resultBytes     int64
}

type effTurnUsage struct {
	usage        *taskrunner.Usage
	afterLongGap bool
}

// ComputeRunEfficiency derives a RunEfficiency summary purely from the run row,
// its stored raw run_events rows (preserving skeleton payload sizes), its
// run_usage row (nil if none), and any router request_log TTFB samples.
func ComputeRunEfficiency(run store.Run, rawEvents []store.RunEvent, usage *store.RunUsage, routerTTFBMs []int64) RunEfficiency {
	out := RunEfficiency{
		RunID:      run.ID,
		TaskID:     run.TaskID,
		ChatID:     run.ChatID,
		Provider:   run.Provider,
		Model:      run.Model,
		Status:     run.Status,
		StartedAt:  run.StartedAt,
		FinishedAt: run.FinishedAt,
	}
	if run.ProfileID != 0 {
		id := run.ProfileID
		out.ProfileID = &id
	}
	if run.FinishedAt != nil && !run.StartedAt.IsZero() {
		ms := run.FinishedAt.Sub(run.StartedAt).Milliseconds()
		if ms < 0 {
			ms = 0
		}
		out.DurationMs = &ms
	}
	if usage != nil && usage.Model != nil && *usage.Model != "" && out.Model == "" {
		out.Model = *usage.Model
	}

	// Pruned history with no remaining events: leave event-derived fields nil.
	if run.HistoryPrunedAt != nil && len(rawEvents) == 0 {
		out.HistoryPruned = true
		applyRunLevelUsage(&out, usage, nil)
		return out
	}

	var (
		turns                   int
		inTurn                  bool
		turnPromptAt            = run.StartedAt
		lastTurnEndAt           time.Time
		pendingGapAfterPrevTurn bool
		longGaps                int
		maxGapMs                int64 = -1
		ttftSamples             []int64
		toolRecords             = map[string]*effToolRecord{}
		toolOrder               []string
		anonToolSeq             int
		turnUsageSamples        []effTurnUsage
		sawAssistantEvent       bool
		lastEventUsage          *taskrunner.Usage
	)

	startTurn := func(ts time.Time) {
		turns++
		inTurn = true
		sawAssistantEvent = true
		if !lastTurnEndAt.IsZero() && !ts.IsZero() {
			gap := ts.Sub(lastTurnEndAt)
			if gap >= 0 {
				gapMs := gap.Milliseconds()
				if gapMs > maxGapMs {
					maxGapMs = gapMs
				}
				if gap > EfficiencyGapThreshold {
					longGaps++
					pendingGapAfterPrevTurn = true
				} else {
					pendingGapAfterPrevTurn = false
				}
			}
		}
		if !turnPromptAt.IsZero() && !ts.IsZero() && !ts.Before(turnPromptAt) {
			ttftSamples = append(ttftSamples, ts.Sub(turnPromptAt).Milliseconds())
		}
	}

	for _, raw := range rawEvents {
		var p persistedEvent
		if err := json.Unmarshal([]byte(raw.EventData), &p); err != nil {
			continue
		}
		ts := raw.CreatedAt

		switch p.Type {
		case taskrunner.EventTypeText, taskrunner.EventTypeThinking:
			if !inTurn {
				startTurn(ts)
			}
			if !ts.IsZero() {
				lastTurnEndAt = ts
			}

		case taskrunner.EventTypeToolCall:
			id := p.ToolCallID
			if id == "" {
				anonToolSeq++
				id = fmt.Sprintf("anon-%d", anonToolSeq)
			}
			rec, existed := toolRecords[id]
			isCompletion := p.ToolStatus == taskrunner.ToolStatusSuccess ||
				p.ToolStatus == taskrunner.ToolStatusFailure ||
				len(p.ToolResult) > 0 ||
				(p.Skel != nil && p.Skel.Out != nil)

			if !existed {
				if !inTurn {
					startTurn(ts)
				}
				rec = &effToolRecord{}
				toolRecords[id] = rec
				toolOrder = append(toolOrder, id)
				if !isCompletion && !ts.IsZero() {
					lastTurnEndAt = ts
				}
			}
			classifyToolCall(rec, p.ToolName, p.ToolTitle, p.ToolInput)

			if isCompletion {
				if n := toolResultByteCount(p); n > rec.resultBytes {
					rec.resultBytes = n
				}
				// Tool results return to the model, ending this assistant step so
				// the next model output starts a new turn.
				inTurn = false
				if !ts.IsZero() {
					turnPromptAt = ts
					if lastTurnEndAt.IsZero() {
						lastTurnEndAt = ts
					}
				}
			}

		case taskrunner.EventTypeUserMessage, taskrunner.EventTypeUserSteer:
			inTurn = false
			if !ts.IsZero() {
				turnPromptAt = ts
			}

		case taskrunner.EventTypePermissionRequest:
			if lastTurnEndAt.IsZero() && !ts.IsZero() {
				lastTurnEndAt = ts
			}

		case taskrunner.EventTypePermissionResolved:
			if !ts.IsZero() {
				turnPromptAt = ts
			}

		case taskrunner.EventTypeUsage:
			if p.Usage != nil && p.Usage.Source != taskrunner.UsageSourceNotReported {
				lastEventUsage = p.Usage
				turnUsageSamples = append(turnUsageSamples, effTurnUsage{
					usage:        p.Usage,
					afterLongGap: pendingGapAfterPrevTurn,
				})
				// Reset once consumed by a mid-run usage report so a subsequent
				// short-gap turn does not inherit the earlier gap flag.
				pendingGapAfterPrevTurn = false
			}

		case taskrunner.EventTypeDone:
			if !sawAssistantEvent && lastEventUsage != nil && lastEventUsage.Output != nil && *lastEventUsage.Output > 0 {
				turns = 1
			}
		}
	}

	out.Turns = effIntPtr(turns)
	toolCount := len(toolOrder)
	out.ToolCalls = effIntPtr(toolCount)
	if turns > 0 {
		v := float64(toolCount) / float64(turns)
		out.ToolCallsPerTurn = &v
	}

	// Tool fragmentation & read volume.
	editCounts := map[string]int{}
	var readOnlyShell int
	var readBytes int64
	for _, id := range toolOrder {
		rec := toolRecords[id]
		if rec.isEdit && rec.editPath != "" {
			editCounts[rec.editPath]++
		}
		if rec.isReadOnlyShell {
			readOnlyShell++
		}
		if rec.isRead || rec.isReadOnlyShell {
			readBytes += rec.resultBytes
		}
	}
	var splits int
	for _, n := range editCounts {
		if n > 1 {
			splits += n - 1
		}
	}
	out.SameFileEditSplits = effIntPtr(splits)
	out.ReadOnlyShellSearches = effIntPtr(readOnlyShell)
	out.ReadBytes = effInt64Ptr(readBytes)

	out.LongGaps = effIntPtr(longGaps)
	if maxGapMs >= 0 {
		out.MaxGapMs = effInt64Ptr(maxGapMs)
	}

	// TTFT: prefer exact router request_log samples; otherwise estimate from run_events.
	if len(routerTTFBMs) > 0 {
		med, p90 := percentiles(routerTTFBMs)
		out.TTFTMedianMs = effInt64Ptr(med)
		out.TTFTP90Ms = effInt64Ptr(p90)
		out.TTFTEstimated = false
		out.ttftSamples = append([]int64(nil), routerTTFBMs...)
	} else if len(ttftSamples) > 0 {
		med, p90 := percentiles(ttftSamples)
		out.TTFTMedianMs = effInt64Ptr(med)
		out.TTFTP90Ms = effInt64Ptr(p90)
		out.TTFTEstimated = true
		out.ttftSamples = ttftSamples
	}

	// Per-turn cache miss detection after >60s gaps. Only known when the run
	// recorded per-turn usage reports (>= 2 EventTypeUsage with prompt tokens);
	// otherwise left nil ("unknown", never guessed).
	perTurnCount := 0
	for _, s := range turnUsageSamples {
		if _, _, ok := usageCacheFraction(s.usage.Input, s.usage.CachedInput, s.usage.CacheWrite); ok {
			perTurnCount++
		}
	}

	// Usage & prompt-cache efficiency: prefer the authoritative run_usage row
	// when present; if absent and per-turn usage events exist, pool them across
	// all turns rather than using only the final turn's report.
	if usage != nil && usage.Source != string(taskrunner.UsageSourceNotReported) && runUsageHasAnyMetric(*usage) {
		applyRunLevelUsage(&out, usage, nil)
	} else if perTurnCount >= 2 {
		out.UsageReported = true
		var sumNum, sumDenom int64
		for _, s := range turnUsageSamples {
			if num, denom, ok := usageCacheFraction(s.usage.Input, s.usage.CachedInput, s.usage.CacheWrite); ok {
				sumNum += num
				sumDenom += denom
			}
		}
		if sumDenom > 0 {
			r := float64(sumNum) / float64(sumDenom)
			out.CacheHitRatio = &r
			out.cacheNum = sumNum
			out.cacheDenom = sumDenom
		}
	} else {
		applyRunLevelUsage(&out, usage, lastEventUsage)
	}

	if perTurnCount >= 2 {
		out.PerTurnUsageReported = true
		var misses int
		var prevRatio *float64
		for _, s := range turnUsageSamples {
			num, denom, ok := usageCacheFraction(s.usage.Input, s.usage.CachedInput, s.usage.CacheWrite)
			if !ok {
				continue
			}
			ratio := float64(num) / float64(denom)
			if s.afterLongGap {
				if ratio < 0.5 || (prevRatio != nil && *prevRatio-ratio >= 0.25) {
					misses++
				}
			}
			r := ratio
			prevRatio = &r
		}
		out.GapCacheMisses = effIntPtr(misses)
	}

	return out
}

func applyRunLevelUsage(out *RunEfficiency, row *store.RunUsage, fallback *taskrunner.Usage) {
	if row != nil && row.Source != string(taskrunner.UsageSourceNotReported) && runUsageHasAnyMetric(*row) {
		out.UsageReported = true
		if num, denom, ok := usageCacheFraction(row.InputTokens, row.CachedInputTokens, row.CacheWriteTokens); ok {
			r := float64(num) / float64(denom)
			out.CacheHitRatio = &r
			out.cacheNum = num
			out.cacheDenom = denom
		}
		return
	}
	if fallback != nil && fallback.Source != taskrunner.UsageSourceNotReported && taskUsageHasAnyMetric(*fallback) {
		out.UsageReported = true
		if num, denom, ok := usageCacheFraction(fallback.Input, fallback.CachedInput, fallback.CacheWrite); ok {
			r := float64(num) / float64(denom)
			out.CacheHitRatio = &r
			out.cacheNum = num
			out.cacheDenom = denom
		}
	}
}

func runUsageHasAnyMetric(u store.RunUsage) bool {
	return u.InputTokens != nil || u.CachedInputTokens != nil || u.CacheWriteTokens != nil ||
		u.OutputTokens != nil || u.ReasoningTokens != nil || u.CostUSD != nil
}

func taskUsageHasAnyMetric(u taskrunner.Usage) bool {
	return u.Input != nil || u.CachedInput != nil || u.CacheWrite != nil ||
		u.Output != nil || u.Reasoning != nil || u.CostUSD != nil
}

// usageCacheFraction applies smind's normalized cache-share formula (matching
// web usage-history.ts and wake meter): cached / (input + cached + cacheWrite).
// Unknown input or cached, or zero denominator, returns ok=false (never 0%).
func usageCacheFraction(in, cached, cacheWrite *int64) (num, denom int64, ok bool) {
	if in == nil || cached == nil {
		return 0, 0, false
	}
	var cw int64
	if cacheWrite != nil && *cacheWrite > 0 {
		cw = *cacheWrite
	}
	d := *in + *cached + cw
	if d <= 0 {
		return 0, 0, false
	}
	return *cached, d, true
}

// AggregateRunEfficiency rolls per-run summaries into per-profile or
// per-provider aggregates.
func AggregateRunEfficiency(items []RunEfficiency, groupBy string) []EfficiencyAggregate {
	type bucket struct {
		key             string
		label           string
		provider        string
		runs            int
		runsWithUsage   int
		runsWithEvents  int
		sumTurns        int
		turnsRuns       int
		ttftSamples     []int64
		ttftEstimated   bool
		sumToolCalls    int
		toolRuns        int
		sumSplits       int
		sumShellSearch  int
		sumReadBytes    int64
		sumLongGaps     int
		cacheNum        int64
		cacheDenom      int64
		sumGapMisses    int
		gapMissKnownRun int
	}

	buckets := map[string]*bucket{}
	for _, it := range items {
		var key, label, prov string
		if groupBy == "provider" {
			key = it.Provider
			if key == "" {
				key = "unknown"
			}
			label = key
			prov = it.Provider
		} else {
			if it.ProfileID != nil && *it.ProfileID != 0 {
				key = strconv.FormatInt(*it.ProfileID, 10)
				label = it.ProfileName
				if label == "" {
					label = fmt.Sprintf("Profile #%d", *it.ProfileID)
				}
			} else {
				key = "none"
				label = "No profile"
			}
			prov = it.Provider
		}

		b, ok := buckets[key]
		if !ok {
			b = &bucket{key: key, label: label, provider: prov}
			buckets[key] = b
		} else if b.provider != prov {
			b.provider = ""
		}

		b.runs++
		if it.UsageReported {
			b.runsWithUsage++
		}
		if !it.HistoryPruned && it.Turns != nil {
			b.runsWithEvents++
			b.sumTurns += *it.Turns
			b.turnsRuns++
		}
		if len(it.ttftSamples) > 0 {
			b.ttftSamples = append(b.ttftSamples, it.ttftSamples...)
			if it.TTFTEstimated {
				b.ttftEstimated = true
			}
		} else if it.TTFTMedianMs != nil {
			b.ttftSamples = append(b.ttftSamples, *it.TTFTMedianMs)
			if it.TTFTEstimated {
				b.ttftEstimated = true
			}
		}
		if it.ToolCalls != nil {
			b.sumToolCalls += *it.ToolCalls
			b.toolRuns++
		}
		if it.SameFileEditSplits != nil {
			b.sumSplits += *it.SameFileEditSplits
		}
		if it.ReadOnlyShellSearches != nil {
			b.sumShellSearch += *it.ReadOnlyShellSearches
		}
		if it.ReadBytes != nil {
			b.sumReadBytes += *it.ReadBytes
		}
		if it.LongGaps != nil {
			b.sumLongGaps += *it.LongGaps
		}
		if it.cacheDenom > 0 {
			b.cacheNum += it.cacheNum
			b.cacheDenom += it.cacheDenom
		}
		if it.GapCacheMisses != nil {
			b.sumGapMisses += *it.GapCacheMisses
			b.gapMissKnownRun++
		}
	}

	out := make([]EfficiencyAggregate, 0, len(buckets))
	for _, b := range buckets {
		agg := EfficiencyAggregate{
			GroupBy:        groupBy,
			Key:            b.key,
			Label:          b.label,
			Provider:       b.provider,
			Runs:           b.runs,
			RunsWithUsage:  b.runsWithUsage,
			RunsWithEvents: b.runsWithEvents,
		}
		if b.turnsRuns > 0 {
			v := float64(b.sumTurns) / float64(b.turnsRuns)
			agg.AvgTurns = &v
		}
		if len(b.ttftSamples) > 0 {
			med, p90 := percentiles(b.ttftSamples)
			agg.TTFTMedianMs = effInt64Ptr(med)
			agg.TTFTP90Ms = effInt64Ptr(p90)
			agg.TTFTEstimated = b.ttftEstimated
		}
		if b.toolRuns > 0 {
			agg.TotalToolCalls = effIntPtr(b.sumToolCalls)
			agg.SameFileEditSplits = effIntPtr(b.sumSplits)
			agg.ReadOnlyShellSearches = effIntPtr(b.sumShellSearch)
			agg.ReadBytes = effInt64Ptr(b.sumReadBytes)
			agg.LongGaps = effIntPtr(b.sumLongGaps)
			if b.sumTurns > 0 {
				v := float64(b.sumToolCalls) / float64(b.sumTurns)
				agg.AvgToolCallsPerTurn = &v
			}
		}
		if b.cacheDenom > 0 {
			v := float64(b.cacheNum) / float64(b.cacheDenom)
			agg.CacheHitRatio = &v
		}
		if b.gapMissKnownRun > 0 {
			agg.GapCacheMisses = effIntPtr(b.sumGapMisses)
		}
		out = append(out, agg)
	}

	sort.Slice(out, func(i, j int) bool {
		if out[i].Runs != out[j].Runs {
			return out[i].Runs > out[j].Runs
		}
		if out[i].Label != out[j].Label {
			return out[i].Label < out[j].Label
		}
		return out[i].Key < out[j].Key
	})
	return out
}

func classifyToolCall(rec *effToolRecord, toolName, toolTitle string, toolInput json.RawMessage) {
	if toolName != "" {
		rec.name = strings.ToLower(strings.TrimSpace(toolName))
	}
	if toolTitle != "" {
		rec.title = toolTitle
	}
	name := rec.name
	if name == "" {
		return
	}

	if isEditToolName(name) {
		rec.isEdit = true
		if p := extractToolFilePath(toolInput); p != "" {
			rec.editPath = filepath.Clean(p)
		}
	}
	if isReadToolName(name) {
		rec.isRead = true
	}
	if isShellToolName(name) {
		cmd := extractShellCommand(toolInput, rec.title)
		if cmd != "" && isReadOnlySearchCommand(cmd) {
			rec.isReadOnlyShell = true
		}
	}
}

func isEditToolName(name string) bool {
	switch name {
	case "edit", "write", "multiedit", "apply_patch", "patch", "notebookedit", "write_file", "edit_file":
		return true
	}
	return strings.HasSuffix(name, "__edit") || strings.HasSuffix(name, "__write") ||
		strings.HasSuffix(name, "__edit_file") || strings.HasSuffix(name, "__write_file") ||
		strings.HasSuffix(name, "__apply_patch")
}

func isReadToolName(name string) bool {
	switch name {
	case "read", "read_file", "view", "view_file", "glob", "grep", "search", "find", "ls", "list_dir",
		"file_read", "file_list", "webfetch", "web_fetch", "fetch":
		return true
	}
	return strings.HasSuffix(name, "__read") || strings.HasSuffix(name, "__read_file") ||
		strings.HasSuffix(name, "__grep") || strings.HasSuffix(name, "__glob") ||
		strings.HasSuffix(name, "__search")
}

func isShellToolName(name string) bool {
	switch name {
	case "bash", "shell", "execute", "exec", "command", "run_command", "terminal":
		return true
	}
	return strings.HasSuffix(name, "__bash") || strings.HasSuffix(name, "__run_command") ||
		strings.HasSuffix(name, "__execute")
}

func extractToolFilePath(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		return ""
	}
	for _, key := range []string{"file_path", "filePath", "path", "target_file", "filename", "file"} {
		if v, ok := m[key].(string); ok && strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func extractShellCommand(raw json.RawMessage, title string) string {
	if len(raw) > 0 {
		var m map[string]any
		if err := json.Unmarshal(raw, &m); err == nil {
			for _, key := range []string{"command", "cmd", "commandLine", "script"} {
				if v, ok := m[key].(string); ok && strings.TrimSpace(v) != "" {
					return strings.TrimSpace(v)
				}
			}
		}
	}
	return strings.TrimSpace(title)
}

// isReadOnlySearchCommand reports whether a shell command looks like a
// read-only search/inspect command (rg, grep, find, fd, ls, cat, head, tail,
// git grep/status/diff/log/show, etc.) without shell redirection or mutation.
func isReadOnlySearchCommand(cmd string) bool {
	trimmed := strings.TrimSpace(cmd)
	if trimmed == "" {
		return false
	}
	// Reject commands with output redirection or mutating subcommands.
	for _, bad := range []string{">", "| tee", " tee ", "rm ", "mv ", "cp ", "chmod ", "chown ", "mkdir ", "touch ", "git add", "git commit", "git push", "git checkout", "git reset"} {
		if strings.Contains(trimmed, bad) {
			return false
		}
	}
	// Evaluate the first pipeline segment (strip leading env vars / cd ... &&).
	seg := trimmed
	if idx := strings.Index(seg, "&&"); idx >= 0 {
		left := strings.TrimSpace(seg[:idx])
		if strings.HasPrefix(left, "cd ") {
			seg = strings.TrimSpace(seg[idx+2:])
		}
	}
	if idx := strings.Index(seg, "|"); idx >= 0 {
		seg = strings.TrimSpace(seg[:idx])
	}
	fields := strings.Fields(seg)
	// Skip leading VAR=val prefixes.
	for len(fields) > 0 && strings.Contains(fields[0], "=") && !strings.HasPrefix(fields[0], "-") {
		fields = fields[1:]
	}
	if len(fields) == 0 {
		return false
	}
	bin := filepath.Base(fields[0])
	switch bin {
	case "rg", "grep", "egrep", "fgrep", "ag", "ack", "find", "fd", "ls", "tree",
		"cat", "head", "tail", "wc", "stat", "file", "awk", "nl":
		return true
	case "sed":
		// sed -n is read-only printing; sed -i edits in place.
		for _, f := range fields[1:] {
			if strings.HasPrefix(f, "-i") {
				return false
			}
		}
		return true
	case "git":
		if len(fields) < 2 {
			return false
		}
		switch fields[1] {
		case "grep", "status", "diff", "log", "show", "ls-files", "rev-parse", "branch":
			return true
		}
	}
	return false
}

func toolResultByteCount(p persistedEvent) int64 {
	if p.Skel != nil && p.Skel.Out != nil && p.Skel.Out.N > 0 {
		return p.Skel.Out.N
	}
	if len(p.ToolResult) == 0 {
		return 0
	}
	// If ToolResult is a JSON string, count the decoded text bytes; otherwise raw JSON bytes.
	var s string
	if err := json.Unmarshal(p.ToolResult, &s); err == nil {
		return int64(len(s))
	}
	return int64(len(p.ToolResult))
}

func percentiles(samples []int64) (median, p90 int64) {
	sorted := append([]int64(nil), samples...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i] < sorted[j] })
	n := len(sorted)
	if n == 0 {
		return 0, 0
	}
	if n%2 == 1 {
		median = sorted[n/2]
	} else {
		median = (sorted[n/2-1] + sorted[n/2]) / 2
	}
	idx90 := int(math.Ceil(0.9*float64(n))) - 1
	if idx90 < 0 {
		idx90 = 0
	}
	if idx90 >= n {
		idx90 = n - 1
	}
	return median, sorted[idx90]
}

func effIntPtr(v int) *int       { return &v }
func effInt64Ptr(v int64) *int64 { return &v }
