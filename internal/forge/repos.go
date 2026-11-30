package forge

import "context"

// RepoItem is one repository accessible to the daemon host's signed-in user.
type RepoItem struct {
	FullName      string `json:"fullName"`
	Description   string `json:"description"`
	Private       bool   `json:"private"`
	DefaultBranch string `json:"defaultBranch"`
	CloneURL      string `json:"cloneUrl"`
	SSHURL        string `json:"sshUrl"`
	UpdatedAt     string `json:"updatedAt"`
}

// RepoListResult is a bounded page in GitHub's updated-at order.
type RepoListResult struct {
	Items      []RepoItem `json:"items"`
	NextCursor string     `json:"nextCursor,omitempty"`
	HasMore    bool       `json:"hasMore"`
}

// RepoListQuery selects a page, optionally filtered by all query terms.
type RepoListQuery struct {
	Query  string
	Cursor string
	Limit  int
}

// RepoLister is an optional capability, separate from Provider.
type RepoLister interface {
	ListRepos(ctx context.Context, q RepoListQuery) (RepoListResult, error)
}
