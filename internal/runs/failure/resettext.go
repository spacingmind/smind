package failure

import (
	"encoding/json"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// MaxResetHorizon is the sanity cap on a parsed reset time (#1208): a reset
// further out than this is a misread or a runaway provider value, never a
// window the daemon should wait on, so the reset is dropped (the kind stays).
const MaxResetHorizon = 8 * 24 * time.Hour

// StopRetryAfter is the retry hint past which an agent's own in-band retry
// loop is not worth waiting for: the run is stopped and classified (#1208).
const StopRetryAfter = 10 * time.Minute

var (
	// "Resets in 75h54m55s" (AGY), "resets in 2h", "limit resets in 3d 4h".
	reResetsIn = regexp.MustCompile(`(?i)resets?\s+in\s+((?:\d+\s*[dhms]\s*){1,4})`)
	reDurPart  = regexp.MustCompile(`(?i)(\d+)\s*([dhms])`)
	// "limit resets at 2026-12-10T03:00:00Z" (RFC 3339 only: a zone-less
	// wall clock is never guessed here).
	reResetsAtRFC = regexp.MustCompile(`(?i)resets?\s+at\s+(\d{4}-\d{2}-\d{2}T\d{2}:\d{2}(?::\d{2})?(?:\.\d+)?(?:Z|[+-]\d{2}:\d{2}))`)
	// AGY's quota notice: "Individual quota reached. Please upgrade your
	// subscription to increase your limits. Resets in 75h54m55s."
	reQuotaNotice = regexp.MustCompile(`(?i)individual quota reached|quota reached\.\s*please upgrade`)
)

// ParseResetText reads a relative ("resets in 75h54m55s") or RFC 3339
// ("resets at 2026-12-10T03:00:00Z") reset out of notice-style text. nil when
// there is none or it is not a positive duration; never a guessed time.
func ParseResetText(s string, now time.Time) *time.Time {
	if m := reResetsIn.FindStringSubmatch(s); m != nil {
		var total time.Duration
		for _, p := range reDurPart.FindAllStringSubmatch(m[1], -1) {
			n, err := strconv.Atoi(p[1])
			if err != nil || n < 0 || n > 100000 {
				return nil
			}
			switch strings.ToLower(p[2]) {
			case "d":
				total += time.Duration(n) * 24 * time.Hour
			case "h":
				total += time.Duration(n) * time.Hour
			case "m":
				total += time.Duration(n) * time.Minute
			case "s":
				total += time.Duration(n) * time.Second
			}
		}
		if total <= 0 {
			return nil
		}
		t := now.Add(total).UTC()
		return &t
	}
	if m := reResetsAtRFC.FindStringSubmatch(s); m != nil {
		for _, layout := range []string{time.RFC3339Nano, "2006-01-02T15:04Z07:00"} {
			if t, err := time.Parse(layout, m[1]); err == nil {
				u := t.UTC()
				if u.After(now) {
					return &u
				}
				return nil
			}
		}
	}
	return nil
}

// IsQuotaNotice reports whether text is a short notice-style quota stop (AGY's
// "Individual quota reached ..."): the agent ends the turn normally and the
// notice is its only message, so the run must be classified from the text.
func IsQuotaNotice(text string) bool {
	text = strings.TrimSpace(text)
	return text != "" && len(text) <= maxRefusalText && reQuotaNotice.MatchString(text)
}

// RetryMeta is an agent's in-band retry report: a provider rate limit that the
// agent keeps retrying by itself.
type RetryMeta struct {
	RetryAfter time.Duration
}

const retryMetaMaxDepth = 8

// ParseRetryMeta finds a provider rate-limit retry report in a raw ACP
// session_info_update (an "opencode/retry" meta: error.type
// "provider.rate-limit" with retryAfterMs). The meta's exact nesting is not
// fixed, so it walks the JSON: it needs BOTH a rate-limit error type and a
// positive retryAfterMs somewhere in the update. A non-rate-limit error, or a
// retryAfterMs with no rate-limit marker, never matches.
func ParseRetryMeta(raw []byte) (RetryMeta, bool) {
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		return RetryMeta{}, false
	}
	var w retryWalk
	w.walk(v, 0)
	if !w.rateLimited || w.retryMs <= 0 {
		return RetryMeta{}, false
	}
	return RetryMeta{RetryAfter: time.Duration(w.retryMs * float64(time.Millisecond))}, true
}

type retryWalk struct {
	rateLimited bool
	retryMs     float64
}

func (w *retryWalk) walk(v any, depth int) {
	if depth > retryMetaMaxDepth {
		return
	}
	switch x := v.(type) {
	case map[string]any:
		if t, _ := x["type"].(string); t != "" {
			low := strings.ToLower(t)
			if strings.Contains(low, "rate-limit") || strings.Contains(low, "rate_limit") {
				w.rateLimited = true
			}
		}
		if ms, ok := numberOf(x["retryAfterMs"]); ok && w.retryMs <= 0 && ms > 0 && ms <= float64(MaxResetHorizon/time.Millisecond) {
			w.retryMs = ms
		}
		for _, c := range x {
			w.walk(c, depth+1)
		}
	case []any:
		for _, c := range x {
			w.walk(c, depth+1)
		}
	}
}
