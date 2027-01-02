package main

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/spacingmind/smind/internal/runs/failure"
	"github.com/spacingmind/smind/internal/wsclient"
)

// registerMCPTreeTools adds the whole-organization view of the
// task-hierarchy plan (§4.2/§4.3): task_tree (one call for every task
// with status/usage/permissions, nested) and task_wait's childrenOf mode.
func registerMCPTreeTools(srv *mcp.Server, client *wsclient.Client) {
	mcp.AddTool(srv, &mcp.Tool{Name: "task_tree", Annotations: readOnlyTool, Description: "Show task hierarchy as nested nodes. Params: workspaceId or taskId (exactly one), compact (true => only id,title,state,counts,children). Keys (full): id,parentId,workspaceId,title,depth,taskStatus,tier,childCount,run,counts,usage,children (+budget/stalled fields when present). Compact keys: id,title,state,counts,children. Also returns truncated, summary."}, mcpTaskTree(client))
}

// taskTreeInput is task_tree's argument shape: exactly one of
// workspaceId (whole tree) or taskId (that task and its descendants).
type taskTreeInput struct {
	WorkspaceID int64 `json:"workspaceId,omitempty" jsonschema:"id of the workspace whose whole task tree to return"`
	TaskID      int64 `json:"taskId,omitempty" jsonschema:"id of a task to return with its descendants (instead of workspaceId)"`
	Compact     bool  `json:"compact,omitempty" jsonschema:"when true, return only id,title,state,counts,children per node"`
}

// taskTreeFlat mirrors the daemon's task.tree wire result.
type taskTreeFlat struct {
	Nodes     []taskTreeNode `json:"nodes"`
	Truncated bool           `json:"truncated"`
}

// taskTreeNode is one node of the task.tree wire shape (partial view:
// unknown fields are ignored; raw usage numbers ride through as JSON).
type taskTreeNode struct {
	ID          int64           `json:"id"`
	ParentID    *int64          `json:"parentId"`
	WorkspaceID int64           `json:"workspaceId"`
	Title       string          `json:"title"`
	Depth       int             `json:"depth"`
	TaskStatus  string          `json:"taskStatus"`
	Tier        *string         `json:"tier"`
	ChildCount  int             `json:"childCount"`
	Run         taskTreeNodeRun `json:"run"`
	Counts      taskTreeCounts  `json:"counts"`
	Usage       json.RawMessage `json:"usage"`
	// The tree budget (ADR-0041 A5), on a root with a budget only. Read-only
	// here: no MCP tool can set or raise it.
	BudgetUSD         *float64 `json:"budgetUsd"`
	BudgetSpentUSD    *float64 `json:"budgetSpentUsd"`
	BudgetPartial     bool     `json:"budgetPartial"`
	BudgetUnknownRuns int      `json:"budgetUnknownRuns"`
	OverBudget        bool     `json:"overBudget"`
	// Stalled marks a seat whose tree sat idle past orchestration.stallAlertMinutes;
	// StalledSince is the RFC 3339 UTC instant of its last subtree activity.
	Stalled      bool   `json:"stalled"`
	StalledSince string `json:"stalledSince"`
	// ArchivedAt is set on an archived node (task.tree includeArchived, read-only history).
	ArchivedAt string `json:"archivedAt,omitempty"`
}

