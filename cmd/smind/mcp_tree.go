package main

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/spacingmind/smind/internal/wsclient"
)

type treePostInput struct {
	Body        string `json:"body" jsonschema:"message"`
	MentionTask int64  `json:"mentionTaskId,omitempty" jsonschema:"mention task id (same tree)"`
}

type treePostOutput struct {
	PostSeq    int64  `json:"postSeq"`
	MentionSeq int64  `json:"mentionSeq,omitempty"`
	RootTaskID int64  `json:"rootTaskId"`
	PostID     string `json:"postId,omitempty"`
}

func mcpTreePost(client *wsclient.Client) mcp.ToolHandlerFor[treePostInput, treePostOutput] {
	return func(ctx context.Context, _ *mcp.CallToolRequest, in treePostInput) (*mcp.CallToolResult, treePostOutput, error) {
		params := map[string]any{"body": in.Body}
		if in.MentionTask != 0 {
			params["mentionTaskId"] = in.MentionTask
		}
		var out treePostOutput
		if err := callWS(ctx, client, "tree_post", "tree.post", params, &out); err != nil {
			return nil, treePostOutput{}, err
		}
		return nil, out, nil
	}
}

type treeReadInput struct {
	Cursor int64 `json:"cursor,omitempty" jsonschema:"resume cursor (seq)"`
}

type treeReadOutput struct {
	Posts      []map[string]any `json:"posts"`
	NextCursor int64            `json:"nextCursor"`
	Resync     bool             `json:"resync,omitempty"`
}

func mcpTreeRead(client *wsclient.Client) mcp.ToolHandlerFor[treeReadInput, treeReadOutput] {
	return func(ctx context.Context, _ *mcp.CallToolRequest, in treeReadInput) (*mcp.CallToolResult, treeReadOutput, error) {
		params := map[string]any{}
		if in.Cursor != 0 {
			params["cursor"] = in.Cursor
		}
		var out treeReadOutput
		if err := callWS(ctx, client, "tree_read", "tree.read", params, &out); err != nil {
			return nil, treeReadOutput{}, err
		}
		return nil, out, nil
	}
}
