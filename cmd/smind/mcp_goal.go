package main

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/spacingmind/smind/internal/wsclient"
)

// goal_read (#1572): the agents' read-only view of the Human's goals.
// goal_plan_submit (#1577) is the one goal write an agent has: a planner
// seated on a goal (its task is linked to it) submits a plan, which the daemon
// checks and, by the goal's level, holds for the Human. Every other goal write
// is Human-only (`smind goal`, Human-only RPCs).

type goalReadInput struct {
	ID int64 `json:"id,omitempty" jsonschema:"a goal id; omit for root goals"`
}

type goalPlanItemInput struct {
	Title    string `json:"title"`
	Function string `json:"function,omitempty" jsonschema:"owning pack"`
	Scope    string `json:"scope"`
	Effect   string `json:"effect" jsonschema:"expected effect on the criteria"`
	Size     string `json:"size" jsonschema:"S|M|L"`
}

type goalPlanInput struct {
	GoalID  int64               `json:"goalId"`
	Summary string              `json:"summary,omitempty"`
	Items   []goalPlanItemInput `json:"items" jsonschema:"at most 10"`
}

func registerMCPGoalTools(srv *mcp.Server, client *wsclient.Client) {
	mcp.AddTool(srv, &mcp.Tool{Name: "goal_read", Description: "Read a goal and its children, or root goals.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}}, mcpGoalRead(client))
	mcp.AddTool(srv, &mcp.Tool{Name: "goal_plan_submit", Description: "Submit a plan for the goal your task is linked to. The first plan, and any below L3, waits for the Human. Keys: plan{id,state}, decision."}, mcpGoalPlanSubmit(client))
}

func mcpGoalPlanSubmit(client *wsclient.Client) mcp.ToolHandlerFor[goalPlanInput, map[string]any] {
	return func(ctx context.Context, _ *mcp.CallToolRequest, in goalPlanInput) (*mcp.CallToolResult, map[string]any, error) {
		var out map[string]any
		plan := map[string]any{"summary": in.Summary, "items": in.Items}
		err := callWS(ctx, client, "goal_plan_submit", "goal.submitPlan", map[string]any{"goalId": in.GoalID, "plan": plan}, &out)
		return nil, out, err
	}
}

func mcpGoalRead(client *wsclient.Client) mcp.ToolHandlerFor[goalReadInput, map[string]any] {
	return func(ctx context.Context, _ *mcp.CallToolRequest, in goalReadInput) (*mcp.CallToolResult, map[string]any, error) {
		var out map[string]any
		if in.ID > 0 {
			err := callWS(ctx, client, "goal_read", "goal.get", map[string]any{"id": in.ID}, &out)
			return nil, out, err
		}
		err := callWS(ctx, client, "goal_read", "goal.list", map[string]any{"roots": true}, &out)
		return nil, out, err
	}
}
