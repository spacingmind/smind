package main

import (
	"context"
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/spacingmind/smind/internal/goal"
	"github.com/spacingmind/smind/internal/steward"
	"github.com/spacingmind/smind/internal/wsapi"
)

// The Chief of Staff seat's entry (#1589) serves exactly its three tools, an
// unknown seat fails closed, and a seat env mixed with another is refused.
func TestChiefOfStaffMCPEntry_OnlyItsTools(t *testing.T) {
	t.Setenv(goal.EnvSeat, goal.ChiefOfStaffSeat)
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
	if strings.Join(got, ",") != "goal_digest_read,goal_propose,goal_read" {
		t.Fatalf("chief of staff catalogue = %v, want goal_digest_read, goal_propose and goal_read only", got)
	}
	for _, m := range []string{"goal.get", "goal.list", "goal.digests", "goal.propose"} {
		if !slices.Contains(wsapi.RunScopedMethods, m) {
			t.Errorf("%s is not run-scoped: the seat's tool would be refused", m)
		}
	}

	t.Setenv(goal.EnvSeat, "boss")
	if _, err := seatServerFor(nil); err == nil || !strings.Contains(err.Error(), "unknown") {
		t.Fatalf("unknown seat: err = %v, want a refusal", err)
	}
	t.Setenv(goal.EnvSeat, goal.ChiefOfStaffSeat)
	t.Setenv(steward.EnvReviewID, "9")
	t.Setenv(steward.EnvToken, "s")
	if _, err := seatServerFor(nil); err == nil || !strings.Contains(err.Error(), "never both") {
		t.Fatalf("two seat envs: err = %v, want a refusal", err)
	}
}
