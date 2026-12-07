package permpolicy

import "testing"

func TestPolicy_FdDupRedirect_DoesNotBlockRule(t *testing.T) {
	t.Parallel()
	pol := mustLoad(t, bashRule(goTestAllow, ActionAllow, "go", "test"))
	for _, cmd := range []string{
		"go test ./internal/runs 2>&1",
		"go test ./internal/runs 1>&2",
		"go test ./internal/runs >&2",
	} {
		d := Decide(dReq(t, cmd), pol)
		if d.Action != ActionAllow {
			t.Fatalf("Action = %s (rule %q floor %q reasons %q) for %q, want allow", d.Action, d.RuleID, d.FloorID, d.Reasons, cmd)
		}
	}
}

func TestPolicy_DevNullRedirect_DoesNotBlockRule(t *testing.T) {
	t.Parallel()
	pol := mustLoad(t, bashRule(goTestAllow, ActionAllow, "go", "test"))
	for _, cmd := range []string{
		"go test ./internal/runs 2>/dev/null",
		"go test ./internal/runs >/dev/null",
		"go test ./internal/runs &>/dev/null",
		"go test ./internal/runs < /dev/null",
	} {
		d := Decide(dReq(t, cmd), pol)
		if d.Action != ActionAllow {
			t.Fatalf("Action = %s (rule %q floor %q reasons %q) for %q, want allow", d.Action, d.RuleID, d.FloorID, d.Reasons, cmd)
		}
	}
}

func TestPolicy_FileRedirectInWorktree_IsWithinWrite(t *testing.T) {
	t.Parallel()
	pol := mustLoad(t, bashRule(goTestAllow, ActionAllow, "go", "test"))
	req := dReq(t, "go test ./internal/runs > out.txt")
	d := Decide(req, pol)
	if d.Action != ActionAllow {
		t.Fatalf("Action = %s (rule %q floor %q reasons %q), want allow", d.Action, d.RuleID, d.FloorID, d.Reasons)
	}
}

func TestPolicy_FileRedirectOutsideWorktree_Asks(t *testing.T) {
	t.Parallel()
	pol := mustLoad(t, bashRule(goTestAllow, ActionAllow, "go", "test"))
	d := Decide(dReq(t, "go test ./internal/runs > /tmp/outside.txt"), pol)
	if d.Action != ActionAsk {
		t.Fatalf("Action = %s (rule %q floor %q reasons %q), want ask", d.Action, d.RuleID, d.FloorID, d.Reasons)
	}
}

func TestPolicy_Heredoc_StillNotAutoAllowed(t *testing.T) {
	t.Parallel()
	pol := mustLoad(t, bashRule(goTestAllow, ActionAllow, "go", "test"))
	d := Decide(dReq(t, "go test ./internal/runs <<EOF\nhello\nEOF"), pol)
	if d.Action != ActionAsk {
		t.Fatalf("Action = %s (rule %q floor %q reasons %q), want ask", d.Action, d.RuleID, d.FloorID, d.Reasons)
	}
}
