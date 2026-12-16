package forge

import (
	"context"
	"net/url"
	"regexp"
	"strings"
)

// IssueCreator opens issues in a workspace's repo (#1578). It is separate from
// Provider so a forge client that cannot write issues still serves the rest.
type IssueCreator interface {
	// CreateIssue opens one issue in dir's repo with in's labels, creating a
	// label first when the repo does not have it yet.
	CreateIssue(ctx context.Context, dir string, in CreateIssueInput) (IssueRef, error)
}

// CreateIssueInput is the issue to open. Body travels on the CLI's stdin.
type CreateIssueInput struct {
	Title  string
	Body   string
	Labels []string
}

// IssueRef is an opened issue.
type IssueRef struct {
	Number int    `json:"number"`
	URL    string `json:"url"`
}

// issuePathRe is the only path shape an issue URL may have.
var issuePathRe = regexp.MustCompile(`^/([A-Za-z0-9_.-]{1,100})/([A-Za-z0-9_.-]{1,100})/issues/([1-9][0-9]{0,9})/?$`)

// ValidIssueURL is ValidPRURL for an issue URL (/<owner>/<name>/issues/<n>).
func ValidIssueURL(raw, host string) (string, bool) {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Opaque != "" || host == "" ||
		!strings.EqualFold(u.Host, host) {
		return "", false
	}
	m := issuePathRe.FindStringSubmatch(u.Path)
	if m == nil || m[1] == "." || m[1] == ".." || m[2] == "." || m[2] == ".." {
		return "", false
	}
	return "https://" + u.Host + "/" + m[1] + "/" + m[2] + "/issues/" + m[3], true
}
