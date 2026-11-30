package wsapi

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/forge"
	"github.com/spacingmind/smind/internal/ghctx"
	"github.com/spacingmind/smind/internal/permpolicy"
	"github.com/spacingmind/smind/internal/plugins/host"
)

const reposEmpty = `{"data":{"viewer":{"repositories":{"edges":[],"pageInfo":{"hasNextPage":false}}}}}`

func TestForgeRepos_AuthScope(t *testing.T) {
	t.Setenv("SMIND_HOME", t.TempDir())
	api, _ := newCloseTestAPI(t)
	var calls atomic.Int32
	api.SetGithubClient(ghctx.New(ghctx.WithRunner(func(context.Context, string, ...string) (string, error) { calls.Add(1); return reposEmpty, nil })))
	if !slices.Contains(permpolicy.HumanOnlyRPCs, "forge.repos") || slices.Contains(RunScopedMethods, "forge.repos") {
		t.Fatal("invalid human-only policy")
	}
	for _, kind := range []string{"run", "pairing", "pending", "approved"} {
		t.Run(kind, func(t *testing.T) {
			server, client := newPipeTransportPair()
			defer server.Close()
			defer client.Close()
			c := newConn(server, api.hs)
			c.local = true
			if kind == "run" {
				c.runScoped = true
			} else {
				c.host = &hostPrincipal{kind: kind}
			}
			done := make(chan struct{})
			go func() {
				defer close(done)
				c.dispatch(context.Background(), envelope{ID: "auth", Method: "forge.repos", Params: json.RawMessage(`{}`)})
			}()
			timer := time.AfterFunc(5*time.Second, func() { _ = server.Close() })
			defer timer.Stop()
			b, err := client.Receive()
			if err != nil {
				t.Fatal(err)
			}
			<-done
			var response envelope
			if err = json.Unmarshal(b, &response); err != nil {
				t.Fatal(err)
			}
			if response.Error == nil || response.Error.Code != codeForbidden {
				t.Fatalf("accepted %s", b)
			}
		})
	}
	sess := &pluginSession{caps: map[string]bool{CapTasksRead: true, CapTasksWrite: true, CapEventsObserve: true, CapMcpRead: true, CapProfilesRead: true}}
	_, pe := sess.Request(context.Background(), "forge.repos", json.RawMessage(`{}`))
	if pe == nil || pe.Code != host.ErrCodeForbidden || !strings.Contains(pe.Message, "never available") {
		t.Fatalf("plugin accepted: %v", pe)
	}
	for _, rc := range []*requestContext{nil, {runScoped: true}} {
		_, err := api.hs["forge.repos"](context.Background(), rc, json.RawMessage(`{"secret":true}`))
		var re *rpcCodeError
		if !errors.As(err, &re) || re.code != codeForbidden {
			t.Fatalf("missing defensive guard %v", err)
		}
	}
	for _, p := range []any{
		map[string]any{"unknown": "secret"}, map[string]any{"query": strings.Repeat("a", 201)}, map[string]any{"cursor": strings.Repeat("a", 257)},
		map[string]any{"cursor": "ab cd"}, map[string]any{"cursor": "abc\u007f"}, map[string]any{"cursor": "a\u2003b"}, map[string]any{"cursor": "é"},
		json.RawMessage(`[]`), json.RawMessage(`"secret"`), json.RawMessage(`{"limit":"secret"}`),
	} {
		e := wantAuthErr(t, callOn(t, api, ChannelLoopback, "forge.repos", p), codeInvalid)
		if e.Message != "forge.repos: invalid params" {
			t.Fatal(e)
		}
	}
	for _, raw := range []json.RawMessage{json.RawMessage(`{} {}`), json.RawMessage(`{`)} {
		_, err := api.hs["forge.repos"](context.Background(), &requestContext{}, raw)
		var re *rpcCodeError
		if !errors.As(err, &re) || re.code != codeInvalid || err.Error() != "forge.repos: invalid params" {
			t.Fatal(err)
		}
	}
	if calls.Load() != 0 {
		t.Fatalf("unauthorized/invalid requests spawned gh: %d", calls.Load())
	}
	for _, p := range []any{
		nil,
		json.RawMessage(`null`),
		map[string]any{"limit": 3, "cursor": " cursor-1 ", "query": strings.Repeat("é", 200)},
	} {
		var result struct {
			Forge string `json:"forge"`
			forge.RepoListResult
		}
		decodeAuth(t, callOn(t, api, ChannelLoopback, "forge.repos", p), &result)
		if result.Forge != "github" || result.Items == nil || result.HasMore || result.NextCursor != "" {
			t.Fatalf("%+v", result)
		}
	}
	for _, gh := range []*githubHolder{nil, {}} {
		_, err := handleForgeRepos(gh)(context.Background(), &requestContext{}, nil)
		var fe *forge.Error
		if !errors.As(err, &fe) || fe.Code != forge.CodeCLIMissing {
			t.Fatal(err)
		}
	}
}

