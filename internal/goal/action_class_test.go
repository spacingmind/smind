package goal

import "testing"

// TestActionClass_UnknownDefaultsHighest: a tool the built-in default cannot
// place resolves to the highest class, never to a harmless one.
func TestActionClass_UnknownDefaultsHighest(t *testing.T) {
	t.Parallel()
	highest := ActionClasses[len(ActionClasses)-1]
	if highest != ClassLegal {
		t.Fatalf("highest class = %q, want legal", highest)
	}
	for _, name := range []string{"", "mcp__acme__frobnicate", "mcp__acme__do_thing", "browser_navigate", "mcp__x__delete_file", "zap"} {
		if got := DefaultActionClass(name); got != highest {
			t.Errorf("DefaultActionClass(%q) = %q, want %q", name, got, highest)
		}
	}
}

func TestActionClass_ByVerb(t *testing.T) {
	t.Parallel()
	for name, want := range map[string]ActionClass{
		"mcp__github__get_issue":            ClassRead,
		"mcp__github__list_issues":          ClassRead,
		"mcp__gmail__search_threads":        ClassRead,
		"mcp__stripe__list_payments":        ClassRead,
		"mcp__gmail__create_draft":          ClassDraft,
		"mcp__gmail__draft_email":           ClassDraft,
		"mcp__gmail__send_email":            ClassSendPrivate,
		"mcp__slack__send_message":          ClassSendPrivate,
		"mcp__slack__slack_post_message":    ClassPublish,
		"mcp__slack__send_channel_message":  ClassPublish,
		"mcp__github__create_issue":         ClassPublish,
		"mcp__github__add_issue_comment":    ClassPublish,
		"mcp__github__merge_pull_request":   ClassPublish,
		"github.createPullRequestReview":    ClassPublish,
		"mcp__stripe__create_payment":       ClassMoney,
		"mcp__stripe__create_refund":        ClassMoney,
		"mcp__shop__checkout":               ClassMoney,
		"mcp__bank__transfer":               ClassMoney,
		"mcp__docusign__sign_envelope":      ClassLegal,
		"mcp__terms__accept_terms":          ClassLegal,
		"mcp__linear__get_issue":            ClassRead,
		"mcp__notion__updatePage":           ClassLegal,
		"mcp__calendar__send_invite_reply":  ClassSendPrivate,
		"mcp__github__update_pull_request":  ClassPublish,
		"mcp__shop__create_order":           ClassMoney,
		"mcp__gmail__forward_email":         ClassSendPrivate,
		"mcp__x__publish_post":              ClassPublish,
		"mcp__github__search_pull_requests": ClassRead,
	} {
		if got := DefaultActionClass(name); got != want {
			t.Errorf("DefaultActionClass(%q) = %q, want %q", name, got, want)
		}
	}
}

func TestActionClass_ParseAndOrder(t *testing.T) {
	t.Parallel()
	for _, c := range ActionClasses {
		if got, err := ParseActionClass(string(c)); err != nil || got != c {
			t.Errorf("ParseActionClass(%q) = %q, %v", c, got, err)
		}
	}
	if _, err := ParseActionClass("admin"); err == nil {
		t.Error("ParseActionClass(admin) accepted an unknown class")
	}
	if !ClassMoney.Above(ClassPublish) || ClassRead.Above(ClassDraft) {
		t.Error("class order is wrong")
	}
	for _, c := range ActionClasses {
		if got, want := c.RefusedForAgents(), c == ClassMoney || c == ClassLegal; got != want {
			t.Errorf("%q.RefusedForAgents() = %v, want %v", c, got, want)
		}
	}
	if s, tool := SplitMCPTool("mcp__github__get_issue"); s != "github" || tool != "get_issue" {
		t.Errorf("SplitMCPTool = %q, %q", s, tool)
	}
	if s, tool := SplitMCPTool("github.get_issue"); s != "" || tool != "github.get_issue" {
		t.Errorf("SplitMCPTool(dotted) = %q, %q", s, tool)
	}
}
