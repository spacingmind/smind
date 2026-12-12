package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/spacingmind/smind/internal/toolfilter"
)

// builtinMcpName is the name the built-in server answers to in an allowlist
// pattern (`smind__task_list`, `smind`).
const builtinMcpName = "smind"

// allowlistFromEnv reads the profile's MCP tool allowlist the daemon put in
// the entry's env (#1283). Unset = nil = every tool, as before. A value that
// does not parse is an error: the caller fails closed (the server does not
// start) rather than serving everything.
func allowlistFromEnv() ([]string, error) {
	raw := os.Getenv(toolfilter.EnvTools)
	if raw == "" {
		return nil, nil
	}
	var patterns []string
	if err := json.Unmarshal([]byte(raw), &patterns); err != nil {
		return nil, fmt.Errorf("%s is not a JSON list of patterns: %w", toolfilter.EnvTools, err)
	}
	if err := toolfilter.Validate(patterns); err != nil {
		return nil, fmt.Errorf("%s: %w", toolfilter.EnvTools, err)
	}
	return patterns, nil
}

// applyToolAllowlist hides the tools patterns do not allow: tools/list leaves
// them out and tools/call refuses them. Empty patterns change nothing.
func applyToolAllowlist(srv *mcp.Server, patterns []string) {
	if len(patterns) == 0 {
		return
	}
	srv.AddReceivingMiddleware(func(next mcp.MethodHandler) mcp.MethodHandler {
		return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
			if method == "tools/call" {
				if cr, ok := req.(*mcp.CallToolRequest); ok && cr.Params != nil &&
					!toolfilter.ToolVisible(patterns, builtinMcpName, cr.Params.Name) {
					return nil, fmt.Errorf("tool %q is not available to this profile", cr.Params.Name)
				}
			}
			res, err := next(ctx, method, req)
			if err != nil || method != "tools/list" {
				return res, err
			}
			if lr, ok := res.(*mcp.ListToolsResult); ok && lr != nil {
				kept := make([]*mcp.Tool, 0, len(lr.Tools))
				for _, t := range lr.Tools {
					if toolfilter.ToolVisible(patterns, builtinMcpName, t.Name) {
						kept = append(kept, t)
					}
				}
				lr.Tools = kept
			}
			return res, nil
		}
	})
}
