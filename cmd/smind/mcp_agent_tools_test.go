package main

import (
	"slices"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/spacingmind/smind/internal/toolsets"
)

func TestAgentToolCatalog(t *testing.T) {
	for _, enabled := range []string{"", toolsets.PermissionAnswers, toolsets.Workspaces} {
		t.Run("enabled-"+enabled, func(t *testing.T) {
			srv := newMCPServerFor(nil, func(id string) bool { return id == enabled })
			a, b := mcp.NewInMemoryTransports()
			if _, err := srv.Connect(t.Context(), a, nil); err != nil {
				t.Fatal(err)
			}
			client, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "v0"}, nil).Connect(t.Context(), b, nil)
			if err != nil {
				t.Fatal(err)
			}
			defer client.Close()
			names := mcpToolNames(t, client)
			for name, set := range map[string]string{
				"permission_respond": toolsets.PermissionAnswers,
				"workspace_create":   toolsets.Workspaces,
				"workspace_rename":   toolsets.Workspaces,
				"workspace_remove":   toolsets.Workspaces,
			} {
				if slices.Contains(names, name) != (set == enabled) {
					t.Errorf("wrong visibility for %s", name)
				}
			}
		})
	}
}
