package ghctx

import (
	"context"
	"slices"
	"testing"
	"time"
)

const discussionsJSON = `{"data":{"repository":{"discussions":{"nodes":[
 {"number":9,"title":"How do I install?","url":"https://github.com/spacingmind/smind/discussions/9","createdAt":"2026-12-18T11:00:00Z","updatedAt":"2026-12-18T11:05:00Z","author":{"login":"ann"}},
 {"number":8,"title":"Old","url":"https://github.com/spacingmind/smind/discussions/8","createdAt":"2026-12-18T09:00:00Z","updatedAt":"2026-12-18T09:00:00Z","author":null}]}}}}`

// TestNewDiscussions_AfterSince: one GraphQL call with the repo as
// variables, and only Discussions created after since come back.
func TestNewDiscussions_AfterSince(t *testing.T) {
	var gql []string
	s := &stubRunner{fn: func(call stubCall) (string, error) {
		switch call.args[0] {
		case "repo":
			return repoViewJSON, nil
		case "api":
			gql = call.args
			return discussionsJSON, nil
		}
		t.Fatalf("unexpected gh call %v", call.args)
		return "", nil
	}}
	c := New(WithRunner(s.run))
	since := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)
	items, err := c.NewDiscussions(context.Background(), "/w", since, 5)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || items[0].Number != 9 || items[0].Author != "ann" || items[0].Title != "How do I install?" {
		t.Fatalf("items = %+v", items)
	}
	if !slices.Contains(gql, "owner=spacingmind") || !slices.Contains(gql, "name=smind") || !slices.Contains(gql, "first=5") || !slices.Contains(gql, "query="+discussionsQuery) {
		t.Fatalf("graphql args %v", gql)
	}
}

// TestNewDiscussions_GraphQLError: an error answer is an error, not an
// empty list.
func TestNewDiscussions_GraphQLError(t *testing.T) {
	s := &stubRunner{fn: func(call stubCall) (string, error) {
		if call.args[0] == "repo" {
			return repoViewJSON, nil
		}
		return `{"errors":[{"message":"Could not resolve to a Repository"}]}`, nil
	}}
	c := New(WithRunner(s.run))
	if _, err := c.NewDiscussions(context.Background(), "/w", time.Time{}, 0); err == nil {
		t.Fatal("want an error")
	}
}
