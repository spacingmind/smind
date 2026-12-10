package quota

import (
	"context"
	"testing"
	"time"
)

func TestPassiveClaude_MergesFiveHourAndSevenDayWindows(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 5, 15, 12, 0, 0, 0, time.UTC)
	r1 := time.Date(2026, 5, 15, 17, 0, 0, 0, time.UTC)
	r2 := time.Date(2026, 5, 22, 12, 0, 0, 0, time.UTC)

	rep := MergeClaudeRateLimitReport(Report{}, ClaudeRateLimitSignal{
		Status: "allowed", Type: "five_hour", Utilization: 0.25, ResetsAt: r1,
	}, now)
	rep = MergeClaudeRateLimitReport(rep, ClaudeRateLimitSignal{
		Status: "allowed", Type: "seven_day", Utilization: 0.5, ResetsAt: r2,
	}, now)

	if rep.Status != StatusAvailable {
		t.Fatalf("status = %q", rep.Status)
	}
	if len(rep.Windows) != 2 {
		t.Fatalf("windows = %#v", rep.Windows)
	}
	byID := map[string]Window{}
	for _, w := range rep.Windows {
		byID[w.ID] = w
	}
	fh, ok := byID["five_hour"]
	if !ok {
		t.Fatalf("missing five_hour: %#v", rep.Windows)
	}
	if fh.Label != "5-hour" || fh.UsedPct == nil || *fh.UsedPct != 25 {
		t.Fatalf("five_hour = %#v", fh)
	}
	if fh.ResetsAt == nil || !fh.ResetsAt.Equal(r1) {
		t.Fatalf("five_hour reset = %v", fh.ResetsAt)
	}
	if fh.Tone != ToneOK {
		t.Fatalf("five_hour tone = %q", fh.Tone)
	}
	wk, ok := byID["seven_day"]
	if !ok {
		t.Fatalf("missing seven_day: %#v", rep.Windows)
	}
	if wk.Label != "Weekly" || wk.UsedPct == nil || *wk.UsedPct != 50 {
		t.Fatalf("seven_day = %#v", wk)
	}
	if wk.ResetsAt == nil || !wk.ResetsAt.Equal(r2) {
		t.Fatalf("seven_day reset = %v", wk.ResetsAt)
	}
}

func TestPassiveClaude_RejectedStatusMarksWindowExhaustedWithoutUtilization(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 5, 15, 12, 0, 0, 0, time.UTC)
	reset := time.Date(2026, 5, 15, 17, 0, 0, 0, time.UTC)

	rep := MergeClaudeRateLimitReport(Report{}, ClaudeRateLimitSignal{
		Status: "rejected", Type: "five_hour", Utilization: 0, ResetsAt: reset,
	}, now)
	if len(rep.Windows) != 1 {
		t.Fatalf("windows = %#v", rep.Windows)
	}
	w := rep.Windows[0]
	if w.UsedPct == nil || *w.UsedPct != 100 {
		t.Fatalf("used = %v", w.UsedPct)
	}
	if w.Tone != ToneDanger {
		t.Fatalf("tone = %q", w.Tone)
	}
	if w.Status != "rejected" {
		t.Fatalf("status = %q", w.Status)
	}
	if w.RemainingPct == nil || *w.RemainingPct != 0 {
		t.Fatalf("remaining = %v", w.RemainingPct)
	}

	// Absent/zero utilization with rejected must still be exhausted.
	rep2 := MergeClaudeRateLimitReport(Report{}, ClaudeRateLimitSignal{
		Status: "rejected", Type: "seven_day", ResetsAt: reset,
	}, now)
	if rep2.Windows[0].UsedPct == nil || *rep2.Windows[0].UsedPct != 100 {
		t.Fatalf("absent util used = %v", rep2.Windows[0].UsedPct)
	}
}

func TestPassiveClaude_MapsKnownAndUnknownRateLimitTypes(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 5, 15, 12, 0, 0, 0, time.UTC)
	reset := time.Date(2026, 5, 15, 17, 0, 0, 0, time.UTC)

	cases := []struct {
		typ   string
		id    string
		label string
	}{
		{"five_hour", "five_hour", "5-hour"},
		{"seven_day", "seven_day", "Weekly"},
		{"weekly", "weekly", "Weekly"},
		{"seven_day_sonnet", "seven_day_sonnet", "Weekly (Sonnet)"},
		{"seven_day_opus", "seven_day_opus", "Weekly (Opus)"},
		{"overage", "overage", "Overage"},
		{"some_new_limit", "some_new_limit", "Some New Limit"},
	}
	for _, tc := range cases {
		rep := MergeClaudeRateLimitReport(Report{}, ClaudeRateLimitSignal{
			Status: "allowed", Type: tc.typ, Utilization: 0.1, ResetsAt: reset,
		}, now)
		if len(rep.Windows) != 1 {
			t.Fatalf("%s: windows=%#v", tc.typ, rep.Windows)
		}
		w := rep.Windows[0]
		if w.ID != tc.id || w.Label != tc.label {
			t.Fatalf("%s: got id=%q label=%q want id=%q label=%q", tc.typ, w.ID, w.Label, tc.id, tc.label)
		}
	}
}

