package main

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/spacingmind/smind/internal/wsclient"
)

// pr_watch (#1385): watch your own task's PR. Notification-only and own task
// only: the daemon refuses any other task, ends the watch with your task, and
// has no tool here to arm a follow-up run, merge or push.

type prWatchInput struct{}

type prWatchOutput struct {
	Watch   map[string]any `json:"watch"`
	Created bool           `json:"created"`
}

func mcpPRWatch(client *wsclient.Client) mcp.ToolHandlerFor[prWatchInput, prWatchOutput] {
	return func(ctx context.Context, _ *mcp.CallToolRequest, _ prWatchInput) (*mcp.CallToolResult, prWatchOutput, error) {
		var out prWatchOutput
		if err := callWS(ctx, client, "pr_watch", "pr.watch", map[string]any{}, &out); err != nil {
			return nil, prWatchOutput{}, err
		}
		return nil, out, nil
	}
}
