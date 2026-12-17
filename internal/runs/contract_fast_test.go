package runs

import (
	"testing"

	"github.com/spacingmind/smind/internal/store"
)

// #1296: a managed seat, lead or peer, gets the fast tools by default, with
// only the daemon home and the run id in their env.
func TestDrive_ManagedSeatsGetFastToolsByDefault(t *testing.T) {
	t.Parallel()
	for name, orch := range map[string]bool{"lead": true, "peer": false} {
		c, runID := policyFor(t, store.AgentProfile{OrchestrationTools: boolPtr(orch)})
		if c.Mcp == nil || !c.Mcp.FastTools {
			t.Fatalf("%s: Mcp = %+v, want fast tools on", name, c.Mcp)
		}
		if len(c.Mcp.FastEnv) != 2 || c.Mcp.FastEnv["SMIND_HOME"] != "/daemon/home" || c.Mcp.FastEnv["SMIND_RUN_ID"] != runID {
			t.Fatalf("%s: fast env = %v", name, c.Mcp.FastEnv)
		}
		if !orch && c.Mcp.Env != nil {
			t.Fatalf("a peer keeps no orchestration env: %v", c.Mcp.Env)
		}
	}
}

// fastTools=false switches them off; true is the same as the default.
func TestDrive_FastToolsProfileSwitch(t *testing.T) {
	t.Parallel()
	c, _ := policyFor(t, store.AgentProfile{OrchestrationTools: boolPtr(true), FastTools: boolPtr(false)})
	if c.Mcp == nil || c.Mcp.FastTools || c.Mcp.FastEnv != nil {
		t.Fatalf("Mcp = %+v, want fast tools off", c.Mcp)
	}
	c, _ = policyFor(t, store.AgentProfile{OrchestrationTools: boolPtr(false), FastTools: boolPtr(true)})
	if c.Mcp == nil || !c.Mcp.FastTools {
		t.Fatalf("Mcp = %+v, want fast tools on", c.Mcp)
	}
}

// An unmanaged profile gets no MCP policy at all, so no fast tools: a
// policy would switch its run to strict MCP.
func TestDrive_UnmanagedProfileGetsNoFastTools(t *testing.T) {
	t.Parallel()
	c, _ := policyFor(t, store.AgentProfile{Instructions: "ROLE", FastTools: boolPtr(true)})
	if c.Mcp != nil {
		t.Fatalf("Mcp = %+v, want none", c.Mcp)
	}
}

// The fast tools are built in and read-only: an interrupted run that only
// used them changed nothing, and a goal's connection grants do not class them.
func TestFastTools_ReadOnlyAndNotGoalClassed(t *testing.T) {
	t.Parallel()
	for _, n := range []string{"mcp__smind-fast__fast_search", "mcp__smind-fast__fast_outline", "mcp__smind-fast__fast_slice"} {
		if !isReadOnlyTool(n) {
			t.Errorf("%s must be read-only", n)
		}
		if got := mcpToolName("run "+n, nil); got != "" {
			t.Errorf("mcpToolName(%q) = %q, want it left alone", n, got)
		}
	}
	for _, n := range []string{"mcp__smind-fast__other", "mcp__other__fast_search"} {
		if isReadOnlyTool(n) {
			t.Errorf("%s must not be read-only", n)
		}
	}
}
