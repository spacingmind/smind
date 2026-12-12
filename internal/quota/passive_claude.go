package quota

import (
	"strings"
	"time"
	"unicode"
)

// ClaudeRateLimitSignal is the passive quota signal carried by a Claude Code
// stream-json rate_limit_event. It is the quota package's copy of the fields
// taskrunner surfaces so quota stays a leaf (no network, no credential reads).
type ClaudeRateLimitSignal struct {
	Status      string    // "allowed", "allowed_warning", "rejected"
	Type        string    // e.g. "five_hour", "seven_day"
	Utilization float64   // 0..1 fraction, as reported
	ResetsAt    time.Time // zero when unknown
	// Windows carries per-window observations when the event includes
	// unifiedWindows. When empty, the top-level fields are the only window.
	Windows []ClaudeRateLimitWindow
}

// ClaudeRateLimitWindow is one window from a rate_limit_event.
type ClaudeRateLimitWindow struct {
	Type        string
	Utilization float64
	ResetsAt    time.Time
}

// MergeClaudeRateLimitReport merges sig into existing by window ID and returns
// the updated report. It keeps other non-expired windows, replaces windows
// reported by the signal, and drops windows whose reset time is already in the
// past. When sig.Windows is non-empty each entry is merged; otherwise the
// top-level fields are used. The result is a passive, observed report with no
// network origin.
func MergeClaudeRateLimitReport(existing Report, sig ClaudeRateLimitSignal, now time.Time) Report {
	now = now.UTC()
	out := pruneClaudeWindows(existing, now)
	out.Version = ReportVersion
	out.Status = StatusAvailable
	out.FetchedAt = now
	out.Problem = nil
	out.Error = ""

	windows := sig.Windows
	if len(windows) == 0 {
		windows = []ClaudeRateLimitWindow{{Type: sig.Type, Utilization: sig.Utilization, ResetsAt: sig.ResetsAt}}
	}
	for _, rw := range windows {
		w := claudeRateLimitWindowFrom(sig.Status, rw)
		merged := false
		for i := range out.Windows {
			if out.Windows[i].ID == w.ID {
				out.Windows[i] = w
				merged = true
				break
			}
		}
		if !merged {
			out.Windows = append(out.Windows, w)
		}
	}
	out = pruneClaudeWindows(out, now)
	return out
}

// PruneClaudeRateLimitReport drops windows whose reset time is in the past.
// Windows with no reset time are kept.
func PruneClaudeRateLimitReport(rep Report, now time.Time) Report {
	now = now.UTC()
	out := rep
	out.Windows = pruneClaudeWindows(rep, now).Windows
	return out
}

func pruneExpiredWindows(rep *Report, now time.Time) {
	pruned := PruneClaudeRateLimitReport(*rep, now)
	rep.Windows = pruned.Windows
}

func hasNonExpiredObservedWindows(windows []Window, now time.Time) bool {
	for _, w := range windows {
		if w.Source != windowSourceObserved {
			continue
		}
		if w.ResetsAt == nil || w.ResetsAt.After(now.UTC()) {
			return true
		}
	}
	return false
}

func pruneClaudeWindows(rep Report, now time.Time) Report {
	out := rep
	if len(rep.Windows) == 0 {
		out.Windows = nil
		return out
	}
	kept := make([]Window, 0, len(rep.Windows))
	for _, w := range rep.Windows {
		if w.ResetsAt != nil && !w.ResetsAt.After(now) {
			continue
		}
		kept = append(kept, w)
	}
	out.Windows = kept
	return out
}

func claudeRateLimitWindowFrom(status string, rw ClaudeRateLimitWindow) Window {
	id := strings.TrimSpace(rw.Type)
	if id == "" {
		id = "unknown"
	}
	label := claudeRateLimitLabel(id)

	usedPct := rw.Utilization * 100
	if usedPct < 0 {
		usedPct = 0
	}
	if usedPct > 100 {
		usedPct = 100
	}

	st := strings.ToLower(strings.TrimSpace(status))
	switch st {
	case statusRejected:
		usedPct = 100
	case statusAllowed, statusAllowedWarning:
		// keep utilization-derived usedPct
	default:
		// unknown status: treat as observed value, no special escalation
	}

	u := usedPct
	var resets *time.Time
	if !rw.ResetsAt.IsZero() {
		rt := rw.ResetsAt.UTC()
		resets = &rt
	}

	w := newWindow(id, label, "", false, &u, resets)
	w.Source = windowSourceObserved
	w.Status = st

	switch st {
	case statusRejected:
		w.Tone = ToneDanger
		if w.UsedPct == nil {
			hundred := 100.0
			w.UsedPct = &hundred
		}
		zero := 0.0
		w.RemainingPct = &zero
	case statusAllowedWarning:
		if w.Tone != ToneDanger {
			w.Tone = ToneWarning
		}
	}
	return w
}

func claudeRateLimitLabel(typ string) string {
	switch strings.ToLower(strings.TrimSpace(typ)) {
	case "five_hour":
		return "5-hour"
	case "seven_day", "weekly":
		return "Weekly"
	case "seven_day_sonnet":
		return "Weekly (Sonnet)"
	case "seven_day_opus":
		return "Weekly (Opus)"
	case "overage":
		return "Overage"
	default:
		return humanizeRateLimitType(typ)
	}
}

// humanizeRateLimitType turns an unknown rate_limit_type like
// "some_new_limit" into "Some New Limit".
func humanizeRateLimitType(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return "Unknown"
	}
	// Split on underscores, hyphens, and whitespace.
	parts := strings.FieldsFunc(s, func(r rune) bool {
		return r == '_' || r == '-' || unicode.IsSpace(r)
	})
	if len(parts) == 0 {
		return "Unknown"
	}
	for i, p := range parts {
		if p == "" {
			continue
		}
		runes := []rune(strings.ToLower(p))
		runes[0] = unicode.ToUpper(runes[0])
		parts[i] = string(runes)
	}
	return strings.Join(parts, " ")
}
