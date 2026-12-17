package goal

import "strings"

// Connection grants (#1584). A goal's Connections list the connections its
// agents may use, each with the highest action class granted for it, as
// "<connection>=<class>" ("gmail=send_private"). A bare "<connection>" grants
// read only. A connection is an MCP server: the <server> of a
// mcp__<server>__<tool> name, or the first part of a dotted adapter name
// (github.create_issue). The grant is the permission check on every MCP call
// of a goal run; the per-profile MCP tool allowlist only filters what an
// agent is shown.

// Grant is one connection a goal may use and the highest class granted.
type Grant struct {
	Connection string      `json:"connection"`
	Class      ActionClass `json:"class"`
}

// String is the grant as a goal's Connections entry.
func (g Grant) String() string {
	if g.Class == ClassRead {
		return g.Connection
	}
	return g.Connection + "=" + string(g.Class)
}

// ParseGrant reads one Connections entry.
func ParseGrant(s string) (Grant, error) {
	name, class, hasClass := strings.Cut(strings.TrimSpace(s), "=")
	name = strings.TrimSpace(name)
	if name == "" || strings.Contains(name, "*") {
		return Grant{}, invalid("connection %q: want a connection name, optionally =<class>", s)
	}
	g := Grant{Connection: name, Class: ClassRead}
	if hasClass {
		c, err := ParseActionClass(class)
		if err != nil {
			return Grant{}, invalid("connection %q: %v", s, err)
		}
		if c.RefusedForAgents() {
			return Grant{}, invalid("connection %q: money and legal calls are never granted; the Human makes them", s)
		}
		g.Class = c
	}
	return g, nil
}

// GrantFor returns the grant a goal's connections hold for connection.
// Entries that do not parse grant nothing.
func GrantFor(connections []string, connection string) (Grant, bool) {
	if connection == "" {
		return Grant{}, false
	}
	for _, s := range connections {
		g, err := ParseGrant(s)
		if err == nil && g.Connection == connection {
			return g, true
		}
	}
	return Grant{}, false
}

// ConnectionOf names the connection of an MCP tool name: its server, or the
// first part of a dotted or colon-separated name; "" when it names none.
func ConnectionOf(name string) string {
	if server, _ := SplitMCPTool(name); server != "" {
		return server
	}
	if i := strings.IndexAny(name, ".:"); i > 0 && i < len(name)-1 {
		return name[:i]
	}
	return ""
}
