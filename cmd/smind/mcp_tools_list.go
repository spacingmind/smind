package main

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/spacingmind/smind/internal/toolsets"
	"github.com/spacingmind/smind/internal/wsclient"
)

// toolSetRow is one row of tools.list.
type toolSetRow struct {
	ID      string   `json:"id"`
	Title   string   `json:"title"`
	Summary string   `json:"summary"`
	Key     string   `json:"key"`
	Enabled bool     `json:"enabled"`
	Restart bool     `json:"restart"`
	Tools   []string `json:"tools"`
	Loosens bool     `json:"loosens"`
}

type toolSetsReply struct {
	Sets []toolSetRow `json:"sets"`
}

type toolsListInput struct{}

func registerMCPToolsListTool(srv *mcp.Server, client *wsclient.Client) {
	mcp.AddTool(srv, &mcp.Tool{Name: "tools_list", Annotations: readOnlyTool, Description: "List smind's optional tool sets and whether each is on. Read-only: a person turns one on. Keys: sets[{id,title,summary,enabled,tools}]."},
		func(ctx context.Context, _ *mcp.CallToolRequest, _ toolsListInput) (*mcp.CallToolResult, toolSetsReply, error) {
			var out toolSetsReply
			err := callWS(ctx, client, "tools_list", "tools.list", nil, &out)
			return nil, out, err
		})
}

// toolSwitchFrom asks the daemon which tool sets are on. When it cannot answer
// (an older daemon still running) every optional set counts as off.
func toolSwitchFrom(ctx context.Context, client *wsclient.Client) func(id string) bool {
	var r toolSetsReply
	on := map[string]bool{}
	if err := client.Call(ctx, "tools.list", nil, &r); err == nil {
		for _, s := range r.Sets {
			on[s.ID] = s.Enabled
		}
	}
	return func(id string) bool { return on[id] }
}

// newMCPServerFor is the orchestrator catalogue without the tools and guide
// text of the optional sets that are off.
func newMCPServerFor(client *wsclient.Client, on func(id string) bool) *mcp.Server {
	srv := newMCPServerWith(client, mcpInstructionsFor(on))
	applyToolVisibility(srv, func(name string) bool { return toolsets.ToolVisible(name, on) },
		"tool %q belongs to an optional tool set that is off (see tools_list)")
	return srv
}