func TestPassiveClaude_PrunesExpiredWindowsOnMergeAndRead(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 5, 15, 12, 0, 0, 0, time.UTC)
	past := time.Date(2026, 5, 15, 11, 0, 0, 0, time.UTC)
	future := time.Date(2026, 5, 15, 17, 0, 0, 0, time.UTC)

	rep := Report{
		Status:    StatusAvailable,
		FetchedAt: now.Add(-time.Hour),
		Windows: []Window{
			{ID: "five_hour", Label: "5-hour", ResetsAt: &past, UsedPct: ptrFloat64(100), Tone: ToneDanger},
			{ID: "seven_day", Label: "Weekly", ResetsAt: &future, UsedPct: ptrFloat64(20), Tone: ToneOK},
		},
	}

	// Merging a new window should drop the expired one.
	merged := MergeClaudeRateLimitReport(rep, ClaudeRateLimitSignal{
		Status: "allowed", Type: "seven_day", Utilization: 0.3, ResetsAt: future,
	}, now)
	if len(merged.Windows) != 1 {
		t.Fatalf("windows = %#v", merged.Windows)
	}
	if merged.Windows[0].ID != "seven_day" {
		t.Fatalf("kept = %#v", merged.Windows[0])
	}
	if merged.Windows[0].UsedPct == nil || *merged.Windows[0].UsedPct != 30 {
		t.Fatalf("used = %v", merged.Windows[0].UsedPct)
	}

	// Prune on read: an expired-only report becomes empty.
	expiredOnly := Report{
		Status:  StatusAvailable,
		Windows: []Window{{ID: "five_hour", Label: "5-hour", ResetsAt: &past, UsedPct: ptrFloat64(100)}},
	}
	pruned := PruneClaudeRateLimitReport(expiredOnly, now)
	if len(pruned.Windows) != 0 {
		t.Fatalf("pruned windows = %#v", pruned.Windows)
	}
}

func ptrFloat64(v float64) *float64 { return &v }

func TestProviderUsage_RefreshDoesNotClobberPassiveClaudeReport(t *testing.T) {
	f := &fakeInstanceFetcher{}
	f.set(Report{Status: StatusUnavailable, Problem: &Problem{Kind: ProblemNoQuota, Detail: "Updates automatically during Claude runs"}}, nil)
	u, clk := newTestUsage(f)
	defer u.Close()

	now := clk.now()
	reset := now.Add(2 * time.Hour)
	u.Record("claude-native", Report{
		Status:    StatusAvailable,
		FetchedAt: now,
		Windows: []Window{{
			ID: "five_hour", Label: "5-hour", Source: windowSourceObserved,
			Status: "allowed", UsedPct: ptrFloat64(25), RemainingPct: ptrFloat64(75),
			ResetsAt: &reset, Tone: ToneOK,
		}},
	})

	// Force refresh past the floor.
	clk.advance(31 * time.Second)
	res := u.Refresh(context.Background(), "claude-native")
	if res.Report == nil {
		t.Fatalf("report = nil")
	}
	if res.Report.Status != StatusAvailable {
		t.Fatalf("status = %q", res.Report.Status)
	}
	if len(res.Report.Windows) != 1 || res.Report.Windows[0].ID != "five_hour" {
		t.Fatalf("windows = %#v", res.Report.Windows)
	}
	if res.Report.Windows[0].UsedPct == nil || *res.Report.Windows[0].UsedPct != 25 {
		t.Fatalf("used = %v", res.Report.Windows[0].UsedPct)
	}
}

func TestPassiveClaude_UnifiedWindowsInOneEventPopulateAllWindows(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 5, 15, 12, 0, 0, 0, time.UTC)
	r1 := time.Date(2026, 5, 15, 17, 0, 0, 0, time.UTC)
	r2 := time.Date(2026, 5, 22, 12, 0, 0, 0, time.UTC)

	// Event with only unifiedWindows.
	rep := MergeClaudeRateLimitReport(Report{}, ClaudeRateLimitSignal{
		Status: "allowed",
		Windows: []ClaudeRateLimitWindow{
			{Type: "five_hour", Utilization: 0.25, ResetsAt: r1},
			{Type: "seven_day", Utilization: 0.5, ResetsAt: r2},
		},
	}, now)
	if len(rep.Windows) != 2 {
		t.Fatalf("windows = %#v", rep.Windows)
	}
	byID := map[string]Window{}
	for _, w := range rep.Windows {
		byID[w.ID] = w
	}
	if byID["five_hour"].UsedPct == nil || *byID["five_hour"].UsedPct != 25 {
		t.Fatalf("five_hour = %#v", byID["five_hour"])
	}
	if byID["seven_day"].UsedPct == nil || *byID["seven_day"].UsedPct != 50 {
		t.Fatalf("seven_day = %#v", byID["seven_day"])
	}

	// Event with only top-level fields (backcompat).
	rep2 := MergeClaudeRateLimitReport(Report{}, ClaudeRateLimitSignal{
		Status: "allowed", Type: "five_hour", Utilization: 0.10, ResetsAt: r1,
	}, now)
	if len(rep2.Windows) != 1 || rep2.Windows[0].ID != "five_hour" {
		t.Fatalf("top-level windows = %#v", rep2.Windows)
	}
}
