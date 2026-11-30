package ghctx

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"reflect"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/forge"
)

const repoPage = `{"data":{"viewer":{"repositories":{"pageInfo":{"hasNextPage":true,"endCursor":"cursor-next"},"nodes":[{"nameWithOwner":"Org/Tool","description":"A FAST engine","isPrivate":true,"defaultBranchRef":{"name":"main"},"url":"https://github.com/Org/Tool/?bad=1#frag","sshUrl":"git@github.com:Org/Tool.git","updatedAt":"2026-11-01T00:00:00Z"},{"nameWithOwner":"Org/Other","description":"slow","url":"https://user:secret@github.com/Org/Other"},{"nameWithOwner":"Org/Empty","url":""}]}}}}`
const emptyRepoPage = `{"data":{"viewer":{"repositories":{"pageInfo":{"hasNextPage":false},"nodes":[]}}}}`

func TestListRepos_PagingAndQuery(t *testing.T) {
	tests := []struct {
		name         string
		q            forge.RepoListQuery
		first, after string
		count        int
		empty        bool
	}{
		{name: "default", first: "30", count: 3},
		{name: "bounded", q: forge.RepoListQuery{Limit: 999, Cursor: " cursor "}, first: "50", after: "cursor", count: 3},
		{name: "query", q: forge.RepoListQuery{Query: " ORG fAsT ", Limit: 1}, first: "100", count: 1},
		{name: "cap matches", q: forge.RepoListQuery{Query: "org", Limit: 1}, first: "100", count: 1},
		{name: "no matches", q: forge.RepoListQuery{Query: "missing"}, first: "100", count: 0},
		{name: "empty", first: "30", count: 0, empty: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			calls := 0
			c := New(WithRunner(func(ctx context.Context, dir string, args ...string) (string, error) {
				calls++
				deadline, ok := ctx.Deadline()
				if !ok || time.Until(deadline) > 15*time.Second {
					t.Error("missing bounded deadline")
				}
				if dir != "" || !reflect.DeepEqual(args[:2], []string{"api", "graphql"}) {
					t.Fatalf("unexpected invocation %q %v", dir, args)
				}
				if !slices.Contains(args, "first="+tt.first) || !slices.Contains(args, "query="+repoListGraphQL) {
					t.Fatal(args)
				}
				if !strings.Contains(repoListGraphQL, "affiliations:[OWNER,ORGANIZATION_MEMBER,COLLABORATOR]") {
					t.Fatal("missing affiliations")
				}
				if tt.after != "" {
					if !slices.Contains(args, "after="+tt.after) {
						t.Fatal(args)
					}
				} else {
					for _, arg := range args {
						if strings.HasPrefix(arg, "after=") {
							t.Fatal(args)
						}
					}
				}
				if tt.empty {
					return emptyRepoPage, nil
				}
				return repoPage, nil
			}))
			got, err := c.ListRepos(context.Background(), tt.q)
			if err != nil || got.Items == nil || len(got.Items) != tt.count || calls != 1 {
				t.Fatalf("%+v %v calls=%d", got, err, calls)
			}
			if got.HasMore == tt.empty || (!tt.empty && got.NextCursor != "cursor-next") || (tt.empty && got.NextCursor != "") {
				t.Fatal(got)
			}
			if len(got.Items) > 0 {
				want := forge.RepoItem{FullName: "Org/Tool", Description: "A FAST engine", Private: true, DefaultBranch: "main", CloneURL: "https://github.com/Org/Tool.git", SSHURL: "git@github.com:Org/Tool.git", UpdatedAt: "2026-11-01T00:00:00Z"}
				if got.Items[0] != want {
					t.Fatalf("%+v", got.Items[0])
				}
				for _, item := range got.Items {
					if strings.Contains(item.CloneURL, "secret") || !strings.HasSuffix(item.CloneURL, ".git") {
						t.Fatal(item)
					}
				}
			}
		})
	}
}

func TestListRepos_SingleFlightAndCache(t *testing.T) {
	var calls atomic.Int32
	var fail atomic.Bool
	now := time.Now()
	started, release := make(chan struct{}), make(chan struct{})
	c := New(WithNow(func() time.Time { return now }), WithRunner(func(context.Context, string, ...string) (string, error) {
		if calls.Add(1) == 1 {
			close(started)
			<-release
		}
		if fail.Load() {
			return "", errors.New("HTTP 429 rate limit")
		}
		return emptyRepoPage, nil
	}))
	const workers = 20
	var wg sync.WaitGroup
	wg.Add(workers)
	for range workers {
		go func() {
			defer wg.Done()
			if _, err := c.ListRepos(context.Background(), forge.RepoListQuery{}); err != nil {
				t.Error(err)
			}
		}()
	}
	<-started
	if calls.Load() != 1 {
		t.Fatal(calls.Load())
	}
	close(release)
	wg.Wait()
	check := func(want int32) {
		t.Helper()
		_, _ = c.ListRepos(context.Background(), forge.RepoListQuery{})
		if calls.Load() != want {
			t.Fatalf("calls=%d want=%d", calls.Load(), want)
		}
	}
	check(1)
	now = now.Add(61 * time.Second)
	check(2)
	c.InvalidateRepoList()
	check(3)
	fail.Store(true)
	c.InvalidateRepoList()
	check(4)
	check(5)
	fail.Store(false)
	check(6)
	check(6)
}