type taskTreeNodeRun struct {
	State              string   `json:"state"`
	RunningRunIDs      []string `json:"runningRunIds"`
	PendingPermissions int      `json:"pendingPermissions"`
	// ExpiredPermissions counts recent permission requests that expired with
	// no answer (#1206); LastPermissionExpiredAt is RFC 3339 UTC.
	ExpiredPermissions      int    `json:"expiredPermissions,omitempty"`
	LastPermissionExpiredAt string `json:"lastPermissionExpiredAt,omitempty"`
	// Disposition is "needs-continue" for a done run that hit a cap.
	Disposition string `json:"disposition,omitempty"`
	// FailureKind is "rate_limited" when the latest run hit a provider quota;
	// Window and ResetAt (RFC 3339 UTC) say which window and when it resets.
	FailureKind string `json:"failureKind,omitempty"`
	Window      string `json:"window,omitempty"`
	ResetAt     string `json:"resetAt,omitempty"`
	// ResetInferred: ResetAt was read in an assumed zone (show with ≈).
	ResetInferred bool `json:"resetInferred,omitempty"`
	// Action is the latest failure's next step; omitted when none.
	Action *failure.Action `json:"action,omitempty"`
	// NoProgress marks a running run stuck in a busy-wait loop.
	NoProgress bool `json:"noProgress,omitempty"`
	// WaitingDecision marks a done turn waiting for a human decision.
	WaitingDecision bool `json:"waitingDecision,omitempty"`
	// WakeNoDispatch marks an orchestrator wake/run that dispatched no child.
	WakeNoDispatch bool `json:"wakeNoDispatch,omitempty"`
}

type taskTreeCounts struct {
	Running           int64 `json:"running"`
	WaitingPermission int64 `json:"waitingPermission"`
	Failed            int64 `json:"failed"`
	Done              int64 `json:"done"`
	Idle              int64 `json:"idle"`
}

// taskTreeOutput is task_tree's structured output: the flat list nested
// client-side into roots (a node whose parentId is not among the returned
// nodes is a root), plus truncation and a one-line summary. Roots is a
// plain map tree rather than a recursive struct because the SDK's output
// schema inference rejects recursive types; each root is the TreeNode's
// own fields (id, parentId, title, depth, taskStatus, tier, childCount,
// run, counts, usage) with `children` beside them (spec §4.2).
type taskTreeOutput struct {
	Roots     []map[string]any `json:"roots"`
	Truncated bool             `json:"truncated"`
	Summary   string           `json:"summary"`
}

// mcpTaskTree wraps task.tree: one wsapi call, nesting computed locally.
func mcpTaskTree(client *wsclient.Client) mcp.ToolHandlerFor[taskTreeInput, taskTreeOutput] {
	return func(ctx context.Context, _ *mcp.CallToolRequest, in taskTreeInput) (*mcp.CallToolResult, taskTreeOutput, error) {
		if (in.WorkspaceID == 0) == (in.TaskID == 0) {
			return nil, taskTreeOutput{}, fmt.Errorf("task_tree: pass exactly one of workspaceId or taskId")
		}
		params := map[string]any{}
		if in.TaskID != 0 {
			params["taskId"] = in.TaskID
		} else {
			params["workspaceId"] = in.WorkspaceID
		}
		var flat taskTreeFlat
		if err := callWS(ctx, client, "task_tree", "task.tree", params, &flat); err != nil {
			return nil, taskTreeOutput{}, err
		}
		out := nestTaskTree(flat)
		if in.Compact {
			out = compactTaskTree(out, true)
		}
		return nil, out, nil
	}
}

// nestTaskTree builds the nested view and summary from the flat pre-order
// node list. Nodes appear before their children in DFS pre-order, so a
// single pass appending each node to its parent's (already created)
// children slice yields the nesting; a node whose parent is not in the
// returned set (a root, or an orphan whose parent lives outside the set)
// starts a new root.
func compactTaskTree(out taskTreeOutput, compact bool) taskTreeOutput {
	if !compact {
		return out
	}
	var walk func([]map[string]any) []map[string]any
	walk = func(nodes []map[string]any) []map[string]any {
		if nodes == nil {
			return []map[string]any{}
		}
		res := make([]map[string]any, 0, len(nodes))
		for _, n := range nodes {
			m := map[string]any{
				"id":     n["id"],
				"title":  n["title"],
				"state":  compactNodeState(n),
				"counts": n["counts"],
			}
			children, _ := n["children"].([]map[string]any)
			m["children"] = walk(children)
			res = append(res, m)
		}
		return res
	}
	out.Roots = walk(out.Roots)
	return out
}

