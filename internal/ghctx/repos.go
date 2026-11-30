package ghctx

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/spacingmind/smind/internal/forge"
)

const repoListTTL = 60 * time.Second
const repoListGraphQL = `query($first:Int!,$after:String){viewer{repositories(first:$first,after:$after,affiliations:[OWNER,ORGANIZATION_MEMBER,COLLABORATOR],orderBy:{field:UPDATED_AT,direction:DESC}){pageInfo{hasNextPage endCursor} nodes{nameWithOwner description isPrivate defaultBranchRef{name} url sshUrl updatedAt}}}}`

var _ forge.RepoLister = (*Client)(nil)

func (c *ttlCache) clear() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.entry = map[string]cacheEntry{}
}

// InvalidateRepoList discards repositories cached before an auth change.
func (c *Client) InvalidateRepoList() {
	c.repoListMu.Lock()
	defer c.repoListMu.Unlock()
	c.repoList.clear()
}

// ListRepos shares identical reads and caches only successful pages for 60s.
// Search filters one bounded page, rather than walking every repository.
func (c *Client) ListRepos(ctx context.Context, q forge.RepoListQuery) (forge.RepoListResult, error) {
	// Keep invalidation from racing an old flight that could repopulate the cache.
	c.repoListMu.RLock()
	defer c.repoListMu.RUnlock()
	q.Query, q.Cursor = strings.TrimSpace(q.Query), strings.TrimSpace(q.Cursor)
	if q.Limit <= 0 {
		q.Limit = 30
	}
	if q.Limit > 50 {
		q.Limit = 50
	}
	key := q.Query + "\x00" + q.Cursor + "\x00" + strconv.Itoa(q.Limit)
	if v, ok := c.repoList.get(key); ok {
		return v.(forge.RepoListResult), nil
	}
	v, err := c.flights.do("r\x00"+key, func() (any, error) {
		if v, ok := c.repoList.get(key); ok {
			return v, nil
		}
		res, err := c.listRepos(ctx, q)
		if err == nil {
			c.repoList.set(key, res)
		}
		return res, err
	})
	if err != nil {
		return forge.RepoListResult{}, err
	}
	return v.(forge.RepoListResult), nil
}

func (c *Client) listRepos(ctx context.Context, q forge.RepoListQuery) (forge.RepoListResult, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	first := q.Limit
	if q.Query != "" {
		first = 100
	}
	args := []string{"api", "graphql", "-f", "query=" + repoListGraphQL, "-F", "first=" + strconv.Itoa(first)}
	if q.Cursor != "" {
		args = append(args, "-f", "after="+q.Cursor)
	}
	out, err := c.run(ctx, "", args...)
	if err != nil {
		return forge.RepoListResult{}, c.mapRunError(ctx, err)
	}
	var response struct {
		Data struct {
			Viewer struct {
				Repositories struct {
					PageInfo struct {
						HasNextPage bool
						EndCursor   string
					}
					Nodes []struct {
						NameWithOwner, Description, URL, SSHURL, UpdatedAt string
						IsPrivate                                          bool
						DefaultBranchRef                                   *struct{ Name string }
					}
				}
			}
		}
		Errors []struct {
			Message    string
			Type       string
			Extensions struct{ Code string }
		}
	}
	if err := json.Unmarshal([]byte(out), &response); err != nil {
		return forge.RepoListResult{}, forge.NewError(forge.CodeError, "Invalid repository list response from GitHub.")
	}
	if len(response.Errors) > 0 {
		var details []string
		for _, e := range response.Errors {
			details = append(details, e.Type+" "+e.Extensions.Code+" "+e.Message)
		}
		detail := strings.Join(details, "; ")
		// GraphQL uses symbolic codes even with an HTTP 200 response.
		detail = strings.NewReplacer("RATE_LIMITED", "rate limit", "UNAUTHENTICATED", "unauthenticated").Replace(detail)
		return forge.RepoListResult{}, c.mapRunError(ctx, fmt.Errorf("GitHub GraphQL: %s", detail))
	}
	repos := response.Data.Viewer.Repositories
	res := forge.RepoListResult{Items: []forge.RepoItem{}, HasMore: repos.PageInfo.HasNextPage}
	if res.HasMore {
		res.NextCursor = forge.Scrub(repos.PageInfo.EndCursor)
	}
	terms := strings.Fields(strings.ToLower(q.Query))
	for _, n := range repos.Nodes {
		matches := true
		name, description := strings.ToLower(n.NameWithOwner), strings.ToLower(n.Description)
		for _, term := range terms {
			if !strings.Contains(name, term) && !strings.Contains(description, term) {
				matches = false
				break
			}
		}
		if !matches {
			continue
		}
		item := forge.RepoItem{
			FullName: forge.Scrub(n.NameWithOwner), Description: forge.ClipDetail(n.Description), Private: n.IsPrivate,
			CloneURL: repoCloneURL(n.URL, n.NameWithOwner), SSHURL: forge.Scrub(n.SSHURL), UpdatedAt: forge.Scrub(n.UpdatedAt),
		}
		if n.DefaultBranchRef != nil {
			item.DefaultBranch = forge.Scrub(n.DefaultBranchRef.Name)
		}
		res.Items = append(res.Items, item)
		if len(res.Items) == q.Limit {
			break
		}
	}
	return res, nil
}

func repoCloneURL(raw, fullName string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.Opaque != "" {
		u = &url.URL{Scheme: "https", Host: "github.com", Path: "/" + fullName}
	}
	u.RawQuery, u.Fragment, u.RawPath = "", "", ""
	u.Path = strings.TrimSuffix(strings.TrimRight(u.Path, "/"), ".git") + ".git"
	return forge.Scrub(u.String())
}
