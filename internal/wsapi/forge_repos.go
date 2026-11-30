package wsapi

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"strings"
	"unicode"

	"github.com/spacingmind/smind/internal/forge"
)

// handleForgeRepos exposes the daemon host's repository list to humans only.
func handleForgeRepos(gh *githubHolder) handlerFunc {
	return func(ctx context.Context, rc *requestContext, raw json.RawMessage) (any, error) {
		if rc == nil || rc.runScoped {
			return nil, &rpcCodeError{code: codeForbidden, msg: "forge.repos is not available to agents"}
		}
		var p struct {
			Query  string `json:"query"`
			Cursor string `json:"cursor"`
			Limit  int    `json:"limit"`
		}
		invalid := func() (any, error) { return nil, &rpcCodeError{code: codeInvalid, msg: "forge.repos: invalid params"} }
		raw = bytes.TrimSpace(raw)
		if len(raw) == 0 || bytes.Equal(raw, []byte("null")) {
			raw = json.RawMessage(`{}`)
		}
		if raw[0] != '{' {
			return invalid()
		}
		d := json.NewDecoder(bytes.NewReader(raw))
		d.DisallowUnknownFields()
		if err := d.Decode(&p); err != nil {
			return invalid()
		}
		if err := d.Decode(new(any)); err != io.EOF {
			return invalid()
		}
		if len(strings.TrimSpace(p.Query)) > 200 || len(strings.TrimSpace(p.Cursor)) > 256 {
			return invalid()
		}
		if strings.ContainsFunc(p.Cursor, func(r rune) bool { return unicode.IsControl(r) || unicode.IsSpace(r) }) {
			return invalid()
		}
		if gh == nil || gh.c == nil {
			return nil, forge.NewError(forge.CodeCLIMissing, "")
		}
		res, err := gh.c.ListRepos(ctx, forge.RepoListQuery{Query: p.Query, Cursor: p.Cursor, Limit: p.Limit})
		if err != nil {
			return nil, err
		}
		return struct {
			Forge string `json:"forge"`
			forge.RepoListResult
		}{Forge: "github", RepoListResult: res}, nil
	}
}
