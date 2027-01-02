package main

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/spacingmind/smind/internal/toolsets"
)

func TestMCPRunList_LimitFields(t *testing.T) {
	runs := []map[string]any{
		{"id": "r3", "taskId": float64(1), "status": "done", "err": ""},
		{"id": "r2", "taskId": float64(1), "status": "error", "err": "boom"},
		{"id": "r1", "taskId": float64(1), "status": "running", "err": ""},
	}
	got := pickRunFields(capRunsLimit(runs, 2), []string{"id", "status"})
	if len(got) != 2 {
		t.Fatalf("len = %d, want 2", len(got))
	}
	if got[0]["id"] != "r3" || got[1]["id"] != "r2" {
		t.Fatalf("order/limit wrong: %+v", got)
	}
	for i, row := range got {
		if len(row) != 2 {
			t.Fatalf("row %d keys = %v, want only id,status", i, row)
		}
		if _, ok := row["err"]; ok {
			t.Fatalf("row %d still has err: %v", i, row)
		}
	}
}

func TestMCPTaskTree_Compact_Fields(t *testing.T) {
	flat := taskTreeFlat{Nodes: []taskTreeNode{
		{ID: 1, WorkspaceID: 9, Title: "root", Depth: 0, TaskStatus: "active", Run: taskTreeNodeRun{State: "running", RunningRunIDs: []string{"r1"}, PendingPermissions: 1}, Counts: taskTreeCounts{Running: 1, Done: 2}},
		{ID: 2, ParentID: ptrInt64(1), WorkspaceID: 9, Title: "child", Depth: 1, TaskStatus: "active", Run: taskTreeNodeRun{State: "done"}, Counts: taskTreeCounts{Done: 1}},
	}}
	out := compactTaskTree(nestTaskTree(flat), true)
	roots := out.Roots
	if len(roots) != 1 {
		t.Fatalf("roots len=%d", len(roots))
	}
	r := roots[0]
	// compact keeps only id,title,state,counts (+children for structure)
	for _, k := range []string{"id", "title", "state", "counts", "children"} {
		if _, ok := r[k]; !ok {
			t.Fatalf("missing key %s in %v", k, r)
		}
	}
	for _, k := range []string{"workspaceId", "depth", "taskStatus", "tier", "childCount", "run", "usage"} {
		if _, ok := r[k]; ok {
			t.Fatalf("compact root still has %s: %v", k, r)
		}
	}
	children := r["children"].([]map[string]any)
	if len(children) != 1 {
		t.Fatalf("children len=%d", len(children))
	}
	if children[0]["state"] != "done" {
		t.Fatalf("child state=%v", children[0]["state"])
	}
}

func ptrInt64(v int64) *int64 { return &v }

func TestMCPCatalog_InstructionsCarryHostOnce(t *testing.T) {
	env := newMCPSession(t)
	init := env.cs.InitializeResult()
	// Host is described once in instructions (the consolidated Host param paragraph).
	if strings.Count(init.Instructions, "Host param (described once; tool schemas just reference this):") != 1 {
		t.Fatalf("host param should be described once in instructions")
	}
	// Tool schemas keep a one-line host param description (no long repeated host prose).
	res, err := env.cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(res.Tools)
	if strings.Contains(string(b), "optional connected host: an alias or id string") {
		t.Fatalf("tools/list still contains long host param description")
	}
	// Size assertion: tools/list + instructions payload stays trimmed (issue #1224 target >=25%).
	total := len(b) + len(init.Instructions)
	// 58000 -> 58500 (#1385): Human decision 2026-12-08, for the one-line
	// pr_watch tool (57995 bytes without it, +270 with it); the #1224 >=25%
	// target still holds.
	// 58500 -> 60500 (#1293): Human decision 2026-12-15, for memory_write and
	// memory_search and their instructions line (58498 bytes without them,
	// 60415 with them; about 85 bytes of margin).
	// 60500 -> 61300 (#1298): for read-only knowledge_search and its
	// instructions line (60415 bytes without it, 61190 with it; ~110 bytes margin).
	// 61300 -> 61900 (#1572): for read-only goal_read (one optional id) and
	// its instructions line, about 470 bytes; the rest is margin.
	// 61900 -> 63100 (#1577): for goal_plan_submit (the planner's plan, five
	// fields per item) and its instructions line, about 1100 bytes, raised
	// with #1577 (the Human approved the issue on 2026-12-16); the rest is
	// margin.
	// 63100 -> 64400: for read-only tools_list and model_suggest, their
	// instructions, and task_new's run fields. This
	// is the size with every optional tool set on; the default is far smaller
	// (next check).
	// 64400 -> 80000 (#1776): the opt-in schedule, permission answer, workspace,
	// terminal and dev script tools. Nobody gets all sets by default, so this
	// only catches a runaway description.
	if total > 80000 {
		t.Fatalf("tools/list+instructions = %d bytes, want <= 80000", total)
	}
	// What an agent gets by default: no optional tool set.
	off := func(string) bool { return false }
	small := len(mcpInstructionsFor(off))
	for _, tool := range res.Tools {
		if toolsets.ToolVisible(tool.Name, off) {
			// Annotations tell the client when to ask; the model does not read them.
			t := *tool
			t.Annotations = nil
			one, _ := json.Marshal(t)
			small += len(one) + 1
		}
	}
	if small > 49500 {
		t.Fatalf("default tools/list+instructions = %d bytes, want <= 49500", small)
	}
}

// A reply read before the store has joined its pieces still comes back whole.
func TestShapeTaskLogEvents_FinalReplyInPieces(t *testing.T) {
	events := []mcpRunEvent{{Type: "text", Text: "P"}, {Type: "text", Text: "ONG"}, {Type: "done"}}
	got := shapeTaskLogEvents(events, taskLogsInput{FinalOnly: true})
	if len(got) != 1 || got[0].Text != "PONG" {
		t.Fatalf("final reply = %+v, want PONG", got)
	}
}
