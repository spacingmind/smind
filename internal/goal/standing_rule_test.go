package goal

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func TestStandingRule_MoneyRejected(t *testing.T) {
	for _, c := range []ActionClass{ClassMoney, ClassLegal, ClassRead, "nope"} {
		r := NewStandingRule{Connection: "gmail", Class: c, DailyCap: 5}
		if err := r.Validate(); !errors.Is(err, ErrInvalid) {
			t.Errorf("class %q: err = %v, want ErrInvalid", c, err)
		}
	}
	for _, c := range []ActionClass{ClassDraft, ClassSendPrivate, ClassPublish} {
		r := NewStandingRule{Connection: "gmail", Class: c, DailyCap: 5}
		if err := r.Validate(); err != nil {
			t.Errorf("class %q: %v", c, err)
		}
	}
}

func TestStandingRule_Validate(t *testing.T) {
	r := NewStandingRule{Connection: " gmail ", Class: ClassSendPrivate, DailyCap: 3}
	if err := r.Validate(); err != nil {
		t.Fatal(err)
	}
	if r.Connection != "gmail" || r.CancelWindow() != DefaultCancelWindow || DefaultCancelWindow != 10*time.Minute {
		t.Fatalf("defaults: %+v", r)
	}
	bad := []NewStandingRule{
		{Connection: "", Class: ClassDraft, DailyCap: 1},
		{Connection: "gm*", Class: ClassDraft, DailyCap: 1},
		{Connection: "gmail=publish", Class: ClassDraft, DailyCap: 1},
		{Connection: "gmail", Class: ClassDraft, DailyCap: 0},
		{Connection: "gmail", Class: ClassDraft, DailyCap: MaxDailyCap + 1},
		{Connection: "gmail", Class: ClassDraft, DailyCap: 1, CancelWindowSeconds: -1},
		{Connection: "gmail", Class: ClassDraft, DailyCap: 1, CancelWindowSeconds: 86401},
	}
	for i, b := range bad {
		if err := b.Validate(); !errors.Is(err, ErrInvalid) {
			t.Errorf("case %d %+v: err = %v", i, b, err)
		}
	}
}

func TestStandingRule_CancelWindowDecision(t *testing.T) {
	opts := DecisionCancelWindow.Options()
	if len(opts) != 2 || opts[0].ID != "cancel" || opts[1].ID != "let_run" {
		t.Fatalf("options = %+v", opts)
	}
	q := CancelWindowQuestion(strings.Repeat("é", 400), "mcp__gmail__send_email", ClassSendPrivate, time.Date(2026, 12, 17, 9, 30, 0, 0, time.UTC))
	if len(q) > QuestionMaxBytes || !strings.HasPrefix(q, "A standing rule of") {
		t.Fatalf("question %d bytes: %q", len(q), q)
	}
	short := CancelWindowQuestion("Inbox zero", "mcp__gmail__send_email", ClassSendPrivate, time.Date(2026, 12, 17, 9, 30, 0, 0, time.UTC))
	if !strings.Contains(short, "09:30 UTC") || !strings.Contains(short, "send_private") {
		t.Fatalf("question %q", short)
	}
}
