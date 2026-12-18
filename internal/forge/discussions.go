package forge

import (
	"context"
	"time"
)

// DiscussionLister lists a repository's newest Discussions (#1585). It is
// optional: a provider without Discussions does not implement it, and the
// caller then reads issues only.
type DiscussionLister interface {
	// NewDiscussions returns up to limit Discussions of dir's repo created
	// after since, newest first: one call, no cache.
	NewDiscussions(ctx context.Context, dir string, since time.Time, limit int) ([]Item, error)
}