func compactNodeState(n map[string]any) any {
	// Prefer live run state; fall back to task status.
	if run, ok := n["run"].(map[string]any); ok {
		if s, _ := run["state"].(string); s != "" {
			return s
		}
	}
	if run, ok := n["run"].(taskTreeNodeRun); ok {
		if run.State != "" {
			return run.State
		}
	}
	if s, _ := n["taskStatus"].(string); s != "" {
		return s
	}
	return ""
}

func nestTaskTree(flat taskTreeFlat) taskTreeOutput {
	byID := make(map[int64]map[string]any, len(flat.Nodes))
	var roots []map[string]any
	// Nodes arrive in DFS pre-order, so each node's parent map (if the
	// parent is in the returned set) already exists when the node does.
	for i := range flat.Nodes {
		n := flat.Nodes[i]
		nested := decodeNodeMap(n)
		nested["children"] = []map[string]any{}
		byID[n.ID] = nested
		if n.ParentID != nil {
			if p, ok := byID[*n.ParentID]; ok {
				p["children"] = append(p["children"].([]map[string]any), nested)
				continue
			}
		}
		roots = append(roots, nested)
	}
	if roots == nil {
		roots = []map[string]any{}
	}
	return taskTreeOutput{Roots: roots, Truncated: flat.Truncated, Summary: treeSummary(flat.Nodes)}
}

// decodeNodeMap renders one flat node's own fields into the generic map
// that rides through to MCP output; children are attached by the caller.
func decodeNodeMap(n taskTreeNode) map[string]any {
	m := map[string]any{
		"id": n.ID, "workspaceId": n.WorkspaceID, "title": n.Title,
		"depth": n.Depth, "taskStatus": n.TaskStatus, "childCount": n.ChildCount,
		"run": n.Run, "counts": n.Counts, "usage": n.Usage,
	}
	if n.BudgetUSD != nil {
		m["budgetUsd"] = *n.BudgetUSD
		m["budgetPartial"] = n.BudgetPartial
		m["budgetUnknownRuns"] = n.BudgetUnknownRuns
		m["overBudget"] = n.OverBudget
		spent := 0.0
		if n.BudgetSpentUSD != nil {
			spent = *n.BudgetSpentUSD
		}
		m["budgetSpentUsd"] = spent
		m["budgetRemainingUsd"] = budgetRemaining(*n.BudgetUSD, spent)
	}
	if n.Stalled {
		m["stalled"] = true
		m["stalledSince"] = n.StalledSince
	}
	if n.ParentID != nil {
		m["parentId"] = *n.ParentID
	} else {
		m["parentId"] = nil
	}
	if n.Tier != nil {
		m["tier"] = *n.Tier
	} else {
		m["tier"] = nil
	}
	return m
}

// budgetRemaining is what is left of a tree budget, never negative.
func budgetRemaining(budget, spent float64) float64 {
	if r := budget - spent; r > 0 {
		return r
	}
	return 0
}

// treeSummary renders the one-line model-facing summary, e.g.
// "3 tasks: 2 running, 1 waiting_permission".
func treeSummary(nodes []taskTreeNode) string {
	var states = map[string]int{
		"running": 0, "waiting_permission": 0, "done": 0, "error": 0, "stopped": 0, "idle": 0,
	}
	needsContinue := 0
	for _, n := range nodes {
		if _, ok := states[n.Run.State]; ok {
			states[n.Run.State]++
		}
		if n.Run.State == "done" && n.Run.Disposition == "needs-continue" {
			needsContinue++
		}
	}
	order := []string{"running", "waiting_permission", "error", "done", "stopped", "idle"}
	var parts []string
	for _, s := range order {
		if states[s] > 0 {
			part := fmt.Sprintf("%d %s", states[s], s)
			if s == "done" && needsContinue > 0 {
				part += fmt.Sprintf(" (%d needs-continue: cut off at a cap, not finished)", needsContinue)
			}
			parts = append(parts, part)
		}
	}
	if len(parts) == 0 {
		return fmt.Sprintf("%d tasks", len(nodes))
	}
	return fmt.Sprintf("%d tasks: %s", len(nodes), strings.Join(parts, ", "))
}

