package main

import (
	"bytes"
	"context"
	"encoding/json"
	"github.com/spacingmind/smind/internal/gate"
	"slices"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/spacingmind/smind/internal/auth"
	"github.com/spacingmind/smind/internal/config"
)

// TestMCPTools_NoApprovalToolInCatalog pins ADR-0017 resolved decision 1
// (AC7): the catalog never contains task_approve/task_deny or anything
// that could wrap run.respondPermission -- the human approves via the
// CLI/web UI, not the orchestrating agent.
func TestMCPTools_NoApprovalToolInCatalog(t *testing.T) {
	env := newMCPSession(t)
	for _, name := range mcpToolNames(t, env.cs) {
		if strings.Contains(name, "approve") || strings.Contains(name, "deny") || strings.Contains(name, "respond_permission") || strings.Contains(name, "respondPermission") {
			t.Fatalf("tools/list contains approval tool %q", name)
		}
	}
	want := []string{"task_new", "task_list", "chat_list", "chat_new", "task_send", "task_status", "task_logs", "task_permissions", "task_wait", "task_stop", "workspace_list", "task_get", "run_list", "provider_list", "profile_list", "task_archive", "task_follow", "task_unfollow", "pr_watch", "task_set_mode", "task_options", "task_set_option", "task_diff", "queue_list", "queue_cancel", "usage_summary", "account_usage"}
	got := mcpToolNames(t, env.cs)
	for _, w := range want {
		found := false
		for _, g := range got {
			if g == w {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("tools/list = %v, want it to contain %q", got, w)
		}
	}
}

// TestMCP_NoToolAnswersQuestions pins ADR-0055 §3 (who may answer): a
// question is answered by a human only, so the catalog never contains
// task_answer or anything that could wrap run.respondQuestion.
func TestMCP_NoToolAnswersQuestions(t *testing.T) {
	env := newMCPSession(t)
	for _, name := range mcpToolNames(t, env.cs) {
		if strings.Contains(name, "answer") || strings.Contains(name, "respond_question") || strings.Contains(name, "respondQuestion") {
			t.Fatalf("tools/list contains question-answering tool %q", name)
		}
	}
}

// TestMCP_NoToolSavesOrRevokesGrants: a saved "allow always in this project" is a
// human's standing decision ((removed 2026-12-09, see git history)), so the MCP
// catalog has no tool that lists, saves or revokes one.
func TestMCP_NoToolSavesOrRevokesGrants(t *testing.T) {
	env := newMCPSession(t)
	for _, name := range mcpToolNames(t, env.cs) {
		if strings.Contains(name, "grant") || strings.Contains(name, "always") || name == "task_answer_permission" {
			t.Fatalf("tools/list contains a grant tool %q", name)
		}
	}
}

// TestMCPTools_NoToolCanEscalatePermissions: `smind task mode` is human-only
// (orchestration-parity D12), so nothing in the MCP catalog may take an
// source, and only task_send takes autoAccept (the daemon rejects true there:
// TestMCPTools_TaskSendRejectsAutoApprovingMode). task_set_mode can only ever
// switch to a mode the daemon accepts from the orchestrator source, and no tool
// can claim "human".
func TestMCPTools_NoToolCanEscalatePermissions(t *testing.T) {
	env := newMCPSession(t)
	res, err := env.cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tool := range res.Tools {
		schema, err := json.Marshal(tool.InputSchema)
		if err != nil {
			t.Fatal(err)
		}
		var in struct {
			Properties map[string]json.RawMessage `json:"properties"`
		}
		if err := json.Unmarshal(schema, &in); err != nil {
			t.Fatal(err)
		}
		if _, has := in.Properties["source"]; has {
			t.Errorf("MCP tool %s takes a source: an orchestrating agent must not be able to claim one", tool.Name)
		}
		if _, has := in.Properties["autoAccept"]; has && tool.Name != "task_send" {
			t.Errorf("MCP tool %s takes autoAccept: only task_send may (and the daemon refuses true)", tool.Name)
		}
		if tool.Name == "task_mode" || strings.Contains(tool.Name, "auto_accept") {
			t.Errorf("tools/list contains %q, which is human-only", tool.Name)
		}
	}
}

// TestMCPTools_SchemaValidationErrors pins AC4: an invalid call (wrong
// type for a required field) is rejected by the SDK's schema validation
// before the handler runs, surfacing as a tool result with IsError set
// and a schema-shaped message -- not a panic, and not an unlabeled wsapi
// error.
func TestMCPTools_SchemaValidationErrors(t *testing.T) {
	env := newMCPSession(t)
	cs := env.cs

	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{
		Name: "task_new",
		// workspaceId must be a number; a string must never reach the
		// daemon, and the handler must never see a zero-value struct.
		Arguments: map[string]any{"workspaceId": "not-a-number", "title": "T"},
	})
	if err != nil {
		t.Fatalf("CallTool error = %v, want a result with IsError", err)
	}
	if !res.IsError {
		t.Fatalf("task_new with invalid args: IsError = false, want true (content: %+v)", res.Content)
	}
	var msg strings.Builder
	for _, c := range res.Content {
		if tc, ok := c.(*mcp.TextContent); ok {
			msg.WriteString(tc.Text)
		}
	}
	if !strings.Contains(msg.String(), "workspaceId") && !strings.Contains(msg.String(), "arguments") {
		t.Fatalf("error text = %q, want it to name the offending argument", msg.String())
	}
}

