package runs

import (
	"context"
	"fmt"
	"log"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/spacingmind/smind/internal/forge"
	"github.com/spacingmind/smind/internal/goal"
	"github.com/spacingmind/smind/internal/store"
)

// Goal backlog in the capacity nudge (#1581). A goal's open work is its open
// issues labelled "goal:<id>", the label the plan applier (#1578) puts on
// the issues it opens. Only active goals with a task linked in the
// workspace count, so the nudger knows which repository holds their issues;
// paused, met and other finished goals, and goals whose budget (or a budget
// above them) is reached, are skipped. Goals are ranked by deadline, the
// earliest first and goals without one last, then by age.

// maxCapacityGoals caps how many goals one goal search covers.
const maxCapacityGoals = 10

type capacityGoalCacheEntry struct {
	fetchedAt time.Time
	key       string
	items     []forge.Item
}

// capacityGoalLabel is the label of a goal's issues.
func capacityGoalLabel(id int64) string { return fmt.Sprintf("goal:%d", id) }

// workspaceGoals returns the active goals that can take more work and have
// a task linked in the workspace, highest rank first.
func (n *CapacityNudger) workspaceGoals(wsTasks []store.Task) []goal.Goal {
	goals, err := n.reg.st.ListGoals(store.GoalFilter{State: goal.StateActive})
	if err != nil {
		log.Printf("runs: capacity nudge: list goals: %v", err)
		return nil
	}
	if len(goals) == 0 {
		return nil
	}
	inWS := make(map[int64]bool, len(wsTasks))
	for _, t := range wsTasks {
		inWS[t.ID] = true
	}
	var out []goal.Goal
	for _, g := range goals {
		links, err := n.reg.st.ListGoalTaskLinks(g.ID)
		if err != nil {
			log.Printf("runs: capacity nudge: goal %d links: %v", g.ID, err)
			continue
		}
		linked := false
		for _, l := range links {
			linked = linked || inWS[l.TaskID]
		}
		if !linked {
			continue
		}
		if _, reached, err := n.reg.st.GoalBudgetReached(g.ID); err != nil || reached {
			if err != nil {
				log.Printf("runs: capacity nudge: goal %d budget: %v", g.ID, err)
			}
			continue
		}
		out = append(out, g)
	}
	sort.SliceStable(out, func(i, j int) bool { return goalRanksBefore(out[i], out[j]) })
	if len(out) > maxCapacityGoals {
		out = out[:maxCapacityGoals]
	}
	return out
}

func goalRanksBefore(a, b goal.Goal) bool {
	switch {
	case a.Deadline != nil && b.Deadline != nil && !a.Deadline.Equal(*b.Deadline):
		return a.Deadline.Before(*b.Deadline)
	case (a.Deadline == nil) != (b.Deadline == nil):
		return a.Deadline != nil
	}
	return a.ID < b.ID
}

// fetchGoalIssues returns the open issues labelled for goals, in one bounded
// search cached like the P1/P2 pages. No goals means no forge call.
func (n *CapacityNudger) fetchGoalIssues(ctx context.Context, ws store.Workspace, goals []goal.Goal, now time.Time) []forge.Item {
	if len(goals) == 0 || strings.TrimSpace(ws.Path) == "" || n.forge == nil {
		return nil
	}
	labels := make([]string, len(goals))
	ids := make([]string, len(goals))
	for i, g := range goals {
		labels[i] = strconv.Quote(capacityGoalLabel(g.ID))
		ids[i] = strconv.FormatInt(g.ID, 10)
	}
	key := strings.Join(ids, ",")
	n.mu.Lock()
	if e, ok := n.goalCache[ws.ID]; ok && e.key == key && now.Sub(e.fetchedAt) < n.issueCacheTTL {
		n.mu.Unlock()
		return e.items
	}
	n.mu.Unlock()
	fp := n.forge()
	if fp == nil {
		return nil
	}
	query := fmt.Sprintf(`is:issue is:open label:%s -label:blocked sort:created-asc`, strings.Join(labels, ","))
	res, err := fp.Search(ctx, ws.Path, "issue", query, capacityIssueFetchLimit)
	if err != nil {
		log.Printf("runs: capacity nudge: workspace %d goal search: %v", ws.ID, err)
	}
	n.mu.Lock()
	n.goalCache[ws.ID] = capacityGoalCacheEntry{fetchedAt: now, key: key, items: res.Items}
	n.mu.Unlock()
	return res.Items
}

// selectGoalCandidates orders goal issues by their goal's rank, then P1, P2
// and unprioritized, then issue number. Closed, blocked and live-task issues
// are dropped, and an issue labelled for two goals goes to the higher one.
func selectGoalCandidates(items []forge.Item, goals []goal.Goal, liveIssues map[int]bool, limit int) []capacityCandidate {
	if len(items) == 0 || len(goals) == 0 {
		return nil
	}
	rank := make(map[string]int, len(goals))
	for i, g := range goals {
		rank[capacityGoalLabel(g.ID)] = i
	}
	type ranked struct {
		c    capacityCandidate
		goal int
	}
	var out []ranked
	seen := make(map[int]bool, len(items))
	for _, it := range items {
		if it.Number <= 0 || seen[it.Number] || liveIssues[it.Number] {
			continue
		}
		if it.State != "" && !strings.EqualFold(it.State, "open") {
			continue
		}
		best, blocked, prio := -1, false, 0
		for _, raw := range it.Labels {
			l := strings.ToLower(strings.TrimSpace(raw))
			blocked = blocked || isBlockedLabel(l)
			if r, ok := rank[l]; ok && (best < 0 || r < best) {
				best = r
			}
			if p := priorityLabelRank(l); p > 0 && (prio == 0 || p < prio) {
				prio = p
			}
		}
		if blocked || best < 0 {
			continue
		}
		seen[it.Number] = true
		g := goals[best]
		out = append(out, ranked{c: capacityCandidate{item: it, priority: prio, goal: &g}, goal: best})
	}
	order := func(p int) int {
		if p == 0 {
			return 3
		}
		return p
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.goal != b.goal {
			return a.goal < b.goal
		}
		if order(a.c.priority) != order(b.c.priority) {
			return order(a.c.priority) < order(b.c.priority)
		}
		return a.c.item.Number < b.c.item.Number
	})
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	cands := make([]capacityCandidate, len(out))
	for i, r := range out {
		cands[i] = r.c
	}
	return cands
}