// mcpTaskTreeChildrenOf resolves the direct live children's running run
// ids of parentTaskID via task.tree {taskId}, oldest-started first,
// capped at 16 (the cap is reported in the returned message). It returns
// the task ids of the children too, for the idle message.
func mcpTaskTreeChildrenOf(ctx context.Context, client *wsclient.Client, parentTaskID int64) (runIDs []string, capped bool, childStates map[int64]string, err error) {
	var flat taskTreeFlat
	if err := callWS(ctx, client, "task_wait", "task.tree", map[string]any{"taskId": parentTaskID}, &flat); err != nil {
		return nil, false, nil, err
	}
	childStates = make(map[int64]string)
	// Direct children of the queried root are the depth-1 nodes.
	var all []string
	for _, n := range flat.Nodes {
		if n.Depth == 1 {
			childStates[n.ID] = n.Run.State
			if n.Run.State == "done" && n.Run.Disposition != "" {
				childStates[n.ID] += " (" + n.Run.Disposition + ")"
			}
			all = append(all, n.Run.RunningRunIDs...)
		}
	}
	// The daemon already returns runningRunIds oldest-started first per
	// task; children are in id order, which preserves a stable order.
	runIDs = all
	if len(runIDs) > mcpWaitMaxRunIDs {
		runIDs = runIDs[:mcpWaitMaxRunIDs]
		capped = true
	}
	return runIDs, capped, childStates, nil
}

// taskWaitChildrenOf implements task_wait {childrenOf} (§4.3): wait for
// the first of the task's direct live children's running runs, or return
// idle immediately when none is running.
func taskWaitChildrenOf(ctx context.Context, client *wsclient.Client, in taskWaitInput) (taskWaitOutput, error) {
	deadline := time.Now().Add(mcpWaitDefaultTimeout)
	if in.TimeoutSeconds > 0 {
		deadline = time.Now().Add(time.Duration(in.TimeoutSeconds) * time.Second)
	}
	ignore := make(map[string]bool, len(in.IgnorePermissionIDs))
	for _, id := range in.IgnorePermissionIDs {
		ignore[id] = true
	}

	runIDs, capped, childStates, err := mcpTaskTreeChildrenOf(ctx, client, in.ChildrenOf)
	if err != nil {
		return taskWaitOutput{}, err
	}
	if len(runIDs) == 0 {
		var parts []string
		for id, state := range childStates {
			parts = append(parts, fmt.Sprintf("#%d %s", id, state))
		}
		sort.Strings(parts)
		msg := fmt.Sprintf("No running child runs of task %d: children are idle/finished.", in.ChildrenOf)
		if len(parts) > 0 {
			msg = fmt.Sprintf("No running child runs of task %d; child states: %s.", in.ChildrenOf, strings.Join(parts, ", "))
		}
		return taskWaitOutput{State: "idle", Message: msg}, nil
	}
	if capped {
		// Surface the cap in the result's message after the wait.
		out, err := mcpWaitAnyRun(ctx, client, runIDs, deadline, ignore)
		if err != nil {
			return taskWaitOutput{}, err
		}
		out.Message = fmt.Sprintf("More than %d child runs are running; waiting on the first %d. %s", mcpWaitMaxRunIDs, mcpWaitMaxRunIDs, out.Message)
		return out, nil
	}
	if len(runIDs) == 1 {
		return mcpWaitOneRun(ctx, client, runIDs[0], deadline, ignore)
	}
	return mcpWaitAnyRun(ctx, client, runIDs, deadline, ignore)
}