// TestMCPTools_ToolErrorsDoNotLeakToken pins AC5's no-echo half: a tool
// call that really fails against the daemon (task_status on a runId the
// registry has never seen -> an RPC error, not an empty success) returns
// the tool-prefixed RPC error and never the auth token, in either text
// or structured content.
func TestMCPTools_ToolErrorsDoNotLeakToken(t *testing.T) {
	env := newMCPSession(t)
	cs := env.cs
	token := testDaemonToken(t)

	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{
		Name:      "task_status",
		Arguments: map[string]any{"runId": "no-such-run"},
	})
	if err != nil {
		t.Fatalf("CallTool error = %v, want a result", err)
	}
	if !res.IsError {
		t.Fatal("task_status on a bogus runId: IsError = false, want the RPC failure surfaced")
	}

	var buf bytes.Buffer
	for _, c := range res.Content {
		if tc, ok := c.(*mcp.TextContent); ok {
			buf.WriteString(tc.Text)
		}
	}
	if res.StructuredContent != nil {
		if data, err := json.Marshal(res.StructuredContent); err == nil {
			buf.Write(data)
		}
	}
	if bytes.Contains(buf.Bytes(), []byte(token)) {
		t.Fatalf("tool error output contains the auth token: %q", buf.String())
	}
	if want := "task_status:"; !bytes.Contains(buf.Bytes(), []byte(want)) {
		t.Fatalf("error text = %q, want the %q prefix", buf.String(), want)
	}
}

// testDaemonToken reads the token of the running test daemon, for the
// leak assertion above -- the same file dialDaemon reads via
// auth.LoadOrCreateToken(config.Dir()).
func testDaemonToken(t *testing.T) string {
	t.Helper()
	token, err := auth.LoadOrCreateToken(config.Dir())
	if err != nil {
		t.Fatalf("LoadOrCreateToken() error = %v", err)
	}
	return token
}

// TestMCPServer_InstructionsNameEveryTool pins PR-A AC6: the initialize
// result's instructions are non-empty and name every registered tool, so
// an orchestrator's guide can never drift behind the catalog -- adding a
// tool without documenting it in mcpInstructions fails here.
func TestMCPServer_InstructionsNameEveryTool(t *testing.T) {
	env := newMCPSession(t)

	init := env.cs.InitializeResult()
	if init == nil || init.Instructions == "" {
		t.Fatal("initialize result instructions = empty, want the orchestration guide")
	}
	for _, name := range mcpToolNames(t, env.cs) {
		if !strings.Contains(init.Instructions, name) {
			t.Fatalf("instructions do not mention tool %q", name)
		}
	}
}

// TestMCPServer_InstructionsExplainWaitLoopAndModes pins the dogfood G4/G2
// wording: a pending permission is not completion (loop: wait, human
// approves, wait again), and the way to cut prompts is a human-authored
// profile or a non-auto-approving mode -- never an auto-approving one.
func TestMCPServer_InstructionsExplainWaitLoopAndModes(t *testing.T) {
	env := newMCPSession(t)
	init := env.cs.InitializeResult()
	if init == nil {
		t.Fatal("no initialize result")
	}
	for _, want := range []string{
		"waiting_permission",
		"NOT completion",
		"task_wait again",
		"stopNote",
		"largeShrink",
		"profileId",
		"accept_edits",
		"autoApproves",
	} {
		if !strings.Contains(init.Instructions, want) {
			t.Errorf("instructions do not mention %q", want)
		}
	}
}

// TestMCPCatalog_HandoffToolsAreNotApprovalTools pins #1068 (ADR-0027 R6)
// beside ADR-0017 #1: both handoff tools are in the catalog, and neither
// name (nor any future rename of one) may look like an approval tool --
// handoff_review reviews work and must never be confused with resolving a
// permission request.
func TestMCPCatalog_HandoffToolsAreNotApprovalTools(t *testing.T) {
	env := newMCPSession(t)
	names := mcpToolNames(t, env.cs)

	found := map[string]bool{}
	for _, name := range names {
		if !strings.Contains(name, "handoff") {
			continue
		}
		for _, bad := range []string{"approve", "deny", "respond"} {
			if strings.Contains(name, bad) {
				t.Fatalf("handoff tool %q looks like an approval tool (%q); ADR-0017 #1 forbids the name", name, bad)
			}
		}
		if name == "handoff_submit" || name == "handoff_review" {
			found[name] = true
		}
	}
	if !found["handoff_submit"] || !found["handoff_review"] {
		t.Fatalf("tools/list = %v, want both handoff_submit and handoff_review", names)
	}
}

