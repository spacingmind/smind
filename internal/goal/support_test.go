package goal

import (
	"errors"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestSupportDraft_Validate(t *testing.T) {
	ok := []NewDraft{
		{Channel: DraftIssueReply, Target: "spacingmind/smind#12", Subject: "How do I log in?", Body: "See the sign-in guide."},
		{Channel: DraftDiscussionReply, Target: "acme/site.web#7", Subject: "Q", Body: "A"},
		{Channel: DraftDocsPage, Target: "docs/faq/login.md", Subject: "Logging in", Body: "# Logging in"},
	}
	for _, d := range ok {
		if err := d.Normalize().Validate(); err != nil {
			t.Errorf("%+v: %v", d, err)
		}
	}
	bad := []NewDraft{
		{Channel: "email", Target: "a@b.c", Subject: "s", Body: "b"},
		{Channel: "slack", Target: "#general", Subject: "s", Body: "b"},
		{Channel: DraftIssueReply, Target: "smind#12", Subject: "s", Body: "b"},
		{Channel: DraftIssueReply, Target: "a/b#0", Subject: "s", Body: "b"},
		{Channel: DraftIssueReply, Target: "a/b#1", Subject: "", Body: "b"},
		{Channel: DraftIssueReply, Target: "a/b#1", Subject: "s", Body: ""},
		{Channel: DraftIssueReply, Target: "a/b#1", Subject: "s", Body: strings.Repeat("x", DraftBodyMaxBytes+1)},
		{Channel: DraftDocsPage, Target: "README.md", Subject: "s", Body: "b"},
		{Channel: DraftDocsPage, Target: "docs/../etc/x.md", Subject: "s", Body: "b"},
		{Channel: DraftDocsPage, Target: "docs/faq.txt", Subject: "s", Body: "b"},
	}
	for _, d := range bad {
		if err := d.Normalize().Validate(); !errors.Is(err, ErrInvalid) {
			t.Errorf("%+v: want ErrInvalid, got %v", d, err)
		}
	}
}

func TestSupportDraft_QuestionFitsTheLimit(t *testing.T) {
	d := NewDraft{Channel: DraftIssueReply, Target: "a/b#3", Subject: strings.Repeat("é", 200), Body: "hi"}
	q := d.Question()
	if len(q) > QuestionMaxBytes || !utf8.ValidString(q) || !strings.HasPrefix(q, "Approve a drafted reply on a/b#3") {
		t.Fatalf("question = %q (%d bytes)", q, len(q))
	}
	p := NewDraft{Channel: DraftDocsPage, Target: "docs/faq.md", Subject: "FAQ", Body: "x"}.Question()
	if !strings.Contains(p, "docs page docs/faq.md") || !strings.HasSuffix(p, "FAQ") {
		t.Fatalf("docs question = %q", p)
	}
}
