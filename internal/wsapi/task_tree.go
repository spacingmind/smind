package wsapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"sync/atomic"
	"time"

	"github.com/spacingmind/smind/internal/runs"
	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/tasktree"
)

// taskTreeResult is the result of task.tree: the flat DFS pre-order node
// list (tasktree.Node, the wire shape of (removed 2026-12-09, see git history)
// task-hierarchy-tiers.md §4.1) plus truncation.
type taskTreeResult struct {
	Nodes     []tasktree.Node    `json:"nodes"`
	Truncated bool               `json:"truncated"`
	Relations []TaskRelationEdge `json:"relations,omitempty"`
	LineStop  *LineStopResult    `json:"lineStop,omitempty"`
}

// handleTaskTree is the task.tree read model (plan §4.1): exactly one of
// {workspaceId} (every live root and orphan of the workspace, subtrees
// included) or {taskId} (that task and its live descendants; the task
// need not be be a root). includeArchived (additive, read-only history)
// also emits archived tasks, marked archivedAt; an archived taskId implies it. One store pass (ListTasksByWorkspace, archived
// included -- orphans and usage rollups need the archived rows), one
// usage query (SumRunUsageByTask), and one reg.TaskRunFacts() call, then
// the pure tasktree.Build -- never a per-node query.
func handleTaskTree(db *store.Store, reg *runs.Registry, stalled *stalledSource) handlerFunc {
	return func(_ context.Context, _ *requestContext, raw json.RawMessage) (any, error) {
		var p struct {
			WorkspaceID     int64 `json:"workspaceId"`
			TaskID          int64 `json:"taskId"`
			IncludeArchived bool  `json:"includeArchived"`
		}
		if err := json.Unmarshal(raw, &p); err != nil {
			return nil, fmt.Errorf("task.tree: invalid params: %w", err)
		}
		if (p.WorkspaceID == 0) == (p.TaskID == 0) {
			return nil, fmt.Errorf("task.tree: pass exactly one of workspaceId or taskId")
		}

		root := tasktree.Root{WorkspaceID: p.WorkspaceID}
		if p.TaskID != 0 {
			// The workspace comes from the task itself, so a cross-workspace
			// id is not an issue; an unknown id is a clear error rather than
			// an empty result. An archived id is read-only history: it is
			// shown with its archived descendants.
			t, err := db.GetTask(p.TaskID)
			if err != nil {
				if errors.Is(err, sql.ErrNoRows) {
					return nil, fmt.Errorf("task.tree: unknown task %d", p.TaskID)
				}
				return nil, fmt.Errorf("task.tree: get task %d: %w", p.TaskID, err)
			}
			if t.ArchivedAt != nil {
				p.IncludeArchived = true
			}
			root = tasktree.Root{TaskID: p.TaskID}
			p.WorkspaceID = t.WorkspaceID
		}

		root.IncludeArchived = p.IncludeArchived
		remotes, err := treeRemoteTasks(db)
		if err != nil {
			return nil, fmt.Errorf("task.tree: %w", err)
		}
		nodes, truncated, err := buildTaskTreeWithRemote(db, reg, p.WorkspaceID, root, remotes)
		if err != nil {
			return nil, fmt.Errorf("task.tree: %w", err)
		}
		if err := annotateTreeBudgets(db, nodes); err != nil {
			return nil, fmt.Errorf("task.tree: %w", err)
		}
		annotateStalled(nodes, stalled.current())
		localIDs := make([]int64, 0, len(nodes))
		for _, n := range nodes {
			if !n.Remote && n.ID > 0 {
				localIDs = append(localIDs, n.ID)
			}
		}
		edges, err := treeRelationEdges(db, p.WorkspaceID, localIDs)
		if err != nil {
			return nil, fmt.Errorf("task.tree: %w", err)
		}
		ls, ok, lerr := db.GetLineStop(p.WorkspaceID)
		if lerr != nil {
			return nil, fmt.Errorf("task.tree: line stop: %w", lerr)
		}
		var lsRes *LineStopResult
		if ok {
			r := lineStopResult(p.WorkspaceID, ls, true)
			lsRes = &r
		}
		return taskTreeResult{Nodes: nodes, Truncated: truncated, Relations: edges, LineStop: lsRes}, nil
	}
}

// stalledSource lets the daemon hand task.tree the currently stalled seats
// (internal/stall) after the API is built. A nil source or unset func means
// no seat is ever marked.
type stalledSource struct {
	fn atomic.Pointer[func() map[int64]time.Time]
}

func (s *stalledSource) current() map[int64]time.Time {
	if s == nil {
		return nil
	}
	if f := s.fn.Load(); f != nil {
		return (*f)()
	}
	return nil
}

// SetStalledSource wires the stalled-tree detector's Current into task.tree:
// each returned task id (stalledSince as the value) gets stalled=true and
// stalledSince. nil clears it. It is not applied in buildTaskTree, which
// archiveFinished and stopTree share.
func (a *API) SetStalledSource(fn func() map[int64]time.Time) {
	if fn == nil {
		a.stalled.fn.Store(nil)
		return
	}
	a.stalled.fn.Store(&fn)
}

func annotateStalled(nodes []tasktree.Node, since map[int64]time.Time) {
	if len(since) == 0 {
		return
	}
	for i := range nodes {
		if t, ok := since[nodes[i].ID]; ok {
			nodes[i].Stalled = true
			nodes[i].StalledSince = t.UTC().Format(time.RFC3339)
		}
	}
}

