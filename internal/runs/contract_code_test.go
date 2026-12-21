package runs

import (
	"testing"

	"github.com/spacingmind/smind/internal/store"
)

// #1695: codeMode is OFF by default (nil or false) and attaches smind-code
// only when explicitly set to true on a profile (both managed and unmanaged).
func TestDrive_CodeModeProfileDefaultOffAndOptIn(t *testing.T) {
	t.Parallel()

	// Managed seat with default (nil) and explicit false: CodeMode stays off.
	for name, cm := range map[string]*bool{"default nil": nil, "explicit false": boolPtr(false)} {
		c, _ := policyFor(t, store.AgentProfile{OrchestrationTools: boolPtr(true), CodeMode: cm})
		if c.Mcp == nil || c.Mcp.CodeMode || c.Mcp.CodeEnv != nil {
			t.Fatalf("managed %s: Mcp = %+v, want CodeMode off", name, c.Mcp)
		}
	}

	// Managed seat with CodeMode true: attaches CodeMode alongside seat policy.
	c, runID := policyFor(t, store.AgentProfile{OrchestrationTools: boolPtr(false), CodeMode: boolPtr(true)})
	if c.Mcp == nil || !c.Mcp.CodeMode || c.Mcp.BrowserOnly {
		t.Fatalf("managed opt-in: Mcp = %+v, want CodeMode on and strict MCP preserved", c.Mcp)
	}
	if len(c.Mcp.CodeEnv) != 2 || c.Mcp.CodeEnv["SMIND_HOME"] != "/daemon/home" || c.Mcp.CodeEnv["SMIND_RUN_ID"] != runID {
		t.Fatalf("managed opt-in CodeEnv = %v", c.Mcp.CodeEnv)
	}

	// Unmanaged profile with default nil/false: no MCP policy at all.
	c, _ = policyFor(t, store.AgentProfile{Instructions: "ROLE"})
	if c.Mcp != nil {
		t.Fatalf("unmanaged default: Mcp = %+v, want nil", c.Mcp)
	}

	// Unmanaged profile with CodeMode true: attaches CodeMode with BrowserOnly=true
	// so strict MCP stays off.
	c, runID = policyFor(t, store.AgentProfile{CodeMode: boolPtr(true)})
	if c.Mcp == nil || !c.Mcp.CodeMode || !c.Mcp.BrowserOnly {
		t.Fatalf("unmanaged opt-in: Mcp = %+v, want CodeMode on with BrowserOnly=true", c.Mcp)
	}
	if len(c.Mcp.CodeEnv) != 2 || c.Mcp.CodeEnv["SMIND_HOME"] != "/daemon/home" || c.Mcp.CodeEnv["SMIND_RUN_ID"] != runID {
		t.Fatalf("unmanaged opt-in CodeEnv = %v", c.Mcp.CodeEnv)
	}
}

// smind-code is built-in (not classed as an external goal connection) and is
// NOT read-only (scripts can edit files and run checks).
func TestCodeMode_NotReadOnlyAndNotGoalClassed(t *testing.T) {
	t.Parallel()
	if isReadOnlyTool("mcp__smind-code__code_run") {
		t.Error("mcp__smind-code__code_run must not be read-only")
	}
	if got := mcpToolName("run mcp__smind-code__code_run", nil); got != "" {
		t.Errorf("mcpToolName(smind-code) = %q, want empty (smind-owned)", got)
	}
}
