package main

import (
	"context"
	"fmt"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/spacingmind/smind/internal/wsclient"
)

type lineStopPullInput struct {
	WorkspaceID int64  `json:"workspaceId"`
	Reason      string `json:"reason"`
	HaltRuns    bool   `json:"haltRuns,omitempty"`
}
type lineStopStatusInput struct {
	WorkspaceID int64 `json:"workspaceId"`
}

func mcpLineStopPull(client *wsclient.Client) mcp.ToolHandlerFor[lineStopPullInput, map[string]any] {
	return func(ctx context.Context, _ *mcp.CallToolRequest, in lineStopPullInput) (*mcp.CallToolResult, map[string]any, error) {
		if in.WorkspaceID <= 0 {
			return nil, nil, fmt.Errorf("line_stop_pull: workspaceId is required")
		}
		if in.Reason == "" {
			return nil, nil, fmt.Errorf("line_stop_pull: reason is required")
		}
		var out map[string]any
		err := callWS(ctx, client, "line_stop_pull", "line.stop.pull", map[string]any{"workspaceId": in.WorkspaceID, "reason": in.Reason, "haltRuns": in.HaltRuns}, &out)
		return nil, out, err
	}
}

func mcpLineStopStatus(client *wsclient.Client) mcp.ToolHandlerFor[lineStopStatusInput, map[string]any] {
	return func(ctx context.Context, _ *mcp.CallToolRequest, in lineStopStatusInput) (*mcp.CallToolResult, map[string]any, error) {
		if in.WorkspaceID <= 0 {
			return nil, nil, fmt.Errorf("line_stop_status: workspaceId is required")
		}
		var out map[string]any
		err := callWS(ctx, client, "line_stop_status", "line.stop.status", map[string]any{"workspaceId": in.WorkspaceID}, &out)
		return nil, out, err
	}
}
