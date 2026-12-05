package quota

import (
	"context"
	"encoding/json"
	"time"
)

// ParseCodexRateLimits parses an `account/rateLimits/read` response body into a
// Report. ok is false when the body carries no usable windows.
func ParseCodexRateLimits(body []byte, now time.Time) (Report, bool) {
	var top struct {
		RateLimits          codexRateLimitSnapshot            `json:"rateLimits"`
		RateLimitsByLimitID map[string]codexRateLimitSnapshot `json:"rateLimitsByLimitId"`
		PlanType            *string                           `json:"planType"`
	}
	if err := json.Unmarshal(body, &top); err != nil {
		return Report{}, false
	}
	rep := Report{Status: StatusAvailable, FetchedAt: now.UTC()}
	if top.PlanType != nil {
		rep.PlanLabel = *top.PlanType
	}
	addCodexSnapshot(&rep, top.RateLimits, "", now)
	for name, snap := range top.RateLimitsByLimitID {
		addCodexSnapshot(&rep, snap, name, now)
	}
	if len(rep.Windows) == 0 {
		return Report{}, false
	}
	return rep, true
}

type codexRateLimitSnapshot struct {
	LimitName *string            `json:"limitName"`
	PlanType  *string            `json:"planType"`
	Primary   *codexRateLimitWin `json:"primary"`
	Secondary *codexRateLimitWin `json:"secondary"`
}

type codexRateLimitWin struct {
	UsedPercent        int    `json:"usedPercent"`
	WindowDurationMins *int64 `json:"windowDurationMins"`
	ResetsAt           *int64 `json:"resetsAt"`
}

func addCodexSnapshot(rep *Report, snap codexRateLimitSnapshot, ns string, now time.Time) {
	for _, pair := range []struct {
		role string
		w    *codexRateLimitWin
	}{
		{"primary", snap.Primary},
		{"secondary", snap.Secondary},
	} {
		if pair.w == nil {
			continue
		}
		used := float64(pair.w.UsedPercent)
		if used < 0 {
			used = 0
		}
		if used > 100 {
			used = 100
		}
		u := used
		var resets *time.Time
		if pair.w.ResetsAt != nil && *pair.w.ResetsAt > 0 {
			t := time.Unix(*pair.w.ResetsAt, 0).UTC()
			resets = &t
		}
		id := pair.role
		label := pair.role
		if ns != "" {
			name := ns
			if snap.LimitName != nil && *snap.LimitName != "" {
				name = *snap.LimitName
			}
			id = ns + "_" + pair.role
			label = name + " " + pair.role
		}
		if pair.w.WindowDurationMins != nil {
			switch *pair.w.WindowDurationMins {
			case 300:
				id = "five_hour"
				label = "5-hour"
			case 10080:
				id = "weekly"
				label = "Weekly"
			}
		}
		w := newWindow(id, label, "", ns == "" && pair.role == "primary", &u, resets)
		if pair.w.WindowDurationMins != nil && *pair.w.WindowDurationMins > 0 {
			secs := *pair.w.WindowDurationMins * 60
			w.DurationSeconds = &secs
		}
		if ns != "" {
			w.Scope = &Scope{Kind: ScopeFeature, Name: ns}
			w.Summary = false
		}
		rep.Windows = append(rep.Windows, w)
	}
}

// FetchCodexRateLimits runs a probe returning the response body and parses it.
func FetchCodexRateLimits(ctx context.Context, run func(context.Context) ([]byte, error)) (Report, error) {
	now := time.Now()
	if run == nil {
		return errorReport("error", now), &FetchError{msg: "error"}
	}
	out, err := run(ctx)
	if err != nil {
		return errorReport("error", now), &FetchError{msg: "error"}
	}
	rep, ok := ParseCodexRateLimits(out, now)
	if !ok {
		return malformedResult(now)
	}
	rep.FetchedAt = now.UTC()
	return rep, nil
}
