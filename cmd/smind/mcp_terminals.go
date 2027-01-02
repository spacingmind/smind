package main

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/spacingmind/smind/internal/wsclient"
)

// The terminals tool set (#1776). The daemon checks scope and the set switch.

type terminalTaskInput struct {
	TaskID int64 `json:"taskId,omitempty"`
}

type terminalCreateInput struct {
	TaskID int64  `json:"taskId,omitempty"`
	Title  string `json:"title,omitempty"`
}

type terminalIDInput struct {
	TerminalID string `json:"terminalId"`
}

type terminalReadInput struct {
	TerminalID string `json:"terminalId"`
	Lines      int    `json:"lines,omitempty" jsonschema:"last N lines, default 100, max 1000"`
}

type terminalSendInput struct {
	TerminalID string   `json:"terminalId"`
	Text       string   `json:"text,omitempty"`
	Keys       []string `json:"keys,omitempty" jsonschema:"enter, tab, escape, backspace, arrows as up/down/left/right, ctrl-c/d/l/u/z"`
}

type scriptInput struct {
	TaskID int64  `json:"taskId,omitempty"`
	Name   string `json:"name"`
}

// terminalTool forwards the input as the method's params.
func terminalTool[In any](client *wsclient.Client, tool, method string) mcp.ToolHandlerFor[In, any] {
	// any: no output schema, which every session would pay for.
	return func(ctx context.Context, _ *mcp.CallToolRequest, in In) (*mcp.CallToolResult, any, error) {
		out := map[string]any{}
		if err := callWS(ctx, client, tool, method, in, &out); err != nil {
			return nil, nil, err
		}
		return nil, out, nil
	}
}

func addTerminalTool[In any](srv *mcp.Server, client *wsclient.Client, name, method, description string, notes *mcp.ToolAnnotations) {
	mcp.AddTool(srv, &mcp.Tool{Name: name, Description: description, Annotations: notes}, terminalTool[In](client, name, method))
}

func registerMCPTerminalTools(srv *mcp.Server, client *wsclient.Client) {
	// Tools that can run a command say so, which makes clients that read
	// annotations ask first.
	yes := true
	runs := &mcp.ToolAnnotations{DestructiveHint: &yes, OpenWorldHint: &yes}
	reads := &mcp.ToolAnnotations{ReadOnlyHint: true}
	addTerminalTool[terminalCreateInput](srv, client, "terminal_create", "agentTerminal.create", "Open a shell in your task's worktree, or taskId of a task below. Returns {terminalId}.", runs)
	addTerminalTool[terminalTaskInput](srv, client, "terminal_list", "agentTerminal.list", "List the terminals agents opened for a task.", reads)
	addTerminalTool[terminalReadInput](srv, client, "terminal_read", "agentTerminal.read", "Read a terminal's last lines as plain text.", reads)
	addTerminalTool[terminalSendInput](srv, client, "terminal_send", "agentTerminal.send", "Type text and named keys into a terminal.", runs)
	addTerminalTool[terminalIDInput](srv, client, "terminal_close", "agentTerminal.close", "Close a terminal.", nil)
	addTerminalTool[terminalTaskInput](srv, client, "script_list", "agentScript.list", "List the workspace's dev scripts and which run for a task.", reads)
	addTerminalTool[scriptInput](srv, client, "script_start", "agentScript.start", "Start a dev script in a task's worktree, or return the running one. A service gets its own SMIND_PORT.", runs)
	addTerminalTool[scriptInput](srv, client, "script_stop", "agentScript.stop", "Stop a task's running dev script.", nil)
}
