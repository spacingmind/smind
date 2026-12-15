package auth

import (
	"strings"
	"testing"
	"time"
)

func TestRoles_ParseAndValidate(t *testing.T) {
	t.Parallel()
	for _, r := range AllRoles {
		got, err := ParseRole(string(r))
		if err != nil || got != r {
			t.Fatalf("ParseRole(%q) = %q, %v; want %q, nil", r, got, err, r)
		}
	}
	if _, err := ParseRole("superuser"); err == nil {
		t.Fatal("ParseRole(superuser) succeeded, want error")
	}
	for _, good := range []string{"alice", "ci-bot", "ops_1", "a.b"} {
		if !ValidUsername(good) {
			t.Errorf("ValidUsername(%q) = false, want true", good)
		}
	}
	for _, bad := range []string{"", "Alice", "-bad", "has space", strings.Repeat("a", 65)} {
		if ValidUsername(bad) {
			t.Errorf("ValidUsername(%q) = true, want false", bad)
		}
	}
}

func TestUserDirectory_AuthAndServiceAccount(t *testing.T) {
	t.Parallel()
	pwHash, err := HashPassword("correct-horse-battery")
	if err != nil {
		t.Fatalf("HashPassword: %v", err)
	}
	opTok, opHash, err := GenerateUserToken(RoleOperator)
	if err != nil {
		t.Fatalf("GenerateUserToken(operator): %v", err)
	}
	if !strings.HasPrefix(opTok, UserTokenPrefix) {
		t.Fatalf("operator token = %q, want prefix %q", opTok, UserTokenPrefix)
	}
	saTok, saHash, err := GenerateUserToken(RoleServiceAccount)
	if err != nil {
		t.Fatalf("GenerateUserToken(service-account): %v", err)
	}
	if !strings.HasPrefix(saTok, ServiceAccountTokenPrefix) {
		t.Fatalf("service-account token = %q, want prefix %q", saTok, ServiceAccountTokenPrefix)
	}
	if err := ValidateTokenHash(saHash); err != nil {
		t.Fatalf("ValidateTokenHash: %v", err)
	}

	dir := NewUserDirectory(true, []User{
		{Name: "alice", Role: RoleAdmin, PasswordHash: pwHash},
		{Name: "bob", Role: RoleOperator, TokenHash: opHash},
		{Name: "ci-bot", Role: RoleServiceAccount, PasswordHash: pwHash, TokenHash: saHash},
		{Name: "disabled", Role: RoleReadOnly, PasswordHash: pwHash, Disabled: true},
	})

	p, ok := dir.AuthenticatePassword("alice", "correct-horse-battery")
	if !ok || p.Name != "alice" || p.Role != RoleAdmin || p.ActorString() != "user:alice" {
		t.Fatalf("AuthenticatePassword(alice) = %+v, %v", p, ok)
	}
	if _, ok := dir.AuthenticatePassword("alice", "wrong-password-123"); ok {
		t.Fatal("AuthenticatePassword accepted wrong password")
	}
	// Service accounts cannot log in with passwords even if a hash was present.
	if _, ok := dir.AuthenticatePassword("ci-bot", "correct-horse-battery"); ok {
		t.Fatal("AuthenticatePassword accepted service-account")
	}
	if _, ok := dir.AuthenticatePassword("disabled", "correct-horse-battery"); ok {
		t.Fatal("AuthenticatePassword accepted disabled user")
	}

	p, ok = dir.AuthenticateToken(opTok)
	if !ok || p.Name != "bob" || p.Role != RoleOperator {
		t.Fatalf("AuthenticateToken(opTok) = %+v, %v", p, ok)
	}
	p, ok = dir.AuthenticateToken(saTok)
	if !ok || p.Name != "ci-bot" || p.Role != RoleServiceAccount || p.ActorString() != "service:ci-bot" {
		t.Fatalf("AuthenticateToken(saTok) = %+v, %v", p, ok)
	}
	if _, ok := dir.AuthenticateToken("not-a-valid-token"); ok {
		t.Fatal("AuthenticateToken accepted unknown token")
	}

	// Disabled directory rejects everything.
	off := NewUserDirectory(false, []User{{Name: "alice", Role: RoleAdmin, PasswordHash: pwHash, TokenHash: opHash}})
	if _, ok := off.AuthenticatePassword("alice", "correct-horse-battery"); ok {
		t.Fatal("disabled directory authenticated password")
	}
	if _, ok := off.AuthenticateToken(opTok); ok {
		t.Fatal("disabled directory authenticated token")
	}
}

func TestSessionStore_IssueForLookup(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 15, 0, 0, 0, 0, time.UTC)
	ss := NewSessionStore(time.Hour, func() time.Time { return now })
	want := Principal{Name: "bob", Role: RoleOperator}
	tok, _ := ss.IssueFor(want)
	got, ok := ss.Lookup(tok)
	if !ok || got != want {
		t.Fatalf("Lookup = %+v, %v; want %+v, true", got, ok, want)
	}
	now = now.Add(2 * time.Hour)
	if _, ok := ss.Lookup(tok); ok {
		t.Fatal("expired session still valid")
	}
}
