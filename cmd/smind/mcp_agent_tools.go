package main

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/spacingmind/smind/internal/wsclient"
)

type permissionRespondInput struct {
	RunID     string `json:"runId"`
	RequestID string `json:"requestId"`
	Decision  string `json:"decision" jsonschema:"allow or deny"`
	Reason    string `json:"reason,omitempty" jsonschema:"optional denial reason"`
}

type agentWorkspaceCreateInput struct {
	Path  string `json:"path"`
	Title string `json:"title"`
}

type agentWorkspaceRenameInput struct {
	ID    int64  `json:"id"`
	Title string `json:"title"`
}

type agentWorkspaceRemoveInput struct {
	ID int64 `json:"id"`
}

type agentWorkspaceOutput struct {
	ID    int64  `json:"id"`
	Title string `json:"title"`
	Path  string `json:"path"`
}

type agentWorkspaceRemoveOutput struct {
	TasksRemoved  int `json:"tasksRemoved"`
	SpacesRemoved int `json:"spacesRemoved"`
}

type permissionRespondOutput struct {
	ReasonDelivered bool `json:"reasonDelivered"`
}

func registerMCPAgentAccessTools(srv *mcp.Server, client *wsclient.Client) {
	addAgentAccessTool[permissionRespondInput, permissionRespondOutput](srv, client, "permission_respond", "agentPermission.respond", "Allow once or deny a descendant task's pending request.")
	addAgentAccessTool[agentWorkspaceCreateInput, agentWorkspaceOutput](srv, client, "workspace_create", "agentWorkspace.create", "Register an existing Git checkout by absolute path.")
	addAgentAccessTool[agentWorkspaceRenameInput, agentWorkspaceOutput](srv, client, "workspace_rename", "agentWorkspace.rename", "Rename an idle agent-created workspace.")
	addAgentAccessTool[agentWorkspaceRemoveInput, agentWorkspaceRemoveOutput](srv, client, "workspace_remove", "agentWorkspace.remove", "Remove an idle agent-created workspace and task history. Keeps files on disk.")
}

func addAgentAccessTool[In, Out any](srv *mcp.Server, client *wsclient.Client, name, method, description string) {
	mcp.AddTool(srv, &mcp.Tool{Name: name, Description: description}, func(ctx context.Context, _ *mcp.CallToolRequest, in In) (*mcp.CallToolResult, Out, error) {
		var out Out
		err := callWS(ctx, client, name, method, in, &out)
		return nil, out, err
	})
}
