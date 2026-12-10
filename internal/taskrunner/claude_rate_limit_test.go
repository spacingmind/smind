package taskrunner

import (
	"testing"
	"time"

	claudecode "github.com/spacingmind/claude-agent-sdk-go"
)

func TestClaudeRateLimitEvents_UnifiedWindows(t *testing.T) {
	t.Parallel()
	raw := map[string]any{
		"type": "rate_limit_event",
		"rate_limit_info": map[string]any{
			"status":        "allowed",
			"rateLimitType": "five_hour",
			"utilization":   0.1,
			"resetsAt":      float64(1700000000),
			"unifiedWindows": map[string]any{
				"five_hour":      map[string]any{"utilization": 0.25, "resetsAt": float64(1700001000)},
				"seven_day":      map[string]any{"utilization": 0.50, "resetsAt": float64(1700600000)},
				"seven_day_opus": map[string]any{"utilization": 0.75, "resetsAt": float64(1700700000)},
			},
		},
	}
	sig := &RateLimitSignal{Status: "allowed", Type: "five_hour", Utilization: 0.1, ResetsAt: time.Unix(1700000000, 0).UTC()}
	wins := parseClaudeRateLimitWindows(raw, sig)
	if len(wins) != 3 {
		t.Fatalf("windows = %#v", wins)
	}
	byType := map[string]RateLimitWindow{}
	for _, w := range wins {
		byType[w.Type] = w
	}
	if byType["five_hour"].Utilization != 0.25 {
		t.Fatalf("five_hour = %#v", byType["five_hour"])
	}
	if byType["seven_day"].Utilization != 0.50 {
		t.Fatalf("seven_day = %#v", byType["seven_day"])
	}
	if byType["seven_day_opus"].Utilization != 0.75 {
		t.Fatalf("seven_day_opus = %#v", byType["seven_day_opus"])
	}

	// No unifiedWindows => fall back to top-level window.
	raw2 := map[string]any{
		"type": "rate_limit_event",
		"rate_limit_info": map[string]any{
			"status": "allowed", "rateLimitType": "five_hour", "utilization": 0.1, "resetsAt": float64(1700000000),
		},
	}
	wins2 := parseClaudeRateLimitWindows(raw2, sig)
	if len(wins2) != 1 || wins2[0].Type != "five_hour" {
		t.Fatalf("fallback windows = %#v", wins2)
	}

	// The real claudeRateLimitEvents path still works for top-level-only events.
	ev := claudecode.RateLimitEvent{RateLimitInfo: claudecode.RateLimitInfo{Status: "allowed", RateLimitType: "five_hour", Utilization: 0.1, ResetsAt: 1700000000}}
	out := claudeRateLimitEvents(ev, ev)
	if len(out) != 1 || out[0].RateLimit == nil || len(out[0].RateLimit.Windows) != 1 {
		t.Fatalf("top-level event windows = %#v", out)
	}
}
