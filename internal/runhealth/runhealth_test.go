package runhealth

import (
	"encoding/json"
	"reflect"
	"sort"
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/config"
	"github.com/spacingmind/smind/internal/store"
)

var t0 = time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)

func i64(n int64) *int64 { return &n }

func fact(id string, started, last time.Time) store.RunHealthRow {
	return store.RunHealthRow{RunID: id, TaskID: 1, TaskTitle: "t", StartedAt: started, LastEventAt: last}
}

func has(r Row, v string) bool {
	for _, x := range r.Verdicts {
		if x == v {
			return true
		}
	}
	return false
}

func TestRunHealth_StaleAfterNoEvents(t *testing.T) {
	th := FromConfig(config.DefaultHealth())
	now := t0
	facts := []store.RunHealthRow{
		fact("fresh", now.Add(-time.Hour), now.Add(-14*time.Minute-59*time.Second)),
		fact("edge", now.Add(-time.Hour), now.Add(-15*time.Minute)),
		fact("quiet", now.Add(-time.Hour), now.Add(-40*time.Minute)),
	}
	rows := Build(facts, nil, now, th)
	if has(rows[0], VerdictStale) {
		t.Errorf("14m59s idle = %v, want not STALE", rows[0].Verdicts)
	}
	if !has(rows[1], VerdictStale) || !has(rows[2], VerdictStale) {
		t.Errorf("15m and 40m idle = %v / %v, want STALE", rows[1].Verdicts, rows[2].Verdicts)
	}
	if rows[2].IdleMinutes != 40 {
		t.Errorf("IdleMinutes = %d, want 40", rows[2].IdleMinutes)
	}
	// The threshold is a parameter: 60m turns the 40m run healthy again.
	th.Stale = time.Hour
	if rows := Build(facts[2:], nil, now, th); has(rows[0], VerdictStale) {
		t.Errorf("40m idle with a 60m threshold = %v, want not STALE", rows[0].Verdicts)
	}
}

func TestRunHealth_OverdueBySize(t *testing.T) {
	th := FromConfig(config.DefaultHealth())
	now := t0
	mk := func(id string, size *int64, validator bool, age time.Duration) store.RunHealthRow {
		f := fact(id, now.Add(-age), now)
		f.TaskSize, f.Validator = size, validator
		return f
	}
	tests := []struct {
		name    string
		f       store.RunHealthRow
		overdue bool
		kind    string
	}{
		{"S under 2h", mk("a", i64(1), false, 119*time.Minute), false, "S"},
		{"S over 2h", mk("b", i64(1), false, 121*time.Minute), true, "S"},
		{"M under 4h", mk("c", i64(4), false, 3*time.Hour), false, "M"},
		{"M over 4h", mk("d", i64(4), false, 241*time.Minute), true, "M"},
		{"L under 8h", mk("e", i64(7), false, 7*time.Hour), false, "L"},
		{"L over 8h", mk("f", i64(7), false, 481*time.Minute), true, "L"},
		{"unscored uses M", mk("g", nil, false, 241*time.Minute), true, ""},
		{"validator over 45m", mk("h", i64(7), true, 46*time.Minute), true, "validator"},
		{"validator under 45m", mk("i", i64(1), true, 44*time.Minute), false, "validator"},
	}
	for _, tc := range tests {
		r := Build([]store.RunHealthRow{tc.f}, nil, now, th)[0]
		if got := has(r, VerdictOverdue); got != tc.overdue {
			t.Errorf("%s: OVERDUE = %v (verdicts %v), want %v", tc.name, got, r.Verdicts, tc.overdue)
		}
		if r.Kind != tc.kind {
			t.Errorf("%s: kind = %q, want %q", tc.name, r.Kind, tc.kind)
		}
	}
	// Configurable: lowering the S limit flips a 90m S run.
	th.OverdueS = time.Hour
	if r := Build([]store.RunHealthRow{mk("j", i64(1), false, 90*time.Minute)}, nil, now, th)[0]; !has(r, VerdictOverdue) {
		t.Errorf("S run at 90m with a 1h limit = %v, want OVERDUE", r.Verdicts)
	}
}