func TestListRepos_RateLimitAndForbidden(t *testing.T) {
	for _, tt := range []struct {
		name, detail, code string
		graphql            bool
	}{
		{name: "429", detail: "HTTP 429 Retry-After: 42", code: forge.CodeRateLimited},
		{name: "secondary", detail: "HTTP 403 secondary rate limit", code: forge.CodeRateLimited},
		{name: "abuse", detail: "HTTP 403 abuse protection", code: forge.CodeRateLimited},
		{name: "forbidden", detail: "HTTP 403 forbidden SAML SSO authorization required", code: forge.CodeError},
		{name: "corporate policy", detail: "HTTP 403 forbidden by corporate policy", code: forge.CodeError},
		{name: "scopes", detail: "HTTP 403 missing scope read:org", code: forge.CodeTokenScopes},
		{name: "auth", detail: "HTTP 401 bad credentials", code: forge.CodeUnauthenticated},
		{name: "missing", code: forge.CodeCLIMissing},
		{name: "graphql rate", detail: `{"errors":[{"type":"RATE_LIMITED","message":"slow down"}]}`, code: forge.CodeRateLimited, graphql: true},
		{name: "graphql auth", detail: `{"errors":[{"extensions":{"code":"UNAUTHENTICATED"},"message":"sign in"}]}`, code: forge.CodeUnauthenticated, graphql: true},
		{name: "graphql forbidden", detail: `{"errors":[{"type":"FORBIDDEN","message":"SSO required"}]}`, code: forge.CodeError, graphql: true},
		{name: "invalid json", detail: `invalid ghp_abcdefghijklmnopqrstuvwxyz123456`, code: forge.CodeError, graphql: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			calls := 0
			now := time.Now()
			c := New(WithNow(func() time.Time { return now }), WithRunner(func(context.Context, string, ...string) (string, error) {
				calls++
				if tt.graphql {
					return tt.detail, nil
				}
				if tt.name == "missing" {
					return "", exec.ErrNotFound
				}
				return "", errors.New(tt.detail)
			}))
			_, err := c.ListRepos(context.Background(), forge.RepoListQuery{})
			var fe *forge.Error
			if !errors.As(err, &fe) || fe.Code != tt.code || calls != 1 {
				t.Fatalf("%+v calls=%d", err, calls)
			}
			if tt.code == forge.CodeRateLimited && !fe.RetryAt.After(now) {
				t.Fatal(fe)
			}
			if tt.name == "429" && !fe.RetryAt.Equal(now.Add(42*time.Second)) {
				t.Fatal(fe)
			}
			if tt.name == "forbidden" && !strings.Contains(fe.Detail, "SSO") {
				t.Fatal(fe)
			}
		})
	}
}

func TestListRepos_LiveIntegration(t *testing.T) {
	if os.Getenv("SMIND_LIVE_GITHUB_TEST") != "1" {
		t.Skip("set SMIND_LIVE_GITHUB_TEST=1 to run live GitHub integration test")
	}
	got, err := New().ListRepos(context.Background(), forge.RepoListQuery{Limit: 1})
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(got)
	if got.Items == nil || len(got.Items) > 1 {
		t.Fatalf("%s", b)
	}
}

func TestListRepos_InvalidateDuringFlight(t *testing.T) {
	started, release := make(chan struct{}), make(chan struct{})
	var calls atomic.Int32
	c := New(WithRunner(func(context.Context, string, ...string) (string, error) {
		if calls.Add(1) == 1 {
			close(started)
			<-release
		}
		return emptyRepoPage, nil
	}))
	readDone := make(chan struct{})
	go func() {
		defer close(readDone)
		_, err := c.ListRepos(context.Background(), forge.RepoListQuery{})
		if err != nil {
			t.Error(err)
		}
	}()
	<-started
	invalidated := make(chan struct{})
	go func() { c.InvalidateRepoList(); close(invalidated) }()
	close(release)
	<-readDone
	<-invalidated
	if _, err := c.ListRepos(context.Background(), forge.RepoListQuery{}); err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 2 {
		t.Fatalf("stale flight repopulated cache: calls=%d", calls.Load())
	}
}
