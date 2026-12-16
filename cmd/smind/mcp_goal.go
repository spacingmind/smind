package main

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/spacingmind/smind/internal/wsclient"
)

// goal_read (#1572): the agents' read-only view of the Human's goals. Every
// goal write is Human-only (`smind goal`, Human-only RPCs), so no tool writes.

type goalReadInput struct {
	ID int64 `json:"id,omitempty" jsonschema:"a goal id; omit for root goals"`
}

func registerMCPGoalTools(srv *mcp.Server, client *wsclient.Client) {
	mcp.AddTool(srv, &mcp.Tool{Name: "goal_read", Description: "Read a goal and its children, or root goals.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}}, mcpGoalRead(client))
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
