package main

import (
	"context"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Profile_ToolAllowlist_HidesOthers, built-in server side: tools/list leaves
// the other tools out and tools/call refuses them.
func TestProfile_ToolAllowlist_HidesOthers_Builtin(t *testing.T) {
	srv := mcp.NewServer(&mcp.Implementation{Name: "smind", Version: "t"}, nil)
	type in struct{}
	for _, n := range []string{"task_list", "task_send", "workspace_list"} {
		mcp.AddTool(srv, &mcp.Tool{Name: n}, func(context.Context, *mcp.CallToolRequest, in) (*mcp.CallToolResult, any, error) {
			return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: "ok"}}}, nil, nil
		})
	}
	applyToolAllowlist(srv, []string{"smind__task_*", "smind__nope"})

	ct, st := mcp.NewInMemoryTransports()
	ctx := context.Background()
	if _, err := srv.Connect(ctx, st, nil); err != nil {
		t.Fatal(err)
	}
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "c", Version: "t"}, nil).Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer cs.Close()
	lr, err := cs.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, tl := range lr.Tools {
		got = append(got, tl.Name)
	}
	if len(got) != 2 || got[0] != "task_list" || got[1] != "task_send" {
		t.Fatalf("listed %v, want [task_list task_send]", got)
	}
	if _, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "workspace_list"}); err == nil {
		t.Fatal("a hidden tool must not be callable")
	}
	if _, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "task_list"}); err != nil {
		t.Fatalf("an allowed tool must work: %v", err)
	}
}

func TestAllowlistFromEnv(t *testing.T) {
	t.Setenv("SMIND_MCP_TOOLS", "")
	if p, err := allowlistFromEnv(); err != nil || p != nil {
		t.Fatalf("unset = %v, %v", p, err)
	}
	t.Setenv("SMIND_MCP_TOOLS", `["smind__x"]`)
	if p, err := allowlistFromEnv(); err != nil || len(p) != 1 {
		t.Fatalf("set = %v, %v", p, err)
	}
	t.Setenv("SMIND_MCP_TOOLS", `not json`)
	if _, err := allowlistFromEnv(); err == nil {
		t.Fatal("a broken allowlist must fail closed")
	}
}
