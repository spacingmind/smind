package forge

import "context"

// RevertLister lists a repository's merged revert pull requests (#1587). It is
// optional: the goal runner counts reverts of a goal's merged work only
// through a provider that implements it.
type RevertLister interface {
	// MergedReverts returns up to limit merged pull requests of dir's repo
	// whose title starts with `Revert "` (the title of GitHub's Revert
	// button), newest first: one call, no cache. Only Number and Title are set.
	MergedReverts(ctx context.Context, dir string, limit int) ([]Item, error)
}
