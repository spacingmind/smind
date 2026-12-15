package main

import (
	"context"
	"fmt"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/spacingmind/smind/internal/wsclient"
)

// Workspace knowledge search MCP tool (#1298): read-only hybrid/keyword search
// over a workspace's indexed docs, plans, handoffs, and active memory entries.
// Results are bounded, cited, and fenced under "untrusted" with untrustedNotice.

type knowledgeSearchInput struct {
	Query   string   `json:"query" jsonschema:"search query"`
	Sources []string `json:"sources,omitempty" jsonschema:"filter: doc, plan, handoff, memory"`
	Limit   int      `json:"limit,omitempty" jsonschema:"max hits (default 8, max 20)"`
}

func registerMCPKnowledgeTools(srv *mcp.Server, client *wsclient.Client) {
	mcp.AddTool(srv, &mcp.Tool{
		Name:        "knowledge_search",
		Description: "Search workspace knowledge (docs, plans, handoffs, memory). Returns cited, bounded results fenced under untrusted.",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true},
	}, mcpKnowledgeSearch(client))
}

func mcpKnowledgeSearch(client *wsclient.Client) mcp.ToolHandlerFor[knowledgeSearchInput, map[string]any] {
	return func(ctx context.Context, _ *mcp.CallToolRequest, in knowledgeSearchInput) (*mcp.CallToolResult, map[string]any, error) {
		if strings.TrimSpace(in.Query) == "" {
			return nil, nil, fmt.Errorf("knowledge_search: query is required")
		}
		params := map[string]any{"query": in.Query}
		if len(in.Sources) > 0 {
			params["sources"] = in.Sources
		}
		if in.Limit > 0 {
			params["limit"] = in.Limit
		}
		var out map[string]any
		err := callWS(ctx, client, "knowledge_search", "knowledge.search", params, &out)
		return nil, out, err
	}
}
