package taskrunner

import (
	"context"
	"encoding/json"
	"reflect"
	"testing"

	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/toolfilter"
)

func toolsCtx(tools []string, p *McpPolicy) context.Context {
	return WithRunContract(context.Background(), RunContract{Tools: tools, Mcp: p})
}

// Profile_ToolAllowlist_HidesOthers: a profile's allowlist drops every server
// that cannot show an allowed tool, from the legacy path and the managed path.
func TestProfile_ToolAllowlist_HidesOthers(t *testing.T) {
	t.Parallel()
	r := policyRunner(stdioRow("github", "x"), stdioRow("jira", "x"), stdioRow("docs", "x"))

	got, err := r.mcpRowsFor(toolsCtx([]string{"github__list_*", "docs"}, nil), 1)
	if err != nil || !reflect.DeepEqual(names(got), []string{"github", "docs"}) {
		t.Fatalf("legacy path rows = %v, err %v; want [github docs]", names(got), err)
	}

	// Managed path: the orchestration entry is hidden too unless allowed.
	got, err = r.mcpRowsFor(toolsCtx([]string{"jira"}, &McpPolicy{Orchestration: true, Env: seatEnv()}), 1)
	if err != nil || !reflect.DeepEqual(names(got), []string{"jira"}) {
		t.Fatalf("managed path rows = %v, err %v; want [jira]", names(got), err)
	}

	// Allowing the built-in's tools keeps it and tells it which ones stay.
	got, err = r.mcpRowsFor(toolsCtx([]string{"smind__task_list"}, &McpPolicy{Orchestration: true, Env: seatEnv()}), 1)
	if err != nil || !reflect.DeepEqual(names(got), []string{"smind"}) {
		t.Fatalf("builtin rows = %v, err %v", names(got), err)
	}
	var env map[string]string
	if err := json.Unmarshal([]byte(got[0].Env), &env); err != nil {
		t.Fatal(err)
	}
	if env[toolfilter.EnvTools] != `["smind__task_list"]` || env["SMIND_RUN_ID"] != "run-1" {
		t.Fatalf("builtin env = %v", env)
	}
}

// Unset allowlist: no row is touched, on either path.
func TestToolAllowlist_UnsetChangesNothing(t *testing.T) {
	t.Parallel()
	rows := []store.McpServer{stdioRow("a", "x"), stdioRow("b", "x")}
	r := policyRunner(rows...)
	for _, tools := range [][]string{nil, {}} {
		got, err := r.mcpRowsFor(toolsCtx(tools, nil), 1)
		if err != nil || !reflect.DeepEqual(got, rows) {
			t.Fatalf("tools=%v rows = %+v, err %v", tools, got, err)
		}
	}
	got, _ := r.mcpRowsFor(toolsCtx(nil, &McpPolicy{Orchestration: true, Env: seatEnv()}), 1)
	if len(got) != 3 {
		t.Fatalf("managed rows = %v", names(got))
	}
	var env map[string]string
	_ = json.Unmarshal([]byte(got[2].Env), &env)
	if _, set := env[toolfilter.EnvTools]; set {
		t.Fatalf("an unset allowlist must not reach the built-in server: %v", env)
	}
}