func TestForgeRepos_NoTokenLeak(t *testing.T) {
	t.Setenv("SMIND_HOME", t.TempDir())
	api, _ := newCloseTestAPI(t)
	tokens := []string{"ghp_abcdefghijklmnopqrstuvwxyz1234567890", "github_pat_abcdefghijklmnopqrstuvwxyz1234567890", "user:secret", "secret"}
	secret := tokens[0] + " " + tokens[1] + " https://user:secret@github.com/o/r"
	node := map[string]any{"nameWithOwner": "o/r", "description": secret, "url": "https://user:secret@github.com/o/r", "sshUrl": "git@github.com:o/r.git", "defaultBranchRef": map[string]string{"name": "main"}}
	out, err := json.Marshal(map[string]any{"data": map[string]any{"viewer": map[string]any{"repositories": map[string]any{"edges": []any{map[string]any{"cursor": "c1", "node": node}}}}}})
	if err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"success", "stderr", "graphql", "invalid"} {
		t.Run(mode, func(t *testing.T) {
			api.SetGithubClient(ghctx.New(ghctx.WithRunner(func(context.Context, string, ...string) (string, error) {
				switch mode {
				case "stderr":
					return "", errors.New("HTTP 403 forbidden " + secret + " https://user:secret@github.com/o/r")
				case "graphql":
					b, _ := json.Marshal(map[string]any{"errors": []any{map[string]string{"message": secret, "type": "FORBIDDEN"}}})
					return string(b), nil
				case "invalid":
					return secret, nil
				default:
					return string(out), nil
				}
			})))
			response := callOn(t, api, ChannelLoopback, "forge.repos", nil)
			if mode == "success" {
				var result struct {
					Forge string `json:"forge"`
					forge.RepoListResult
				}
				decodeAuth(t, response, &result)
				if len(result.Items) != 1 || result.Items[0].CloneURL != "https://github.com/o/r.git" {
					t.Fatalf("%+v", result)
				}
			} else if mode == "invalid" {
				wantAuthErr(t, response, forge.CodeError)
			} else {
				wantAuthErr(t, response, forge.CodeForbidden)
			}
			wire, _ := json.Marshal(response)
			for _, token := range tokens {
				if strings.Contains(string(wire), token) {
					t.Fatalf("secret leaked in %s response", mode)
				}
			}
		})
	}
	// Parse failures are fixed messages even when the input contains a token.
	response := callOn(t, api, ChannelLoopback, "forge.repos", map[string]string{tokens[0]: tokens[1]})
	wire, _ := json.Marshal(response)
	for _, token := range tokens {
		if strings.Contains(string(wire), token) {
			t.Fatal("parse error leaked token")
		}
	}
}

func TestForgeRepos_CacheInvalidatedOnAuthChange(t *testing.T) {
	t.Setenv("SMIND_HOME", t.TempDir())
	api, _ := newCloseTestAPI(t)
	var lists atomic.Int32
	fake := &ghFake{authed: true}
	api.SetGithubClient(ghctx.New(ghctx.WithRunner(func(ctx context.Context, dir string, args ...string) (string, error) {
		if len(args) > 1 && args[0] == "api" && args[1] == "graphql" {
			lists.Add(1)
			return reposEmpty, nil
		}
		return fake.run(ctx, dir, args...)
	}), ghctx.WithStdinRunner(fake.runIn)))
	list := func(want int32) {
		t.Helper()
		response := callOn(t, api, ChannelLoopback, "forge.repos", nil)
		if response.Error != nil {
			t.Fatal(response.Error)
		}
		if lists.Load() != want {
			t.Fatalf("list calls=%d want=%d", lists.Load(), want)
		}
	}
	list(1)
	list(1)
	var result forgeStatusResult
	decodeAuth(t, callOn(t, api, ChannelLoopback, "forge.logout", map[string]string{"host": "github.com"}), &result)
	list(2)
	list(2)
	decodeAuth(t, callOn(t, api, ChannelLoopback, "forge.setToken", map[string]string{"token": "ghp_abcdefghijklmnopqrstuvwxyz1234567890"}), &result)
	list(3)
}
