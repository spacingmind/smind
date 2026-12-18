package ghctx

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"
	"time"

	"github.com/spacingmind/smind/internal/forge"
)

// discussionsQuery is the fixed GraphQL document of NewDiscussions. Owner,
// name and first travel as variables, never in the query text.
const discussionsQuery = `query($owner:String!,$name:String!,$first:Int!){repository(owner:$owner,name:$name){discussions(first:$first,orderBy:{field:CREATED_AT,direction:DESC}){nodes{number title url createdAt updatedAt author{login}}}}}`

// maxDiscussions caps one NewDiscussions page.
const maxDiscussions = 50

// NewDiscussions lists dir's Discussions created after since, newest first,
// with one `gh api graphql` call (#1585). A repository with Discussions off
// answers an empty list. Titles are bounded like search rows.
func (c *Client) NewDiscussions(ctx context.Context, dir string, since time.Time, limit int) ([]forge.Item, error) {
	if limit <= 0 || limit > maxDiscussions {
		limit = maxDiscussions
	}
	repo, err := func() (forge.Repo, error) {
		ctx, cancel := context.WithTimeout(ctx, prTimeout)
		defer cancel()
		return c.knownRepo(ctx, dir)
	}()
	if err != nil {
		return nil, err
	}
	m := ownerRepoR.FindStringSubmatch(repo.NameWithOwner)
	if m == nil || !forge.ValidHost(repo.Host) {
		return nil, forge.NewError(forge.CodeError, "unusable repository name or host")
	}
	gqlCtx, cancel := context.WithTimeout(ctx, searchTimeout)
	defer cancel()
	args := []string{"api", "graphql"}
	if !strings.EqualFold(repo.Host, "github.com") {
		args = append(args, "--hostname", repo.Host)
	}
	args = append(args, "-f", "query="+discussionsQuery, "-f", "owner="+m[1], "-f", "name="+m[2], "-F", "first="+strconv.Itoa(limit))
	out, err := c.run(gqlCtx, dir, args...)
	if err != nil {
		return nil, c.mapRunError(gqlCtx, err)
	}
	var v struct {
		Data struct {
			Repository *struct {
				Discussions struct {
					Nodes []struct {
						Number    int
						Title     string
						URL       string
						CreatedAt time.Time
						UpdatedAt string
						Author    *struct{ Login string }
					}
				}
			}
		}
		Errors []struct{ Message string }
	}
	if err := json.Unmarshal([]byte(out), &v); err != nil {
		return nil, forge.NewError(forge.CodeError, "parse gh api graphql output: "+err.Error())
	}
	if len(v.Errors) > 0 {
		return nil, forge.NewError(forge.CodeError, "GitHub GraphQL: "+v.Errors[0].Message)
	}
	items := []forge.Item{}
	if v.Data.Repository == nil {
		return items, nil
	}
	for _, n := range v.Data.Repository.Discussions.Nodes {
		if n.Number <= 0 || !n.CreatedAt.After(since) {
			continue
		}
		it := forge.Item{Number: n.Number, Title: clipField(n.Title, 300), State: "open", URL: n.URL, UpdatedAt: n.UpdatedAt}
		if n.Author != nil {
			it.Author = clipField(n.Author.Login, 100)
		}
		items = append(items, it)
	}
	return items, nil
}
