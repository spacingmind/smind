package main

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/spacingmind/smind/internal/wsclient"
)

// workflow_start (#1294): an agent starts one of the Human's workflows in its
// own task's workspace. Only a workflow whose definition says
// agentStart: true; a run inside a workflow run cannot start one, and a
// workflow has one agent-started run at a time. Every other workflow method
// is Human-only.

type workflowStartInput struct {
	Name  string `json:"name" jsonschema:"workflow name"`
	Input string `json:"input,omitempty"`
}

func registerMCPWorkflowTools(srv *mcp.Server, client *wsclient.Client) {
	mcp.AddTool(srv, &mcp.Tool{Name: "workflow_start", Description: "Start a workflow of your workspace that allows agents (agentStart). Keys: run{id,status,taskId}, steps."}, mcpWorkflowStart(client))
}

func mcpWorkflowStart(client *wsclient.Client) mcp.ToolHandlerFor[workflowStartInput, map[string]any] {
	return func(ctx context.Context, _ *mcp.CallToolRequest, in workflowStartInput) (*mcp.CallToolResult, map[string]any, error) {
		var out map[string]any
		err := callWS(ctx, client, "workflow_start", "workflow.agentStart", map[string]any{"name": in.Name, "input": in.Input}, &out)
		return nil, out, err
	}
}
