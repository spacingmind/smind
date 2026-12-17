package runs

import (
	"strconv"
	"strings"

	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/taskrunner"
)

// readOnlyTools are tool names (lower-cased) that cannot change anything:
// Claude Code's inspection tools, TodoWrite (bookkeeping) and the ACP kinds
// that only read or think. Shell tools are deliberately absent: permpolicy's
// read-only grant classification is unexported and needs a request with a
// worktree, so a shell call is always "some" (a conservative choice).
var readOnlyTools = map[string]bool{
	"read": true, "grep": true, "glob": true, "ls": true,
	"webfetch": true, "websearch": true, "notebookread": true, "todowrite": true,
	"search": true, "fetch": true, "think": true,
}

// browserReadTools are the browser MCP tools that only observe a page
// (internal/browser: browser_open/close act, the rest read).
var browserReadTools = map[string]bool{
	"browser_snapshot": true, "browser_screenshot": true, "browser_console": true,
	"browser_tabs": true, "browser_wait": true,
}

// fastReadTools are the fast tools MCP server's tools (#1296): all read-only.
var fastReadTools = map[string]bool{
	"fast_search": true, "fast_outline": true, "fast_slice": true,
}

// isReadOnlyTool reports whether a tool name is known not to change anything.
func isReadOnlyTool(name string) bool {
	n := strings.ToLower(strings.TrimSpace(name))
	if n == "" {
		return false
	}
	if strings.HasPrefix(n, "mcp__") { // only the built-in browser and fast servers are trusted
		rest := strings.TrimPrefix(n, "mcp__")
		server, tool, ok := strings.Cut(rest, "__")
		return ok && ((server == "smind-browser" && browserReadTools[tool]) || (server == "smind-fast" && fastReadTools[tool]))
	}
	return readOnlyTools[n] || browserReadTools[n]
}

// classifyRunSideEffects says what an interrupted run may have changed, from
// its persisted events: store.SideEffectsNone only when every tool call is
// known read-only (a failed read-only call is ignored); anything else, a call
// whose outcome is unknown (still running), an unknown or unnamed tool, any
// shell call, a failed non-read-only call, is store.SideEffectsSome.
func classifyRunSideEffects(rows []store.RunEvent) string {
	type call struct{ name, status string }
	calls := map[string]*call{}
	var order []string
	for i, row := range rows {
		e, err := decodeEvent(row.EventData)
		if err != nil {
			return store.SideEffectsSome // an unreadable row may hide a tool call
		}
		if e.Type != taskrunner.EventTypeToolCall {
			continue
		}
		id := e.ToolCallID
		if id == "" { // no id to merge by: each event stands alone
			id = "\x00anon" + strconv.Itoa(i)
		}
		c := calls[id]
		if c == nil {
			c = &call{}
			calls[id] = c
			order = append(order, id)
		}
		if c.name == "" {
			c.name = e.ToolName
		}
		if e.ToolStatus != "" {
			c.status = e.ToolStatus
		}
	}
	for _, id := range order {
		c := calls[id]
		if c.status != taskrunner.ToolStatusSuccess && c.status != taskrunner.ToolStatusFailure {
			return store.SideEffectsSome // unknown outcome
		}
		if !isReadOnlyTool(c.name) {
			return store.SideEffectsSome
		}
	}
	return store.SideEffectsNone
}

// interruptedSideEffects classifies every run still marked running (about to
// be interrupted by this restart). A run whose events cannot be read is
// "some": never assume it changed nothing.
func interruptedSideEffects(st *store.Store) (map[string]string, error) {
	ids, err := st.ListRunningRunIDs()
	if err != nil {
		return nil, err
	}
	out := make(map[string]string, len(ids))
	for _, id := range ids {
		rows, err := st.ListRunEvents(id)
		if err != nil {
			out[id] = store.SideEffectsSome
			continue
		}
		out[id] = classifyRunSideEffects(rows)
	}
	return out, nil
}
