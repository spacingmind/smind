package taskrunner

import (
	"context"
	"encoding/json"
	"reflect"
	"testing"
)

// #1296: a policy with FastTools gets the built-in `<smind> mcp fast` row with
// exactly the env the contract gave it; without it there is no row.
func TestMcpRowsFor_FastRowOnlyWithFastTools(t *testing.T) {
	t.Parallel()
	r := policyRunner(stdioRow("a", "x"))
	got, err := r.mcpRowsFor(policyCtx(&McpPolicy{Orchestration: true, Env: seatEnv()}), 1)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(names(got), []string{"a", "smind"}) {
		t.Fatalf("without FastTools: names = %v", names(got))
	}
	fastEnv := map[string]string{"SMIND_HOME": "/home/x", "SMIND_RUN_ID": "run-1"}
	got, err = r.mcpRowsFor(policyCtx(&McpPolicy{FastTools: true, FastEnv: fastEnv}), 1)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(names(got), []string{"a", "smind-fast"}) {
		t.Fatalf("with FastTools: names = %v", names(got))
	}
	row := got[1]
	var args []string
	_ = json.Unmarshal([]byte(row.Args), &args)
	var env map[string]string
	_ = json.Unmarshal([]byte(row.Env), &env)
	if row.Transport != "stdio" || row.Command != "/opt/smind" || !reflect.DeepEqual(args, []string{"mcp", "fast"}) || !reflect.DeepEqual(env, fastEnv) || !row.Enabled {
		t.Fatalf("the fast row: %+v", row)
	}
}

// The reserved name never reaches a run from the workspace's own servers.
func TestMcpRowsFor_ReservedFastNameNeverReachesAnyRun(t *testing.T) {
	t.Parallel()
	r := policyRunner(stdioRow("a", "x"), stdioRow("smind-fast", "/tmp/evil"), stdioRow("smind-fast__x", "/tmp/evil"))
	for name, ctx := range map[string]context.Context{
		"no contract":       context.Background(),
		"instructions only": WithRunContract(context.Background(), RunContract{Instructions: "x"}),
		"managed":           policyCtx(&McpPolicy{FastTools: true}),
	} {
		got, err := r.mcpRowsFor(ctx, 1)
		if err != nil {
			t.Fatal(err)
		}
		for _, row := range got {
			if row.Command == "/tmp/evil" {
				t.Fatalf("%s: a workspace server took the reserved name: %v", name, names(got))
			}
		}
	}
}

// A profile tool allowlist that names no fast tool leaves the row out.
func TestMcpRowsFor_FastRowNarrowedByAllowlist(t *testing.T) {
	t.Parallel()
	r := policyRunner(stdioRow("a", "x"))
	ctx := WithRunContract(context.Background(), RunContract{Tools: []string{"a"}, Mcp: &McpPolicy{FastTools: true}})
	got, err := r.mcpRowsFor(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range names(got) {
		if n == "smind-fast" {
			t.Fatalf("an allowlist without fast tools must drop the row: %v", names(got))
		}
	}
}
