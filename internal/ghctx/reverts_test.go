package ghctx

import (
	"context"
	"slices"
	"testing"
)

// TestMergedReverts_RevertTitlesOnly: one merged-PR list call, and only rows
// whose title is GitHub's revert title come back.
func TestMergedReverts_RevertTitlesOnly(t *testing.T) {
	var args []string
	s := &stubRunner{fn: func(call stubCall) (string, error) {
		args = call.args
		return `[{"number":12,"title":"Revert \"feat: add login\""},{"number":11,"title":"docs: how to revert a release"},{"number":0,"title":"Revert \"x\""}]`, nil
	}}
	c := New(WithRunner(s.run))
	items, err := c.MergedReverts(context.Background(), "/w", 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || items[0].Number != 12 || items[0].Title != `Revert "feat: add login"` {
		t.Fatalf("items = %+v", items)
	}
	if len(args) < 4 || args[0] != "pr" || args[1] != "list" || !slices.Contains(args, "merged") || !slices.Contains(args, "100") {
		t.Fatalf("gh args %v", args)
	}
}
