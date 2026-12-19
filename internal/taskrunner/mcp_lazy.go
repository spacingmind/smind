package taskrunner

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/spacingmind/smind/internal/mcplazy"
	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/toolfilter"
)

// lazyMcpName is the reserved name of the lazy proxy (#1283). Like
// fastMcpName it is reserved for every run: only the daemon builds it.
const lazyMcpName = mcplazy.Name

// wrapLazy replaces the plugin stdio rows marked lazy with one row for the
// lazy proxy (`<smind> mcp lazy`), which starts each of them on first use.
// The proxy gets the servers in its env, the profile's tool patterns (so a
// hidden tool stays hidden) and env (the run's SMIND_HOME and SMIND_RUN_ID,
// for the permission check on each proxied call). Rows not marked lazy pass
// through unchanged; with none marked, rows is returned as is.
func (r *Runner) wrapLazy(rows []store.McpServer, tools []string, env map[string]string) ([]store.McpServer, error) {
	var lazy []mcplazy.Server
	out := make([]store.McpServer, 0, len(rows))
	for _, row := range rows {
		if !row.Lazy || row.OwnerPlugin == "" || row.Transport != "stdio" || len(lazy) >= mcplazy.MaxServers {
			out = append(out, row)
			continue
		}
		s := mcplazy.Server{Name: row.Name, Command: row.Command}
		if strings.TrimSpace(row.Args) != "" {
			if err := json.Unmarshal([]byte(row.Args), &s.Args); err != nil {
				return nil, fmt.Errorf("mcp server %q: args: %w", row.Name, err)
			}
		}
		if strings.TrimSpace(row.Env) != "" {
			if err := json.Unmarshal([]byte(row.Env), &s.Env); err != nil {
				return nil, fmt.Errorf("mcp server %q: env: %w", row.Name, err)
			}
		}
		lazy = append(lazy, s)
	}
	if len(lazy) == 0 {
		return rows, nil
	}
	enc, err := mcplazy.Encode(lazy)
	if err != nil {
		return nil, err
	}
	penv := map[string]string{mcplazy.EnvServers: enc}
	for _, k := range []string{"SMIND_HOME", "SMIND_RUN_ID"} {
		if v := env[k]; v != "" {
			penv[k] = v
		}
	}
	if len(tools) > 0 {
		b, _ := json.Marshal(tools)
		penv[toolfilter.EnvTools] = string(b)
	}
	args, _ := json.Marshal([]string{"mcp", "lazy"})
	envJSON, err := json.Marshal(penv)
	if err != nil {
		return nil, err
	}
	return append(out, store.McpServer{
		Name: lazyMcpName, Transport: "stdio", Command: r.smindBinaryPath(),
		Args: string(args), Env: string(envJSON), Enabled: true,
	}), nil
}

// lazySecrets is what mcpSecrets reads inside the proxy row: the env values
// and non-flag args of every server it fronts.
func lazySecrets(raw string) []store.McpServer {
	servers, err := mcplazy.Decode(raw)
	if err != nil {
		return nil
	}
	rows := make([]store.McpServer, 0, len(servers))
	for _, s := range servers {
		args, _ := json.Marshal(s.Args)
		env, _ := json.Marshal(s.Env)
		rows = append(rows, store.McpServer{Name: s.Name, Args: string(args), Env: string(env)})
	}
	return rows
}
