package main

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/spacingmind/smind/internal/mcplazy"
)

// fakeLazyServer is an in-memory MCP server with tools read_file and
// delete_file; starts counts how many times the proxy started it.
func fakeLazyTransport(starts *atomic.Int32) func(mcplazy.Server) mcp.Transport {
	return func(s mcplazy.Server) mcp.Transport {
		starts.Add(1)
		srv := mcp.NewServer(&mcp.Implementation{Name: s.Name, Version: "1"}, nil)
		type in struct {
			Path string `json:"path"`
		}
		mcp.AddTool(srv, &mcp.Tool{Name: "read_file", Description: "Read a file from the drive"},
			func(_ context.Context, _ *mcp.CallToolRequest, a in) (*mcp.CallToolResult, any, error) {
				return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: s.Name + " read " + a.Path}}}, nil, nil
			})
		mcp.AddTool(srv, &mcp.Tool{Name: "delete_file", Description: "Delete a file"},
			func(_ context.Context, _ *mcp.CallToolRequest, a in) (*mcp.CallToolResult, any, error) {
				return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: "deleted"}}}, nil, nil
			})
		clientT, serverT := mcp.NewInMemoryTransports()
		go func() { _ = srv.Run(context.Background(), serverT) }()
		return clientT
	}
}

func lazyTestProxy(t *testing.T, patterns []string, check func(string) error) (*lazyProxy, *atomic.Int32) {
	t.Helper()
	var starts atomic.Int32
	p := newLazyProxy([]mcplazy.Server{{Name: "acme__drive", Command: "unused"}, {Name: "acme__mail", Command: "unused"}}, patterns, check)
	p.transport = fakeLazyTransport(&starts)
	t.Cleanup(p.close)
	return p, &starts
}

func resultText(r *mcp.CallToolResult) string {
	var b strings.Builder
	for _, c := range r.Content {
		if tc, ok := c.(*mcp.TextContent); ok {
			b.WriteString(tc.Text)
		}
	}
	return b.String()
}

// TestPluginMCP_LazyMode_LoadsOnFirstUse (#1283): a server starts only when
// first searched or called, and only once.
func TestPluginMCP_LazyMode_LoadsOnFirstUse(t *testing.T) {
	ctx := context.Background()
	p, starts := lazyTestProxy(t, nil, nil)
	if starts.Load() != 0 {
		t.Fatal("nothing starts before first use")
	}
	res, err := p.call(ctx, lazyCallInput{Server: "acme__drive", Tool: "read_file", Arguments: map[string]any{"path": "a.txt"}})
	if err != nil || resultText(res) != "acme__drive read a.txt" {
		t.Fatalf("call = %v %v", res, err)
	}
	if starts.Load() != 1 {
		t.Fatalf("the first call starts only its own server, starts = %d", starts.Load())
	}
	if _, err := p.call(ctx, lazyCallInput{Server: "acme__drive", Tool: "read_file"}); err != nil || starts.Load() != 1 {
		t.Fatalf("a second call reuses the server: starts = %d, %v", starts.Load(), err)
	}
	hits, err := p.search(ctx, lazySearchInput{Query: "read"})
	if err != nil || len(hits) != 2 || starts.Load() != 2 {
		t.Fatalf("a search over every server starts the rest once: hits=%+v starts=%d %v", hits, starts.Load(), err)
	}
	for _, h := range hits {
		if h.Tool != "read_file" {
			t.Fatalf("search must match words: %+v", hits)
		}
	}
	if _, err := p.call(ctx, lazyCallInput{Server: "acme__drive", Tool: "nope"}); err == nil {
		t.Fatal("an unknown tool is refused")
	}
	if _, err := p.call(ctx, lazyCallInput{Server: "other", Tool: "x"}); err == nil {
		t.Fatal("an unknown server is refused")
	}
}

// The profile's tool patterns and the permission check apply to proxied tools.
func TestPluginMCP_LazyMode_PatternsAndPolicy(t *testing.T) {
	ctx := context.Background()
	var asked []string
	p, starts := lazyTestProxy(t, []string{"acme__drive__read_*"}, func(name string) error {
		asked = append(asked, name)
		if strings.HasSuffix(name, "__read_file") {
			return nil
		}
		return errors.New("refused by the permission policy")
	})
	if len(p.order) != 1 || p.order[0] != "acme__drive" {
		t.Fatalf("a server no pattern names is not offered: %v", p.order)
	}
	hits, err := p.search(ctx, lazySearchInput{})
	if err != nil || len(hits) != 1 || hits[0].Tool != "read_file" {
		t.Fatalf("a hidden tool is not listed: %+v %v", hits, err)
	}
	if _, err := p.call(ctx, lazyCallInput{Server: "acme__drive", Tool: "delete_file"}); err == nil {
		t.Fatal("a hidden tool cannot be called")
	}
	if _, err := p.call(ctx, lazyCallInput{Server: "acme__drive", Tool: "read_file"}); err != nil {
		t.Fatal(err)
	}
	if len(asked) != 1 || asked[0] != "mcp__acme__drive__read_file" {
		t.Fatalf("the policy is asked under the tool's own name: %v", asked)
	}
	_ = starts
}

// The proxy itself offers only its two tools and names its servers.
func TestPluginMCP_LazyMode_ProxyCatalogue(t *testing.T) {
	ctx := context.Background()
	p, starts := lazyTestProxy(t, nil, nil)
	srv := newLazyMCPServer(p)
	clientT, serverT := mcp.NewInMemoryTransports()
	go func() { _ = srv.Run(ctx, serverT) }()
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "t", Version: "1"}, nil).Connect(ctx, clientT, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer cs.Close()
	var got []string
	for tool, err := range cs.Tools(ctx, nil) {
		if err != nil {
			t.Fatal(err)
		}
		got = append(got, tool.Name)
	}
	if strings.Join(got, ",") != "lazy_call,lazy_search" && strings.Join(got, ",") != "lazy_search,lazy_call" {
		t.Fatalf("catalogue = %v", got)
	}
	if !strings.Contains(cs.InitializeResult().Instructions, "acme__drive, acme__mail") {
		t.Fatalf("instructions must name the servers: %q", cs.InitializeResult().Instructions)
	}
	res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "lazy_call", Arguments: map[string]any{"server": "acme__mail", "tool": "read_file", "arguments": map[string]any{"path": "x"}}})
	if err != nil || res.IsError || resultText(res) != "acme__mail read x" {
		t.Fatalf("lazy_call over the wire = %+v %v", res, err)
	}
	if starts.Load() != 1 {
		t.Fatalf("listing the proxy's tools starts no server; the call starts one: %d", starts.Load())
	}
}
