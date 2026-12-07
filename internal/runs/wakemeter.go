package runs

import (
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/spacingmind/smind/internal/store"
)

// wakeMeterPrefix marks the daemon-generated resource line appended to a
// wake-up. It is a fixed marker so a retried wake can drop the previous
// sample (the stored prompt carries it) and render a fresh one instead of
// accumulating lines.
const wakeMeterPrefix = "- resources: "

// WakeMeterFacts is everything BuildWakeMeterLine renders about the chat
// being woken (#1122). Pure data: no registry access. Every numeric field is
// a pointer because nil means the source did not report it (unknown), never
// zero (ADR-0020).
type WakeMeterFacts struct {
	// Context is the receiving chat's last reported context window state.
	ContextUsed *int64
	ContextSize *int64
	// Turn tokens are the chat's latest reported turn (per-turn, not
	// cumulative).
	InputTokens       *int64
	CachedInputTokens *int64
	CacheWriteTokens  *int64
	OutputTokens      *int64
	// TurnCostUSD is the latest turn's reported cost; ChatCostUSD is the
	// chat's reported cumulative cost, with ChatCostUnknownRuns counting
	// finished runs that reported none (the sum is then a lower bound).
	TurnCostUSD         *float64
	ChatCostUSD         *float64
	ChatCostUnknownRuns int
	// Elapsed is the chat's age (since its first run); ElapsedKnown
	// distinguishes a real zero from unknown.
	Elapsed      time.Duration
	ElapsedKnown bool
	// TreeBudgetUSD is the tree root's opt-in budget (nil = not configured).
	// TreeSpentUSD is the existing tree rollup's reported spend and
	// TreeUnknownRuns the finished runs that reported none; TreeSpendKnown
	// is false when the rollup could not be read.
	TreeBudgetUSD   *float64
	TreeSpentUSD    float64
	TreeUnknownRuns int
	TreeSpendKnown  bool
}

// BuildWakeMeterLine renders the one-line resource meter. The fixed field
// order and the explicit turn/chat/tree scope labels make the text
// deterministic for the same facts, and every missing value reads "unknown"
// (or "not configured" for an absent budget) instead of zero.
func BuildWakeMeterLine(f WakeMeterFacts) string {
	var b strings.Builder
	b.WriteString(wakeMeterPrefix)

	// Context: last reported by the receiving chat, never a live measure.
	b.WriteString("context ")
	if f.ContextUsed != nil {
		b.WriteString(fmtTokens(*f.ContextUsed))
		b.WriteString("/")
		b.WriteString(fmtTokensPtr(f.ContextSize))
		b.WriteString(" (last reported)")
	} else if f.ContextSize != nil {
		b.WriteString("unknown/")
		b.WriteString(fmtTokens(*f.ContextSize))
	} else {
		b.WriteString("unknown")
	}

	// Turn tokens, with the cached share of prompt tokens.
	b.WriteString(" · turn in ")
	b.WriteString(fmtTokensPtr(f.InputTokens))
	b.WriteString(" (cached ")
	b.WriteString(fmtTokensPtr(f.CachedInputTokens))
	if f.CachedInputTokens != nil {
		if pct, ok := cacheShare(f); ok {
			fmt.Fprintf(&b, ", %d%%", pct)
		} else {
			b.WriteString(", share unknown")
		}
	}
	b.WriteString(") out ")
	b.WriteString(fmtTokensPtr(f.OutputTokens))

	// Cost: the turn's reported cost and the chat's cumulative one.
	b.WriteString(" · cost turn ")
	b.WriteString(fmtCost(f.TurnCostUSD))
	b.WriteString(", chat ")
	b.WriteString(fmtChatCost(f))

	// Elapsed: the chat's age.
	b.WriteString(" · chat elapsed ")
	if f.ElapsedKnown {
		b.WriteString(fmtElapsed(f.Elapsed))
	} else {
		b.WriteString("unknown")
	}

	// Budget: the tree scope, from the existing rollup.
	b.WriteString(" · tree budget ")
	b.WriteString(fmtTreeBudget(f))
	return b.String()
}

// cacheShare is the cache-read share of prompt tokens (input + cache read +
// cache write), in percent. It needs a known cache read and input and a
// positive denominator: 0/0 has no share (unknown), never 0%.
func cacheShare(f WakeMeterFacts) (int, bool) {
	if f.CachedInputTokens == nil || f.InputTokens == nil {
		return 0, false
	}
	total := *f.InputTokens + *f.CachedInputTokens
	if f.CacheWriteTokens != nil {
		total += *f.CacheWriteTokens
	}
	if total <= 0 {
		return 0, false
	}
	pct := int(math.Round(float64(*f.CachedInputTokens) * 100 / float64(total)))
	return min(max(pct, 0), 100), true
}

func fmtChatCost(f WakeMeterFacts) string {
	if f.ChatCostUnknownRuns > 0 {
		runs := pluralRuns(f.ChatCostUnknownRuns)
		if f.ChatCostUSD == nil {
			return fmt.Sprintf("unknown (%d %s unreported)", f.ChatCostUnknownRuns, runs)
		}
		return fmt.Sprintf("≥ %s (%d %s unreported)", fmtCost(f.ChatCostUSD), f.ChatCostUnknownRuns, runs)
	}
	return fmtCost(f.ChatCostUSD)
}

