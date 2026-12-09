package main

import (
	"context"
	"fmt"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/spacingmind/smind/internal/wsclient"
)

type lineStopPullInput struct {
	WorkspaceID int64  `json:"workspaceId" jsonschema:"workspace id"`
	Reason      string `json:"reason" jsonschema:"why the line is being stopped (required)"`
	HaltRuns    bool   `json:"haltRuns,omitempty" jsonschema:"also stop running runs through the existing stop path"`
}

type lineStopStatusInput struct {
	WorkspaceID int64 `json:"workspaceId" jsonschema:"workspace id"`
}

type lineStopResult struct {
	Active      bool   `json:"active"`
	WorkspaceID int64  `json:"workspaceId"`
	PulledBy    string `json:"pulledBy,omitempty"`
	Reason      string `json:"reason,omitempty"`
	PulledAt    string `json:"pulledAt,omitempty"`
	Created     bool   `json:"created,omitempty"`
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
		if err := callWS(ctx, client, "line_stop_pull", "line.stop.pull", map[string]any{
			"workspaceId": in.WorkspaceID,
			"reason":      in.Reason,
			"haltRuns":    in.HaltRuns,
		}, &out); err != nil {
			return nil, nil, err
		}
		return nil, out, nil
	}
}

func mcpLineStopStatus(client *wsclient.Client) mcp.ToolHandlerFor[lineStopStatusInput, lineStopResult] {
	return func(ctx context.Context, _ *mcp.CallToolRequest, in lineStopStatusInput) (*mcp.CallToolResult, lineStopResult, error) {
		if in.WorkspaceID <= 0 {
			return nil, lineStopResult{}, fmt.Errorf("line_stop_status: workspaceId is required")
		}
		var out lineStopResult
		if err := callWS(ctx, client, "line_stop_status", "line.stop.status", map[string]any{"workspaceId": in.WorkspaceID}, &out); err != nil {
			return nil, lineStopResult{}, err
		}
		return nil, out, nil
	}
}
