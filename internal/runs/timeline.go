package runs

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/spacingmind/smind/internal/store"
)

// Daemon-owned cross-provider chat timeline (#1295): seeded continuation on
// provider switch (bounded by a configurable token budget, carrying recent
// turns plus a summary of older turns and the task's brief) and rewind to a
// recorded boundary.

const switchSeedHead = "This conversation continues on another provider from the same chat timeline. The task brief and bounded conversation history follow; tool calls, file contents and reasoning from earlier turns are not available to you, only what was said.\n\n"

// BuildSwitchSeed constructs the seeded continuation text prepended to the
// first prompt after a provider switch (or a rewind that invalidated the
// restored provider's session). It includes taskBrief (when non-empty), a
// summary of older turns with an omission marker (when older turns exist), and
// the newest turns verbatim — strictly bounded to opt.BudgetTokens estimated
// tokens (4 bytes per token). Returns "" when turns is empty.
func BuildSwitchSeed(ctx context.Context, taskBrief string, turns []CompactTurn, opt CompactOptions) (string, error) {
	if len(turns) == 0 {
		return "", nil
	}
	if opt.KeepTurns < 1 {
		opt.KeepTurns = 1
	}
	if opt.BudgetTokens <= 0 {
		opt.BudgetTokens = DefaultCompactSettings().SwitchBudget
	}
	if opt.Summariser == nil {
		opt.Summariser = ExtractiveSummariser{}
	}
	budgetBytes := opt.BudgetTokens * compactBytesPerToken
	endBlock := "\n\n" + forkSeedEnd + "\n\n"

	briefText := strings.TrimSpace(neutralise(taskBrief))
	briefSection := ""
	if briefText != "" {
		// Cap the brief to at most a quarter of the budget (with a sensible
		// minimum) so history always keeps most of the token budget.
		briefCap := budgetBytes / 4
		if briefCap < 128 {
			briefCap = 128
		}
		if briefCap > 2048 {
			briefCap = 2048
		}
		if len(briefText) > briefCap {
			briefText = clip(briefText, briefCap-len(" ..."))
		}
		briefSection = "Task brief:\n" + briefText + "\n\n"
	}

	prefixLen := len(switchSeedHead) + len(briefSection)
	suffixLen := len(endBlock)
	historyBudget := budgetBytes - prefixLen - suffixLen
	if historyBudget < 64 {
		// Extremely tight budget: shrink brief so framing + history still fit.
		if briefSection != "" {
			avail := budgetBytes - len(switchSeedHead) - suffixLen - 64 - len("Task brief:\n\n\n")
			if avail > 16 {
				briefText = clip(briefText, avail-len(" ..."))
				briefSection = "Task brief:\n" + briefText + "\n\n"
			} else {
				briefSection = ""
			}
			prefixLen = len(switchSeedHead) + len(briefSection)
			historyBudget = budgetBytes - prefixLen - suffixLen
		}
		if historyBudget < 32 {
			historyBudget = 32
		}
	}

	history, err := buildBoundedSwitchHistory(ctx, turns, opt.KeepTurns, historyBudget, opt.Summariser)
	if err != nil {
		return "", err
	}

	seed := switchSeedHead + briefSection + history + endBlock
	if len(seed) > budgetBytes {
		// Final hard cap: trim history so EstimateTokens(len(seed)) <= opt.BudgetTokens.
		allowedHistory := budgetBytes - len(switchSeedHead) - len(briefSection) - len(endBlock)
		if allowedHistory < 0 {
			briefSection = ""
			allowedHistory = budgetBytes - len(switchSeedHead) - len(endBlock)
		}
		if allowedHistory < 0 {
			// Budget smaller than framing alone: clip whole seed safely.
			return clip(seed, max(budgetBytes-len(" ..."), 0)), nil
		}
		if len(history) > allowedHistory {
			if allowedHistory > len(" ...") {
				history = clip(history, allowedHistory-len(" ..."))
			} else {
				history = history[:allowedHistory]
			}
		}
		seed = switchSeedHead + briefSection + history + endBlock
	}
	return seed, nil
}

