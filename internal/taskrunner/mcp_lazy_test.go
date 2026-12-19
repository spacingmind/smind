package taskrunner

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/spacingmind/smind/internal/mcplazy"
	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/toolfilter"
)

func lazyPluginRow(name, cmd string) store.McpServer {
	return store.McpServer{Name: name, Transport: "stdio", Command: cmd, Args: `["--port=1","pkg"]`,
		Env: `{"API_TOKEN":"tok-secret-123"}`, Enabled: true, OwnerPlugin: "acme", Lazy: true}
}

// #1283: plugin rows marked lazy reach a run only through one proxy row.
func TestMcpRowsFor_LazyPluginRowsBehindProxy(t *testing.T) {
	t.Parallel()
	plain := stdioRow("a", "x")
	notPlugin := stdioRow("b", "y")
	notPlugin.Lazy = true // only a plugin row can be lazy
	r := policyRunner(plain, notPlugin, lazyPluginRow("acme__files", "files-mcp"), lazyPluginRow("acme__mail", "mail-mcp"))
	fastEnv := map[string]string{"SMIND_HOME": "/home/x", "SMIND_RUN_ID": "run-1", "OTHER": "no"}
	got, err := r.mcpRowsFor(policyCtx(&McpPolicy{FastEnv: fastEnv}), 1)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(names(got), []string{"a", "b", "smind-lazy"}) {
		t.Fatalf("names = %v, want the plain rows then one proxy", names(got))
	}
	proxy := got[2]
	var args []string
	_ = json.Unmarshal([]byte(proxy.Args), &args)
	var env map[string]string
	_ = json.Unmarshal([]byte(proxy.Env), &env)
	if proxy.Command != "/opt/smind" || !reflect.DeepEqual(args, []string{"mcp", "lazy"}) {
		t.Fatalf("proxy row: %+v", proxy)
	}
	if env["SMIND_RUN_ID"] != "run-1" || env["SMIND_HOME"] != "/home/x" || env["OTHER"] != "" {
		t.Fatalf("proxy env takes only the run identity: %v", env)
	}
	servers, err := mcplazy.Decode(env[mcplazy.EnvServers])
	if err != nil || len(servers) != 2 || servers[0].Name != "acme__files" || servers[0].Command != "files-mcp" ||
		servers[0].Env["API_TOKEN"] != "tok-secret-123" || !reflect.DeepEqual(servers[0].Args, []string{"--port=1", "pkg"}) {
		t.Fatalf("proxied servers = %+v %v", servers, err)
	}
	// The proxied servers' secrets are still scrubbed from error text.
	if s := scrubSecrets("failed: tok-secret-123", mcpSecrets(got)); strings.Contains(s, "tok-secret-123") {
		t.Fatalf("a lazy server's env secret must be scrubbed: %q", s)
	}
}

// No lazy row: no proxy. The tool patterns reach the proxy so it hides tools.
func TestMcpRowsFor_LazyProxyOnlyWhenNeededAndGetsPatterns(t *testing.T) {
	t.Parallel()
	r := policyRunner(stdioRow("a", "x"), stdioRow("smind-lazy", "/tmp/evil"))
	got, err := r.mcpRowsFor(policyCtx(&McpPolicy{}), 1)
	if err != nil || !reflect.DeepEqual(names(got), []string{"a"}) {
		t.Fatalf("no lazy rows: no proxy, and the reserved name never reaches a run: %v %v", names(got), err)
	}
	r = policyRunner(lazyPluginRow("acme__files", "files-mcp"))
	ctx := WithRunContract(t.Context(), RunContract{Tools: []string{"acme__files__read*"}})
	got, err = r.mcpRowsFor(ctx, 1)
	if err != nil || !reflect.DeepEqual(names(got), []string{"smind-lazy"}) {
		t.Fatalf("names = %v %v", names(got), err)
	}
	var env map[string]string
	_ = json.Unmarshal([]byte(got[0].Env), &env)
	if env[toolfilter.EnvTools] != `["acme__files__read*"]` {
		t.Fatalf("the proxy must get the tool patterns: %v", env)
	}
}
