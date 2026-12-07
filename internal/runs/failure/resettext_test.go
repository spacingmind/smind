package failure

import (
	"testing"
	"time"
)

var resetNow = time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC)

func TestParseResetText(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		in   string
		want time.Duration // from resetNow; 0 = none
	}{
		{"Resets in 75h54m55s.", 75*time.Hour + 54*time.Minute + 55*time.Second},
		{"limit resets in 2h", 2 * time.Hour},
		{"resets in 3d 4h", 76 * time.Hour},
		{"resets in 0s", 0},
		{"nothing about a reset", 0},
		{"resets at 2026-12-07T12:30:00Z", 2*time.Hour + 30*time.Minute},
		{"resets at 2026-12-07T19:30:00+07:00", 2*time.Hour + 30*time.Minute},
		{"resets at 2026-12-07T09:00:00Z", 0}, // already past
		{"resets at 17:35", 0},                // zone-less wall clock is never guessed
	} {
		got := ParseResetText(tc.in, resetNow)
		switch {
		case tc.want == 0 && got != nil:
			t.Errorf("ParseResetText(%q) = %v, want none", tc.in, got)
		case tc.want != 0 && (got == nil || !got.Equal(resetNow.Add(tc.want))):
			t.Errorf("ParseResetText(%q) = %v, want now+%v", tc.in, got, tc.want)
		}
	}
}

func TestClassify_AgyQuotaText(t *testing.T) {
	t.Parallel()
	in := Input{Provider: "antigravity", Err: "⚠ Individual quota reached. Please upgrade your subscription to increase your limits. Resets in 75h54m55s."}
	got := Classify(in, resetNow)
	want := resetNow.Add(75*time.Hour + 54*time.Minute + 55*time.Second)
	if got.Kind != KindPlanWindowExhausted || got.ResetAt == nil || !got.ResetAt.Equal(want) {
		t.Fatalf("Classify = %+v, want plan_window_exhausted resetting %v", got, want)
	}
	if got := Classify(Input{Err: "all good, the quota page now exists"}, resetNow); got.Kind != "" {
		t.Fatalf("unrelated text classified: %+v", got)
	}
}

func TestClassify_ResetBeyondHorizonDropped(t *testing.T) {
	t.Parallel()
	far := Classify(Input{Err: "Individual quota reached. Resets in 400h"}, resetNow)
	if far.Kind != KindPlanWindowExhausted || far.ResetAt != nil {
		t.Fatalf("400h reset = %+v, want the kind with no reset", far)
	}
	edge := Classify(Input{Err: "Individual quota reached. Resets in 190h"}, resetNow) // 7d22h, inside 8d
	if edge.ResetAt == nil {
		t.Fatalf("190h reset dropped: %+v", edge)
	}
	sig := Classify(Input{Signal: &Signal{Status: "rejected", ResetsAt: resetNow.Add(30 * 24 * time.Hour)}}, resetNow)
	if sig.Kind != KindPlanWindowExhausted || sig.ResetAt != nil {
		t.Fatalf("30d signal reset = %+v, want the kind with no reset", sig)
	}
}

func TestParseRetryMeta(t *testing.T) {
	t.Parallel()
	ok := `{"sessionUpdate":"session_info_update","_meta":{"opencode/retry":{"attempt":2,"nextRetryAt":"2026-12-07T10:15:00Z","error":{"type":"provider.rate-limit","retryAfterMs":22670000}}}}`
	m, found := ParseRetryMeta([]byte(ok))
	if !found || m.RetryAfter != 22670000*time.Millisecond {
		t.Fatalf("ParseRetryMeta = %+v %v, want 22670s", m, found)
	}
	for name, raw := range map[string]string{
		"other error type":   `{"_meta":{"opencode/retry":{"error":{"type":"provider.auth","retryAfterMs":5000}}}}`,
		"no retryAfterMs":    `{"_meta":{"opencode/retry":{"error":{"type":"provider.rate-limit"}}}}`,
		"retry without type": `{"_meta":{"retryAfterMs":5000}}`,
		"absurd value":       `{"error":{"type":"provider.rate-limit","retryAfterMs":99999999999}}`,
		"not json":           `nope`,
	} {
		if m, found := ParseRetryMeta([]byte(raw)); found {
			t.Errorf("%s: matched %+v", name, m)
		}
	}
}
