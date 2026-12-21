package toolfilter

import "testing"

func TestToolVisibleAndServerVisible(t *testing.T) {
	t.Parallel()
	p := []string{"github__list_*", "docs", "*__search"}
	cases := []struct {
		server, tool string
		server_ok    bool
		tool_ok      bool
	}{
		{"github", "list_issues", true, true},
		{"github", "delete_repo", true, false},
		{"docs", "anything", true, true},
		{"jira", "search", true, true}, // *__search names every server
		{"jira", "create", true, false},
		{"smind", "task_list", true, false},
	}
	for _, c := range cases {
		if got := ServerVisible(p, c.server); got != c.server_ok {
			t.Errorf("ServerVisible(%s) = %v", c.server, got)
		}
		if got := ToolVisible(p, c.server, c.tool); got != c.tool_ok {
			t.Errorf("ToolVisible(%s,%s) = %v", c.server, c.tool, got)
		}
	}
	if !ServerVisible(nil, "x") || !ToolVisible(nil, "x", "y") {
		t.Error("unset must show everything")
	}
	if ServerVisible([]string{"github__*"}, "jira") {
		t.Error("a server no pattern names must be hidden")
	}
	// A plugin server's wire name has a Sep of its own (#1283).
	if !ServerVisible([]string{"acme__drive__read_*"}, "acme__drive") || !ServerVisible([]string{"acme__drive"}, "acme__drive") {
		t.Error("a pattern naming a plugin server (or one of its tools) must show that server")
	}
	if ServerVisible([]string{"acme__drive__read_*"}, "acme__mail") {
		t.Error("another server of the same plugin stays hidden")
	}
	// smind-code / code_run (#1695)
	if !ToolVisible([]string{"smind-code"}, "smind-code", "code_run") ||
		!ToolVisible([]string{"smind-code__code_run"}, "smind-code", "code_run") ||
		!ToolVisible([]string{"smind-*"}, "smind-code", "code_run") {
		t.Error("matching allowlist must show smind-code/code_run")
	}
	if ToolVisible([]string{"smind-fast"}, "smind-code", "code_run") ||
		ToolVisible([]string{"smind-code__other"}, "smind-code", "code_run") {
		t.Error("non-matching allowlist must hide smind-code/code_run")
	}
}

func TestValidate(t *testing.T) {
	t.Parallel()
	for _, ok := range [][]string{nil, {"github"}, {"github__list_*", "a-b.c:d", "s?rver__*"}} {
		if err := Validate(ok); err != nil {
			t.Errorf("Validate(%v) = %v", ok, err)
		}
	}
	for _, bad := range [][]string{{""}, {" x"}, {"a/b"}, {"a[b"}, {"a b"}, {"x\n"}} {
		if Validate(bad) == nil {
			t.Errorf("Validate(%q) must fail", bad)
		}
	}
	long := make([]string, MaxPatterns+1)
	for i := range long {
		long[i] = "a"
	}
	if Validate(long) == nil {
		t.Error("over-long list must fail")
	}
}