// PublishTaskStalled emits the task.stalled bus event (the stall detector's
// alert); the push tap and connected clients both consume it.
func (a *API) PublishTaskStalled(taskID int64, title string, minutes int, since time.Time) {
	// The stall episode is journaled (E6, #1275): while the journal feeds the
	// bus the row publishes it once, so the notifier path stands down.
	a.bus.PublishNotifier(Event{Topic: TopicTaskStalled, Payload: stalledPayload{
		TaskID: taskID, Title: title, Minutes: minutes, Since: since.UTC().Format(time.RFC3339),
	}})
	a.inbox.Poke()
}

// buildTaskTree is task.tree's read pass (one store pass, one usage
// query, one reg.TaskRunFacts call, then the pure tasktree.Build), shared
// with task.archiveFinished / task.stopTree so their selection is exactly
// what task.tree shows.
func buildTaskTree(db *store.Store, reg *runs.Registry, workspaceID int64, root tasktree.Root) ([]tasktree.Node, bool, error) {
	return buildTaskTreeWithRemote(db, reg, workspaceID, root, nil)
}

// treeRemoteTasks loads the fleet mirrors task.tree shows as remote leaves
// (ADR-0048 F4): none when fleet is off, and a mirror whose host row is gone
// is skipped. Only the task.tree handler calls it; the bulk actions never
// see a mirror.
func treeRemoteTasks(db *store.Store) ([]tasktree.RemoteTask, error) {
	if !configFleetEnabled() {
		return nil, nil
	}
	mirrors, err := db.ListFleetRemoteTasks("")
	if err != nil {
		return nil, fmt.Errorf("list remote tasks: %w", err)
	}
	if len(mirrors) == 0 {
		return nil, nil
	}
	hosts, err := db.ListFleetHosts()
	if err != nil {
		return nil, fmt.Errorf("list fleet hosts: %w", err)
	}
	alias := make(map[string]string, len(hosts))
	for _, h := range hosts {
		alias[h.HostID] = h.Alias
	}
	out := make([]tasktree.RemoteTask, 0, len(mirrors))
	for _, m := range mirrors {
		a, ok := alias[m.HostID]
		if !ok {
			continue
		}
		out = append(out, tasktree.RemoteTask{
			HostID: m.HostID, Alias: a, RemoteTaskID: m.RemoteTaskID, ParentID: m.LocalTaskID,
			Title: m.Title, State: m.State, CostUSD: m.CostUSD,
		})
	}
	return out, nil
}

// buildTaskTreeWithRemote is buildTaskTree plus remote leaves under their
// local parents (tasktree.BuildWithRemote); nil remotes is the local tree.
func buildTaskTreeWithRemote(db *store.Store, reg *runs.Registry, workspaceID int64, root tasktree.Root, remotes []tasktree.RemoteTask) ([]tasktree.Node, bool, error) {
	tasks, err := db.ListTasksByWorkspace(workspaceID)
	if err != nil {
		return nil, false, fmt.Errorf("list tasks: %w", err)
	}
	usage, err := db.SumRunUsageByTask(workspaceID)
	if err != nil {
		return nil, false, fmt.Errorf("sum usage: %w", err)
	}
	nodes, truncated := tasktree.BuildWithRemote(toTreeTasks(tasks), toTreeFacts(reg.TaskRunFacts()), toTreeUsage(usage), remotes, root)
	return nodes, truncated, nil
}

func toTreeTasks(tasks []store.Task) []tasktree.Task {
	out := make([]tasktree.Task, len(tasks))
	for i, t := range tasks {
		out[i] = tasktree.Task{
			ID: t.ID, ParentID: t.ParentTaskID, WorkspaceID: t.WorkspaceID,
			Title: t.Title, TaskStatus: t.Status, Archived: t.ArchivedAt != nil, BudgetUSD: t.BudgetUSD,
		}
		if t.ArchivedAt != nil {
			out[i].ArchivedAt = t.ArchivedAt.UTC().Format(time.RFC3339)
		}
	}
	return out
}

func toTreeFacts(facts map[int64]runs.TaskRunFact) map[int64]tasktree.RunFact {
	out := make(map[int64]tasktree.RunFact, len(facts))
	for id, f := range facts {
		rf := tasktree.RunFact{
			State: f.State, RunningRunIDs: f.RunningRunIDs, PendingPermissions: f.PendingPermissions, PendingQuestions: f.PendingQuestions, Disposition: f.Disposition,
			FailureKind: f.FailureKind, Window: f.FailureWindow, ResetInferred: f.FailureResetInferred, Action: f.FailureAction,
			NoProgress: f.NoProgress, WaitingDecision: f.WaitingDecision, WakeNoDispatch: f.WakeNoDispatch,
		}
		if f.Route != nil {
			rf.Route = &tasktree.Route{Profile: f.Route.Profile, Reason: f.Route.Reason, Confidence: f.Route.Confidence}
		}
		rf.ExpiredPermissions = f.ExpiredPermissions
		if f.LastPermissionExpiredAt != nil {
			rf.LastPermissionExpiredAt = f.LastPermissionExpiredAt.UTC().Format(time.RFC3339)
		}
		if f.FailureResetAt != nil {
			rf.ResetAt = f.FailureResetAt.UTC().Format(time.RFC3339)
		}
		out[id] = rf
	}
	return out
}

func toTreeUsage(sums map[int64]store.TaskUsageSums) map[int64]tasktree.UsageTotals {
	out := make(map[int64]tasktree.UsageTotals, len(sums))
	for id, u := range sums {
		out[id] = tasktree.UsageTotals{
			Runs: u.Runs, InputTokens: u.InputTokens, OutputTokens: u.OutputTokens,
			CacheReadTokens: u.CacheReadTokens, CacheWriteTokens: u.CacheWriteTokens,
			ReasoningTokens: u.ReasoningTokens, CostUSD: u.CostUSD,
		}
	}
	return out
}
