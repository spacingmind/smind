package main

import (
	"context"
	"encoding/json"
	"sort"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/spacingmind/smind/internal/goal"
)

// The Growth seat's entry (#1586) serves exactly its four tools, none of
// which publishes anything; release_notes_format works without a daemon.
func TestGrowthMCPEntry_OnlyItsTools(t *testing.T) {
	t.Setenv(goal.EnvSeat, goal.GrowthSeatEnv)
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
	if strings.Join(got, ",") != "goal_draft,goal_draft_list,goal_read,release_notes_format" {
		t.Fatalf("growth catalogue = %v", got)
	}
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: "release_notes_format", Arguments: map[string]any{"tag": "v1", "pulls": []map[string]any{{"number": 3, "title": "feat: drafts"}}}})
	if err != nil || res.IsError {
		t.Fatalf("release_notes_format: %+v, %v", res, err)
	}
	var out releaseNotesOutput
	b, _ := json.Marshal(res.StructuredContent)
	if err := json.Unmarshal(b, &out); err != nil || !strings.Contains(out.Notes, "- Drafts (#3)") {
		t.Fatalf("release_notes_format = %+v", res.StructuredContent)
	}
}
