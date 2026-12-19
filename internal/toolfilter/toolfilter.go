// Package toolfilter is the per-profile MCP tool allowlist (#1283): which MCP
// servers and tools a run is shown. It only narrows what a run sees to save
// its context and cut tool-selection mistakes. It is NOT a permission: the
// permission policy and merge rules never read it.
//
// A pattern is one of:
//
//   - a bare name or glob without "__" (`github`, `git*`): every tool of each
//     server whose name matches;
//   - `server__tool` (the name the CLI shows, minus its `mcp__` prefix), each
//     side a glob (`github__list_*`, `*__search`).
//
// Globs use path.Match syntax restricted to `*` and `?`. No pattern list (nil
// or empty) means unset: everything is visible.
package toolfilter

import (
	"fmt"
	"path"
	"strings"
)

// Limits on a configured list.
const (
	MaxPatterns   = 64
	MaxPatternLen = 128
)

// EnvTools names the env var that tells the built-in smind MCP server which of
// its own tools stay visible (a JSON list of patterns).
const EnvTools = "SMIND_MCP_TOOLS"

// Sep joins a server name and a tool name.
const Sep = "__"

// Validate checks a configured pattern list.
func Validate(patterns []string) error {
	if len(patterns) > MaxPatterns {
		return fmt.Errorf("tools has %d entries, over the %d cap", len(patterns), MaxPatterns)
	}
	for _, p := range patterns {
		if p == "" || strings.TrimSpace(p) != p {
			return fmt.Errorf("tools entry %q must be non-empty with no surrounding spaces", p)
		}
		if len(p) > MaxPatternLen {
			return fmt.Errorf("tools entry %.20q... is over %d bytes", p, MaxPatternLen)
		}
		for _, r := range p {
			ok := r == '*' || r == '?' || r == '_' || r == '-' || r == '.' || r == ':' ||
				(r >= '0' && r <= '9') || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z')
			if !ok {
				return fmt.Errorf("tools entry %q: only letters, digits, _ - . : * ? are allowed", p)
			}
		}
		if _, err := path.Match(p, ""); err != nil {
			return fmt.Errorf("tools entry %q: %v", p, err)
		}
	}
	return nil
}

// ServerVisible reports whether a server can show any tool under patterns:
// the server is delivered to the run only then. Unset patterns: always.
func ServerVisible(patterns []string, server string) bool {
	if len(patterns) == 0 {
		return true
	}
	for _, p := range patterns {
		if globMatch(p, server) {
			return true
		}
		// The server part ends at some Sep: a plugin server's own name has
		// one too (`acme__drive`), so try every split, not just the first.
		for i := strings.Index(p, Sep); i >= 0; {
			if globMatch(p[:i], server) {
				return true
			}
			j := strings.Index(p[i+len(Sep):], Sep)
			if j < 0 {
				break
			}
			i += len(Sep) + j
		}
	}
	return false
}

// ToolVisible reports whether one tool of a server is visible. Unset: true.
func ToolVisible(patterns []string, server, tool string) bool {
	if len(patterns) == 0 {
		return true
	}
	full := server + Sep + tool
	for _, p := range patterns {
		if strings.Contains(p, Sep) {
			if globMatch(p, full) {
				return true
			}
		} else if globMatch(p, server) {
			return true
		}
	}
	return false
}

func globMatch(pattern, name string) bool {
	ok, err := path.Match(pattern, name)
	return err == nil && ok
}
