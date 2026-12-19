// Package mcplazy is the contract between the run builder and smind's lazy
// MCP proxy (#1283). A plugin can mark a stdio MCP server lazy in its
// manifest; a run then does not get that server directly. It gets one
// `smind mcp lazy` server instead, which offers two tools (search and call)
// and starts a lazy server, and lists its tools, only when the agent first
// searches it or calls one of its tools. The servers' configurations travel
// in the proxy's environment (EnvServers), which the CLI's MCP config file
// keeps out of argv like any other server's env.
package mcplazy

import (
	"encoding/json"
	"fmt"
)

// Name is the reserved server name of the lazy proxy in a run.
const Name = "smind-lazy"

// EnvServers names the env var that holds the lazy servers, a JSON list of
// Server.
const EnvServers = "SMIND_LAZY_SERVERS"

// MaxServers caps how many servers one proxy fronts.
const MaxServers = 32

// Server is one lazy stdio server as the proxy starts it. Name is the run's
// wire name (`<plugin>__<server>`), so a proxied tool is known to the
// permission policy as `mcp__<Name>__<tool>`, exactly as if the server were
// connected directly.
type Server struct {
	Name    string            `json:"name"`
	Command string            `json:"command"`
	Args    []string          `json:"args,omitempty"`
	Env     map[string]string `json:"env,omitempty"`
}

// Encode is the EnvServers value for servers.
func Encode(servers []Server) (string, error) {
	b, err := json.Marshal(servers)
	return string(b), err
}

// Decode parses an EnvServers value. An empty value is no servers.
func Decode(raw string) ([]Server, error) {
	if raw == "" {
		return nil, nil
	}
	var out []Server
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return nil, fmt.Errorf("%s is not a JSON list of servers: %w", EnvServers, err)
	}
	if len(out) > MaxServers {
		return nil, fmt.Errorf("%s has %d servers, over the %d cap", EnvServers, len(out), MaxServers)
	}
	seen := map[string]bool{}
	for _, s := range out {
		if s.Name == "" || s.Command == "" {
			return nil, fmt.Errorf("%s: a server needs a name and a command", EnvServers)
		}
		if seen[s.Name] {
			return nil, fmt.Errorf("%s: server %q is listed twice", EnvServers, s.Name)
		}
		seen[s.Name] = true
	}
	return out, nil
}
