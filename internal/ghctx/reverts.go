package ghctx

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/spacingmind/smind/internal/forge"
)

// maxReverts caps one MergedReverts list.
const maxReverts = 100

// revertTitlePrefix starts the title of a pull request made with GitHub's
// Revert button: `Revert "<title of the reverted pull request>"`.
const revertTitlePrefix = `Revert "`

// MergedReverts lists dir's merged pull requests whose title starts with
// `Revert "`, with one `gh pr list --state merged` call (#1587). Titles are
// bounded like search rows; a row whose title only mentions a revert is
// dropped.
func (c *Client) MergedReverts(ctx context.Context, dir string, limit int) ([]forge.Item, error) {
	if limit <= 0 || limit > maxReverts {
		limit = maxReverts
	}
	ctx, cancel := context.WithTimeout(ctx, searchTimeout)
	defer cancel()
	out, err := c.run(ctx, dir, "pr", "list", "--state", "merged", "--limit", strconv.Itoa(limit),
		"--search", `"Revert" in:title sort:updated-desc`, "--json", "number,title")
	if err != nil {
		return nil, c.mapRunError(ctx, err)
	}
	var rows []struct {
		Number int    `json:"number"`
		Title  string `json:"title"`
	}
	if err := json.Unmarshal([]byte(out), &rows); err != nil {
		return nil, fmt.Errorf("parse gh pr list output: %w", err)
	}
	items := make([]forge.Item, 0, len(rows))
	for _, r := range rows {
		if r.Number <= 0 || !strings.HasPrefix(r.Title, revertTitlePrefix) {
			continue
		}
		items = append(items, forge.Item{Number: r.Number, Title: clipField(r.Title, 300), State: "merged"})
	}
	return items, nil
}

// The goal runner reaches these through type assertions on the provider.
var (
	_ forge.RevertLister     = (*Client)(nil)
	_ forge.DiscussionLister = (*Client)(nil)
)
