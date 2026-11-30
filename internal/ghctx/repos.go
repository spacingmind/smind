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

const (
	repoListTTL        = 60 * time.Second
	repoListMaxEntries = 64
	repoListTimeout    = 15 * time.Second
	repoListGraphQL    = `query($first:Int!,$after:String){viewer{repositories(first:$first,after:$after,affiliations:[OWNER,ORGANIZATION_MEMBER,COLLABORATOR],orderBy:{field:UPDATED_AT,direction:DESC}){pageInfo{hasNextPage endCursor} edges{cursor node{nameWithOwner description isPrivate defaultBranchRef{name} url sshUrl updatedAt}}}}}`
)

var _ forge.RepoLister = (*Client)(nil)

type repoFlight struct {
	done chan struct{}
	res  forge.RepoListResult
	err  error
}

func (c *ttlCache) clear() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.entry = map[string]cacheEntry{}
}

// InvalidateRepoList discards repositories cached before an auth change and
// advances the flight generation so any in-flight read cannot repopulate the
// cache or be joined by post-change callers.
func (c *Client) InvalidateRepoList() {
	c.repoListMu.Lock()
	c.repoListGen++
	c.repoListMu.Unlock()
	c.repoList.clear()
}

// ListRepos shares identical reads (with per-caller cancellation isolation)
// and caches only successful pages for 60s in a bounded cache.
func (c *Client) ListRepos(ctx context.Context, q forge.RepoListQuery) (forge.RepoListResult, error) {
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

	c.repoListMu.Lock()
	// Re-check cache under lock before joining or starting a flight.
	if v, ok := c.repoList.get(key); ok {
		c.repoListMu.Unlock()
		return v.(forge.RepoListResult), nil
	}
	gen := c.repoListGen
	flightKey := strconv.FormatUint(gen, 10) + "\x00" + key
	if c.repoFlights == nil {
		c.repoFlights = map[string]*repoFlight{}
	}
	fl, joined := c.repoFlights[flightKey]
	if !joined {
		fl = &repoFlight{done: make(chan struct{})}
		c.repoFlights[flightKey] = fl
		go c.runRepoFlight(fl, gen, flightKey, key, q)
	}
	onJoin := c.onRepoFlightJoin
	c.repoListMu.Unlock()

	if joined && onJoin != nil {
		onJoin()
	}

	select {
	case <-fl.done:
		return fl.res, fl.err
	case <-ctx.Done():
		return forge.RepoListResult{}, forge.NewError(forge.CodeTimeout, "")
	}
}

// runRepoFlight executes one bounded GitHub GraphQL request on its own
// background context so one caller cancelling does not fail shared waiters.
func (c *Client) runRepoFlight(fl *repoFlight, gen uint64, flightKey, cacheKey string, q forge.RepoListQuery) {
	res, err := c.listRepos(context.Background(), q)
	fl.res, fl.err = res, err
	c.repoListMu.Lock()
	if err == nil && c.repoListGen == gen {
		c.repoList.set(cacheKey, res)
	}
	if c.repoFlights[flightKey] == fl {
		delete(c.repoFlights, flightKey)
	}
	c.repoListMu.Unlock()
	close(fl.done)
}

func (c *Client) listRepos(ctx context.Context, q forge.RepoListQuery) (forge.RepoListResult, error) {
	ctx, cancel := context.WithTimeout(ctx, repoListTimeout)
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
					Edges []struct {
						Cursor string
						Node   struct {
							NameWithOwner, Description, URL, SSHURL, UpdatedAt string
							IsPrivate                                          bool
							DefaultBranchRef                                   *struct{ Name string }
						}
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
	res := forge.RepoListResult{Items: []forge.RepoItem{}}
	terms := strings.Fields(strings.ToLower(q.Query))
	var lastConsumedCursor string
	moreInPage := false
	for _, edge := range repos.Edges {
		n := edge.Node
		matches := true
		name, description := strings.ToLower(n.NameWithOwner), strings.ToLower(n.Description)
		for _, term := range terms {
			if !strings.Contains(name, term) && !strings.Contains(description, term) {
				matches = false
				break
			}
		}
		if !matches {
			if len(res.Items) < q.Limit && edge.Cursor != "" {
				lastConsumedCursor = edge.Cursor
			}
			continue
		}
		if len(res.Items) == q.Limit {
			moreInPage = true
			break
		}
		item := forge.RepoItem{
			FullName: forge.Scrub(n.NameWithOwner), Description: forge.ClipDetail(n.Description), Private: n.IsPrivate,
			CloneURL: repoCloneURL(n.URL, n.NameWithOwner), SSHURL: forge.Scrub(n.SSHURL), UpdatedAt: forge.Scrub(n.UpdatedAt),
		}
		if n.DefaultBranchRef != nil {
			item.DefaultBranch = forge.Scrub(n.DefaultBranchRef.Name)
		}
		res.Items = append(res.Items, item)
		if edge.Cursor != "" {
			lastConsumedCursor = edge.Cursor
		}
	}
	if moreInPage {
		res.HasMore = true
		if lastConsumedCursor != "" {
			res.NextCursor = forge.Scrub(lastConsumedCursor)
		} else {
			res.NextCursor = forge.Scrub(repos.PageInfo.EndCursor)
		}
	} else if repos.PageInfo.HasNextPage {
		res.HasMore = true
		res.NextCursor = forge.Scrub(repos.PageInfo.EndCursor)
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
