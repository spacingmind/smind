package main

import (
	"context"
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/spacingmind/smind/internal/goal"
	"github.com/spacingmind/smind/internal/wsapi"
)

// The Support seat's entry (#1585) serves exactly its three tools, none of
// which sends anything, and each wsapi call it makes is run-scoped.
func TestSupportMCPEntry_OnlyItsTools(t *testing.T) {
	t.Setenv(goal.EnvSeat, goal.SupportSeatEnv)
	srv, err := seatServerFor(nil)
	if err != nil {
		t.Fatal(err)
	}
	t1, t2 := mcp.NewInMemoryTransports()
	if _, err := srv.Connect(context.Background(), t1, nil); err != nil {
		t.Fatal(err)
	}
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "v0"}, nil).Connect(context.Background(), t2, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cs.Close() })
	got := mcpToolNames(t, cs)
	sort.Strings(got)
	if strings.Join(got, ",") != "goal_draft,goal_draft_list,goal_read" {
		t.Fatalf("support catalogue = %v, want goal_draft, goal_draft_list and goal_read only", got)
	}
	for _, m := range []string{"goal.get", "goal.list", "goal.draft", "goal.drafts"} {
		if !slices.Contains(wsapi.RunScopedMethods, m) {
			t.Errorf("%s is not run-scoped: the seat's tool would be refused", m)
		}
	}
}