// TestValidationRPCs_MCPCatalogueHasNoVerdictToolForLead pins ADR-0045: the
// catalogue a Lead sees has no tool that writes, edits or waives a verdict
// or merges. (The validator's own entry, added with the seat, is separate.)
func TestValidationRPCs_MCPCatalogueHasNoVerdictToolForLead(t *testing.T) {
	env := newMCPSession(t)
	for _, name := range mcpToolNames(t, env.cs) {
		if strings.Contains(name, "verdict") || strings.Contains(name, "waive") || strings.Contains(name, "merge") {
			t.Fatalf("tools/list contains %q", name)
		}
	}
}

// TestMCPInstructions_ListEveryGateReason keeps the orchestrator's guide in
// step with the picker gate vocabulary (internal/gate).
func TestMCPInstructions_ListEveryGateReason(t *testing.T) {
	for _, reason := range []string{gate.ReasonNotSignedIn, gate.ReasonOutOfPlan, gate.ReasonCoolingDown, gate.ReasonUnsupportedByHarness, gate.ReasonModelNotInPlan} {
		if !strings.Contains(mcpInstructions, reason) {
			t.Fatalf("mcpInstructions does not mention gate reason %q", reason)
		}
	}
}

// TestWatchAuthority_MCPCatalogue pins #1385 AC6/AC9 on the MCP side: the one
// watch tool is the own-task, notification-only pr_watch, and the catalogue has
// no follow-up, automation, merge or push tool.
func TestWatchAuthority_MCPCatalogue(t *testing.T) {
	env := newMCPSession(t)
	names := mcpToolNames(t, env.cs)
	if !slices.Contains(names, "pr_watch") {
		t.Fatalf("tools/list = %v, want pr_watch", names)
	}
	for _, name := range names {
		for _, bad := range []string{"followup", "follow_up", "automation", "merge", "push", "unwatch"} {
			if strings.Contains(name, bad) {
				t.Fatalf("tools/list contains %q (%s)", name, bad)
			}
		}
	}
}

// TestMCPCatalog_MemoryTools (#1293): the catalog has memory_write and a
// read-only memory_search, and no tool that deletes or approves entries
// (both are the Human's).
func TestMCPCatalog_MemoryTools(t *testing.T) {
	env := newMCPSession(t)
	res, err := env.cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	found := map[string]bool{}
	for _, tool := range res.Tools {
		if !strings.HasPrefix(tool.Name, "memory_") {
			continue
		}
		found[tool.Name] = true
		switch tool.Name {
		case "memory_search":
			if tool.Annotations == nil || !tool.Annotations.ReadOnlyHint {
				t.Fatal("memory_search is not marked read-only")
			}
		case "memory_write":
		default:
			t.Fatalf("unexpected memory tool %q: deleting and approving entries are the Human's", tool.Name)
		}
	}
	if !found["memory_write"] || !found["memory_search"] {
		t.Fatalf("memory tools = %v, want memory_write and memory_search", found)
	}
}

// TestMCPCatalog_KnowledgeTool (#1298): the catalog exposes read-only
// knowledge_search and no rebuild/write tool (rebuild is Human-only).
func TestMCPCatalog_KnowledgeTool(t *testing.T) {
	env := newMCPSession(t)
	res, err := env.cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	found := map[string]bool{}
	for _, tool := range res.Tools {
		if !strings.HasPrefix(tool.Name, "knowledge_") {
			continue
		}
		found[tool.Name] = true
		switch tool.Name {
		case "knowledge_search":
			if tool.Annotations == nil || !tool.Annotations.ReadOnlyHint {
				t.Fatal("knowledge_search is not marked read-only")
			}
		default:
			t.Fatalf("unexpected knowledge tool %q: rebuilding the index is Human-only", tool.Name)
		}
	}
	if !found["knowledge_search"] {
		t.Fatalf("knowledge tools = %v, want knowledge_search", found)
	}
}

// TestMCPCatalog_GoalTools (#1572, #1577): agents read goals with the
// read-only goal_read tool and submit plans with goal_plan_submit; no tool
// creates, edits, moves or imports a goal.
func TestMCPCatalog_GoalTools(t *testing.T) {
	env := newMCPSession(t)
	res, err := env.cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	var goalTools []string
	for _, tool := range res.Tools {
		if !strings.HasPrefix(tool.Name, "goal_") {
			continue
		}
		goalTools = append(goalTools, tool.Name)
		readOnly := tool.Annotations != nil && tool.Annotations.ReadOnlyHint
		if tool.Name == "goal_read" && !readOnly {
			t.Errorf("%s is not marked read-only", tool.Name)
		}
	}
	slices.Sort(goalTools)
	if !slices.Equal(goalTools, []string{"goal_plan_submit", "goal_read"}) {
		t.Fatalf("goal tools = %v, want goal_read and goal_plan_submit only: every other goal write is Human-only", goalTools)
	}
}
