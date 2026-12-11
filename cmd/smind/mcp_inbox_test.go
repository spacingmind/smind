package main

import (
	"context"
	"strings"
	"testing"
)

// TestMCPInboxTools_ListedWithReadOnlyAnnotations pins #1478: inbox_list and
// inbox_count are registered with ReadOnlyHint=true, no inbox mutator tool is
// exposed in the catalog, and both tools round-trip cleanly against the daemon.
func TestMCPInboxTools_ListedWithReadOnlyAnnotations(t *testing.T) {
	env := newMCPSession(t)
	res, err := env.cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatalf("ListTools: %v", err)
	}
	found := map[string]bool{}
	for _, tool := range res.Tools {
		if !strings.HasPrefix(tool.Name, "inbox_") {
			continue
		}
		if tool.Name != "inbox_list" && tool.Name != "inbox_count" {
			t.Fatalf("unexpected inbox MCP tool %q: only read-only inbox_list and inbox_count may exist", tool.Name)
		}
		if tool.Annotations == nil || !tool.Annotations.ReadOnlyHint {
			t.Fatalf("%s annotations = %+v, want ReadOnlyHint true", tool.Name, tool.Annotations)
		}
		found[tool.Name] = true
	}
	for _, want := range []string{"inbox_list", "inbox_count"} {
		if !found[want] {
			t.Fatalf("tools/list missing %q", want)
		}
	}

	// Round-trip both read-only tools against the test daemon.
	var listed inboxListOutput
	if isErr := callMCPTool(t, env.cs, "inbox_list", map[string]any{}, &listed); isErr {
		t.Fatal("inbox_list returned an error result")
	}
	if listed.Items == nil {
		t.Fatal("inbox_list items = nil, want non-nil slice")
	}
	var counts inboxCountOutput
	if isErr := callMCPTool(t, env.cs, "inbox_count", map[string]any{}, &counts); isErr {
		t.Fatal("inbox_count returned an error result")
	}
	if counts.ByKind == nil {
		t.Fatal("inbox_count byKind = nil, want non-nil map")
	}
}