func TestRunHealth_RateLimitCountsRetryEvents(t *testing.T) {
	retry := `{"type":7,"raw":{"sessionUpdate":"session_info_update","_meta":{"opencode/retry":{"error":{"type":"provider.rate-limit"},"retryAfterMs":30000}}}}`
	otherError := `{"type":7,"raw":{"sessionUpdate":"session_info_update","_meta":{"opencode/retry":{"error":{"type":"provider.timeout"},"retryAfterMs":30000}}}}`
	f := fact("r", t0.Add(-time.Minute), t0)
	f.RetryCandidates = []string{retry, otherError, retry}
	r := Build([]store.RunHealthRow{f}, nil, t0, FromConfig(config.DefaultHealth()))[0]
	if r.RateLimitRetries != 2 {
		t.Errorf("RateLimitRetries = %d, want 2 (the non-rate-limit candidate does not count)", r.RateLimitRetries)
	}
	if !has(r, VerdictRateLimit) {
		t.Errorf("verdicts = %v, want RATE-LIMIT", r.Verdicts)
	}
	f.RetryCandidates = []string{otherError}
	if r := Build([]store.RunHealthRow{f}, nil, t0, FromConfig(config.DefaultHealth()))[0]; r.RateLimitRetries != 0 || has(r, VerdictRateLimit) {
		t.Errorf("row = %+v, want no retries and no RATE-LIMIT", r)
	}
}

func TestRunHealth_JSONShapeStable(t *testing.T) {
	f := fact("run-1", t0.Add(-3*time.Hour), t0.Add(-20*time.Minute))
	f.TaskID, f.TaskTitle, f.ProfileID, f.TaskSize = 7, "ship it", 3, i64(4)
	rows := Build([]store.RunHealthRow{f, fact("run-2", t0, t0)}, map[int64]string{3: "lead"}, t0, FromConfig(config.DefaultHealth()))
	raw, err := json.Marshal(Report{Runs: rows})
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		Runs []map[string]any `json:"runs"`
	}
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	wantKeys := []string{"ageSeconds", "idleMinutes", "kind", "overdueAfterSeconds", "profileId", "profileName", "rateLimitRetries", "runId", "task", "taskId", "verdicts"}
	keys := func(m map[string]any) []string {
		var ks []string
		for k := range m {
			ks = append(ks, k)
		}
		sort.Strings(ks)
		return ks
	}
	if !reflect.DeepEqual(keys(got.Runs[0]), wantKeys) {
		t.Errorf("row keys = %v, want %v", keys(got.Runs[0]), wantKeys)
	}
	r0 := got.Runs[0]
	if r0["runId"] != "run-1" || r0["task"] != "ship it" || r0["profileName"] != "lead" || r0["kind"] != "M" ||
		r0["ageSeconds"] != float64(3*3600) || r0["idleMinutes"] != float64(20) || r0["rateLimitRetries"] != float64(0) || r0["overdueAfterSeconds"] != float64(4*3600) {
		t.Errorf("row 0 = %v", r0)
	}
	if v := r0["verdicts"].([]any); len(v) != 1 || v[0] != "STALE" {
		t.Errorf("verdicts = %v, want [STALE]", v)
	}
	// A healthy row carries an empty list, never null, and omits an unknown profile.
	r1 := got.Runs[1]
	if v, ok := r1["verdicts"].([]any); !ok || len(v) != 0 {
		t.Errorf("healthy verdicts = %v (%T), want []", r1["verdicts"], r1["verdicts"])
	}
	if _, ok := r1["profileName"]; ok {
		t.Errorf("row 1 has profileName %v, want it omitted", r1["profileName"])
	}
	empty, _ := json.Marshal(Report{Runs: Build(nil, nil, t0, Thresholds{}), Host: HostBlock{State: HostUnknown}})
	if string(empty) != `{"runs":[],"host":{"state":"unknown"}}` {
		t.Errorf("empty report = %s, want runs [] and host unknown", empty)
	}
}

func TestRunHealth_LimitsLiveReload(t *testing.T) {
	l := NewLimits(FromConfig(config.DefaultHealth()))
	if l.Get().Stale != 15*time.Minute {
		t.Fatalf("Stale = %v, want 15m", l.Get().Stale)
	}
	h := config.DefaultHealth()
	h.StaleMinutes = 5
	l.Set(FromConfig(h))
	if l.Get().Stale != 5*time.Minute {
		t.Errorf("Stale after Set = %v, want 5m", l.Get().Stale)
	}
}