func buildBoundedSwitchHistory(ctx context.Context, turns []CompactTurn, keepTurns, budget int, sum Summariser) (string, error) {
	// If all turns fit verbatim within keepTurns and budget, render them directly.
	if len(turns) <= keepTurns {
		const head = "Recent turns, verbatim:\n\n"
		for fieldMax := compactKeptFieldMax; fieldMax >= compactKeptFieldMin; fieldMax /= 2 {
			keptText := renderKept(turns, fieldMax)
			if len(head)+len(keptText) <= budget {
				return head + keptText, nil
			}
		}
		// Still too big and multiple turns exist: fall through to summary + recent.
		if len(turns) == 1 {
			keptText := renderKept(turns, compactKeptFieldMin)
			avail := budget - len(head)
			if avail > len(" ...") && len(keptText) > avail {
				keptText = clip(keptText, avail-len(" ..."))
			}
			return head + keptText, nil
		}
		keepTurns = len(turns) - 1
	}

	keep := keepTurns
	if keep >= len(turns) {
		keep = len(turns) - 1
	}
	if keep < 1 {
		keep = 1
	}

	const (
		sumHead  = "Summary of older turns:\n"
		keptHead = "\n\nRecent turns, verbatim:\n\n"
	)

	var older, kept []CompactTurn
	var marker, keptText string
	var fixed int
	minSumRoom := compactSummaryFloor
	if minSumRoom > budget/3 {
		minSumRoom = max(budget/3, 64)
	}

	for {
		older, kept = turns[:len(turns)-keep], turns[len(turns)-keep:]
		om := Omitted{Turns: len(older)}
		for _, t := range older {
			om.ToolCalls += t.ToolCalls
			om.ToolFailures += t.ToolFailures
			om.PermissionDecisions += t.PermissionDecisions
		}
		marker = omissionMarker(om)
		fieldMax := compactKeptFieldMax
		for {
			keptText = renderKept(kept, fieldMax)
			fixed = len(sumHead) + len("\n") + len(marker) + len(keptHead) + len(keptText)
			if fixed+minSumRoom <= budget || fieldMax <= compactKeptFieldMin {
				break
			}
			fieldMax /= 2
		}
		if fixed+minSumRoom <= budget || keep == 1 {
			break
		}
		keep--
	}

	room := budget - fixed
	if room < 64 {
		room = 64
	}
	summary, err := sum.Summarise(ctx, older, room)
	if err != nil {
		return "", fmt.Errorf("summarise switch history: %w", err)
	}
	summary = strings.TrimSpace(summary)
	if len(summary) > room {
		if room > len(" ...") {
			summary = clip(summary, room-len(" ..."))
		} else {
			summary = summary[:room]
		}
	}
	return sumHead + summary + "\n" + marker + keptHead + keptText, nil
}

// taskBriefFor collects the task's brief (title, branch, current handoff
// summary when present) for seeded continuation across provider switches.
func (reg *Registry) taskBriefFor(taskID int64) string {
	task, err := reg.st.GetTask(taskID)
	if err != nil {
		return ""
	}
	var parts []string
	if title := strings.TrimSpace(task.Title); title != "" {
		parts = append(parts, "Title: "+title)
	}
	if task.Branch != nil && strings.TrimSpace(*task.Branch) != "" {
		parts = append(parts, "Branch: "+strings.TrimSpace(*task.Branch))
	}
	if h, err := reg.st.CurrentTaskHandoff(taskID); err == nil && strings.TrimSpace(h.Summary) != "" {
		parts = append(parts, "Handoff: "+strings.TrimSpace(h.Summary))
	}
	return strings.Join(parts, "\n")
}

// buildSwitchSeed builds the bounded seeded continuation for r from chatID's
// active finished user turns and the task's brief (#1295).
func (reg *Registry) buildSwitchSeed(ctx context.Context, r *run) (string, error) {
	turns, err := reg.chatCompactTurns(r.chatID, r.id)
	if err != nil {
		return "", err
	}
	if len(turns) == 0 {
		return "", nil
	}
	set := reg.CompactSettings()
	keep := set.KeepTurns
	if keep < 1 {
		keep = DefaultCompactSettings().KeepTurns
	}
	reg.compact.mu.Lock()
	sum := reg.compact.summariser
	reg.compact.mu.Unlock()

	brief := reg.taskBriefFor(r.taskID)
	return BuildSwitchSeed(ctx, brief, turns, CompactOptions{
		KeepTurns:    keep,
		BudgetTokens: reg.SwitchBudgetTokens(),
		Summariser:   sum,
	})
}

// ListTimelineBoundaries returns chatID's recorded provider-switch boundaries,
// oldest first.
func (reg *Registry) ListTimelineBoundaries(chatID int64, includeRewound bool) ([]store.TimelineBoundary, error) {
	return reg.st.ListTimelineBoundaries(chatID, includeRewound)
}

// RewindChatToBoundary rewinds chatID to just before boundaryID (#1295),
// retiring the turns from that boundary onward in storage and in memory without
// deleting history, and restoring the prior provider (and its saved session
// handle when still valid). Refused while the chat has a running run.
func (reg *Registry) RewindChatToBoundary(chatID, boundaryID int64) (store.RewindResult, error) {
	if reg.chatHasRunningRun(chatID) {
		return store.RewindResult{}, ErrChatBusy
	}
	res, err := reg.st.RewindChatToBoundary(chatID, boundaryID)
	if err != nil {
		return store.RewindResult{}, err
	}
	if len(res.RetiredRunIDs) > 0 {
		now := time.Now().UTC()
		if res.Boundary.RewoundAt != nil {
			now = *res.Boundary.RewoundAt
		}
		reg.mu.Lock()
		for _, id := range res.RetiredRunIDs {
			if r, ok := reg.runs[id]; ok {
				r.mu.Lock()
				t := now
				r.retiredAt = &t
				r.mu.Unlock()
			}
		}
		reg.mu.Unlock()
	}
	return res, nil
}