func fmtTreeBudget(f WakeMeterFacts) string {
	if f.TreeBudgetUSD == nil {
		return "not configured"
	}
	budget := fmtCost(f.TreeBudgetUSD)
	if !f.TreeSpendKnown {
		return budget + ", spend unknown"
	}
	if f.TreeUnknownRuns > 0 {
		return fmt.Sprintf("%s, spent ≥ %s (%d %s unreported), left ≤ %s",
			budget, fmtCost(&f.TreeSpentUSD), f.TreeUnknownRuns, pluralRuns(f.TreeUnknownRuns), fmtCost(ptrFloat(max(*f.TreeBudgetUSD-f.TreeSpentUSD, 0))))
	}
	return fmt.Sprintf("%s left of %s", fmtCost(ptrFloat(max(*f.TreeBudgetUSD-f.TreeSpentUSD, 0))), budget)
}

// fmtTokens renders a token count compactly: 950, 12.3k, 1.2M. Negative
// counts are not a real report and read "unknown".
func fmtTokens(n int64) string {
	switch {
	case n < 0:
		return "unknown"
	case n < 1000:
		return fmt.Sprintf("%d", n)
	case n < 1_000_000:
		return fmt.Sprintf("%d.%dk", n/1000, (n%1000)/100)
	default:
		return fmt.Sprintf("%d.%dM", n/1_000_000, (n%1_000_000)/100_000)
	}
}

func fmtTokensPtr(p *int64) string {
	if p == nil {
		return "unknown"
	}
	return fmtTokens(*p)
}

// fmtCost renders a reported USD amount. A sub-cent non-zero cost keeps
// enough digits to stay distinguishable from a reported zero.
func fmtCost(p *float64) string {
	if p == nil {
		return "unknown"
	}
	v := *p
	if v != 0 && math.Abs(v) < 0.01 {
		return fmt.Sprintf("$%.4f", v)
	}
	return fmt.Sprintf("$%.2f", v)
}

// fmtElapsed renders a bounded, coarse duration: 45s, 12m, 2h05m, 3d04h.
func fmtElapsed(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	switch {
	case d < time.Minute:
		return fmt.Sprintf("%ds", int(d.Seconds()))
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh%02dm", int(d.Hours()), int(d.Minutes())%60)
	default:
		return fmt.Sprintf("%dd%02dh", int(d.Hours())/24, int(d.Hours())%24)
	}
}

func ptrFloat(v float64) *float64 { return &v }

// wakeMeterSource reports the chat-queue sources that wake an agent chat:
// a child event (child, budget or remote notice), an orchestrator retry or
// fallback, and an automation job prompt. Human, agent, remote and plugin
// prompts are messages, not wakes.
func wakeMeterSource(origin string) bool {
	switch origin {
	case store.ChatQueueSourceChildEvent, store.ChatQueueSourceOrchestrator, store.ChatQueueSourceAutomation:
		return true
	}
	return false
}

// appendWakeMeter puts the meter line after the prompt's own text: outside
// any untrusted child or job output, which is always enclosed in its own
// element or block.
func appendWakeMeter(prompt, line string) string {
	if line == "" {
		return prompt
	}
	if strings.TrimSpace(prompt) == "" {
		return line
	}
	return prompt + "\n\n" + line
}

// stripTrailingWakeMeter removes one trailing meter line, so a retry or
// fallback derived from a delivered prompt renders a fresh sample instead of
// carrying the old one (and never two lines). Only the last line is
// considered: the meter is always appended at the end.
func stripTrailingWakeMeter(prompt string) string {
	trimmed := strings.TrimRight(prompt, " \t\n")
	i := strings.LastIndex(trimmed, wakeMeterPrefix)
	if i < 0 || (i > 0 && trimmed[i-1] != '\n') {
		return prompt
	}
	if strings.Contains(trimmed[i:], "\n") {
		return prompt
	}
	return strings.TrimRight(trimmed[:i], " \t\n")
}

// wakeMeterFacts gathers the receiving chat's reported facts and the tree
// budget from the existing rollup. Store reads only: no provider call and no
// run. Best-effort: a failed read leaves its fields unknown, and the wake
// itself is never blocked by the meter.
func (reg *Registry) wakeMeterFacts(chatID int64) WakeMeterFacts {
	var f WakeMeterFacts
	chat, err := reg.st.GetChat(chatID)
	if err != nil {
		return f
	}
	if u, err := reg.st.ChatMeterUsage(chatID); err == nil {
		f.ContextUsed, f.ContextSize = u.ContextUsed, u.ContextSize
		if u.HasLatest {
			f.InputTokens, f.CachedInputTokens = u.Latest.InputTokens, u.Latest.CachedInputTokens
			f.CacheWriteTokens, f.OutputTokens = u.Latest.CacheWriteTokens, u.Latest.OutputTokens
			f.TurnCostUSD = u.Latest.CostUSD
		}
		f.ChatCostUSD, f.ChatCostUnknownRuns = u.CostUSD, u.UnreportedRuns
		if u.FirstRunAt != nil {
			f.Elapsed = reg.wakeMeterClock().Sub(*u.FirstRunAt)
			f.ElapsedKnown = f.Elapsed >= 0
			if !f.ElapsedKnown {
				f.Elapsed = 0
			}
		}
	}
	if rootID, root, _, err := reg.treeRootTask(chat.TaskID); err == nil && root.BudgetUSD != nil {
		f.TreeBudgetUSD = root.BudgetUSD
		if known, unknown, err := reg.st.TreeKnownCost(rootID); err == nil {
			f.TreeSpentUSD, f.TreeUnknownRuns, f.TreeSpendKnown = known, unknown, true
		}
	}
	return f
}

// wakeMeterLine is the rendered meter for chatID.
func (reg *Registry) wakeMeterLine(chatID int64) string {
	return BuildWakeMeterLine(reg.wakeMeterFacts(chatID))
}

// wakeMeterClock is the meter's clock (a test seam; time.Now in production).
func (reg *Registry) wakeMeterClock() time.Time {
	if reg.wakeMeterNow != nil {
		return reg.wakeMeterNow()
	}
	return time.Now()
}
