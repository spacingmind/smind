package goal

import (
	"errors"
	"testing"
)

func TestGrant_Parse(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]Grant{
		"gmail":              {"gmail", ClassRead},
		" gmail = draft ":    {"gmail", ClassDraft},
		"slack=send_private": {"slack", ClassSendPrivate},
		"github=publish":     {"github", ClassPublish},
	} {
		g, err := ParseGrant(in)
		if err != nil || g != want {
			t.Errorf("ParseGrant(%q) = %+v, %v; want %+v", in, g, err, want)
		}
	}
	for _, in := range []string{"", "=read", "x=admin", "stripe=money", "docs=legal", "*=read"} {
		if _, err := ParseGrant(in); !errors.Is(err, ErrInvalid) {
			t.Errorf("ParseGrant(%q) = %v, want ErrInvalid", in, err)
		}
	}
	if s := (Grant{"gmail", ClassRead}).String(); s != "gmail" {
		t.Errorf("String() = %q", s)
	}
	if s := (Grant{"gmail", ClassDraft}).String(); s != "gmail=draft" {
		t.Errorf("String() = %q", s)
	}
}

func TestGrant_ForAndConnectionOf(t *testing.T) {
	t.Parallel()
	conns := []string{"gmail=draft", "github=publish"}
	if g, ok := GrantFor(conns, "github"); !ok || g.Class != ClassPublish {
		t.Errorf("GrantFor(github) = %+v, %v", g, ok)
	}
	if _, ok := GrantFor(conns, "slack"); ok {
		t.Error("GrantFor(slack) granted a connection the goal does not list")
	}
	if _, ok := GrantFor(conns, ""); ok {
		t.Error("GrantFor(\"\") granted a call with no connection")
	}
	for name, want := range map[string]string{
		"mcp__gmail__send_email": "gmail",
		"github.create_issue":    "github",
		"linear:get_issue":       "linear",
		"create_issue":           "",
		".x":                     "",
	} {
		if got := ConnectionOf(name); got != want {
			t.Errorf("ConnectionOf(%q) = %q, want %q", name, got, want)
		}
	}
}

func TestGrant_ValidateRefusesBadAndRepeatedGrants(t *testing.T) {
	t.Parallel()
	for _, conns := range [][]string{{"stripe=money"}, {"gmail=nope"}, {"gmail", "gmail=draft"}} {
		f := Fields{Title: "t", Connections: conns}.Normalize()
		if err := f.Validate(); !errors.Is(err, ErrInvalid) {
			t.Errorf("Validate(%v) = %v, want ErrInvalid", conns, err)
		}
	}
	f := Fields{Title: "t", Connections: []string{"gmail=send_private", "github"}}.Normalize()
	if err := f.Validate(); err != nil {
		t.Errorf("Validate(good grants) = %v", err)
	}
}
