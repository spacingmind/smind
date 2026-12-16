package ghctx

import (
	"context"
	"net/url"
	"strconv"
	"strings"

	"github.com/spacingmind/smind/internal/forge"
)

// labelColor is the color of a label CreateIssue makes for a goal.
const labelColor = "5319e7"

// CreateIssue opens an issue with `gh issue create --title <t> [--label <l>]...
// --body-file -` run in dir, the body on stdin (never argv). Each label is
// first made with `gh label create <l> --force` (which leaves an existing
// label in place, apart from its color and description), because gh refuses
// a label the repo does not have. The URL gh prints is validated against the
// repo's host before it is trusted.
func (c *Client) CreateIssue(ctx context.Context, dir string, in forge.CreateIssueInput) (forge.IssueRef, error) {
	if strings.TrimSpace(in.Title) == "" {
		return forge.IssueRef{}, forge.NewError(forge.CodeError, "invalid issue arguments")
	}
	for _, l := range in.Labels {
		if strings.TrimSpace(l) == "" || strings.HasPrefix(l, "-") || strings.Contains(l, ",") {
			return forge.IssueRef{}, forge.NewError(forge.CodeError, "invalid issue arguments")
		}
	}
	ctx, cancel := context.WithTimeout(ctx, prTimeout)
	defer cancel()
	repo, err := c.knownRepo(ctx, dir)
	if err != nil {
		return forge.IssueRef{}, err
	}
	for _, l := range in.Labels {
		if _, err := c.run(ctx, dir, "label", "create", l, "--color", labelColor, "--description", "Work from an smind goal plan", "--force"); err != nil {
			return forge.IssueRef{}, c.mapRunError(ctx, err)
		}
	}
	args := []string{"issue", "create", "--title", in.Title}
	for _, l := range in.Labels {
		args = append(args, "--label", l)
	}
	args = append(args, "--body-file", "-")
	out, err := c.runIn(ctx, dir, in.Body, args...)
	if err != nil {
		return forge.IssueRef{}, c.mapRunError(ctx, err)
	}
	lines := strings.Split(strings.TrimSpace(out), "\n")
	canon, ok := forge.ValidIssueURL(strings.TrimSpace(lines[len(lines)-1]), repo.Host)
	if !ok {
		return forge.IssueRef{}, forge.NewError(forge.CodeError, "gh issue create printed no usable issue url")
	}
	u, err := url.Parse(canon)
	if err != nil {
		return forge.IssueRef{}, forge.NewError(forge.CodeError, "gh issue create printed no usable issue url")
	}
	n, err := strconv.Atoi(u.Path[strings.LastIndex(u.Path, "/")+1:])
	if err != nil || n <= 0 {
		return forge.IssueRef{}, forge.NewError(forge.CodeError, "gh issue create printed no usable issue url")
	}
	return forge.IssueRef{Number: n, URL: canon}, nil
}

var _ forge.IssueCreator = (*Client)(nil)
