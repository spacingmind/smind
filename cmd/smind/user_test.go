package main

import (
	"bytes"
	"strings"
	"testing"

	"github.com/spacingmind/smind/internal/auth"
	"github.com/spacingmind/smind/internal/config"
	"github.com/spacingmind/smind/internal/permpolicy"
)

func TestCLI_UserManagementAndRoleChecks(t *testing.T) {
	home := t.TempDir()
	t.Setenv("SMIND_HOME", home)
	t.Setenv(envToken, "")

	runCmd := func(stdin string, args ...string) (int, string, string) {
		var out, errBuf bytes.Buffer
		code := runUser(args, strings.NewReader(stdin), &out, &errBuf)
		return code, out.String(), errBuf.String()
	}

	// Add an admin, an operator, a read-only user, and a service-account.
	code, out, errOut := runCmd("", "add", "boss", "--role", "admin", "--token")
	if code != 0 || !strings.Contains(out, auth.UserTokenPrefix) {
		t.Fatalf("user add boss = %d, out=%q, err=%q", code, out, errOut)
	}
	bossTok := extractShownToken(t, out)

	code, out, errOut = runCmd("", "add", "op", "--role", "operator", "--token")
	if code != 0 {
		t.Fatalf("user add op = %d, err=%q", code, errOut)
	}
	opTok := extractShownToken(t, out)

	code, out, errOut = runCmd("", "add", "ci-bot", "--role", "service-account")
	if code != 0 || !strings.Contains(out, auth.ServiceAccountTokenPrefix) {
		t.Fatalf("user add ci-bot = %d, out=%q, err=%q", code, out, errOut)
	}
	saTok := extractShownToken(t, out)

	// Service-account refuses --password-stdin.
	if code, _, _ := runCmd("long-enough-password\n", "add", "bad-sa", "--role", "service-account", "--password-stdin"); code == 0 {
		t.Fatal("user add service-account --password-stdin succeeded, want error")
	}

	// List users (never prints hashes or tokens).
	code, out, errOut = runCmd("", "list")
	if code != 0 || !strings.Contains(out, "boss") || !strings.Contains(out, "ci-bot") {
		t.Fatalf("user list = %d, out=%q, err=%q", code, out, errOut)
	}
	if strings.Contains(out, bossTok) || strings.Contains(out, saTok) {
		t.Fatalf("user list leaked token in output: %q", out)
	}

	// While auth.enabled is false (default), checkCLIRole is a no-op even with SMIND_TOKEN set.
	t.Setenv(envToken, opTok)
	var errBuf bytes.Buffer
	if _, blocked := checkCLIRole([]string{"config", "set", "plugins.enabled", "true"}, &errBuf); blocked {
		t.Fatalf("roles off: checkCLIRole blocked operator: %q", errBuf.String())
	}

	// Enable auth.enabled = true.
	if err := config.Set("auth.enabled", "true"); err != nil {
		t.Fatalf("config.Set(auth.enabled): %v", err)
	}

	// Operator and service-account are blocked from local admin CLI commands.
	for name, tok := range map[string]string{"operator": opTok, "service-account": saTok} {
		t.Setenv(envToken, tok)
		for _, args := range [][]string{
			{"config", "set", "plugins.enabled", "true"},
			{"set-password"},
			{"user", "add", "x", "--role", "admin"},
		} {
			errBuf.Reset()
			code, blocked := checkCLIRole(args, &errBuf)
			if !blocked || code != 1 || !strings.Contains(errBuf.String(), "requires admin") {
				t.Fatalf("%s %v: blocked=%v code=%d err=%q, want blocked admin refusal", name, args, blocked, code, errBuf.String())
			}
		}
		// Read-only local commands (config get, user list) are still allowed.
		errBuf.Reset()
		if _, blocked := checkCLIRole([]string{"config", "get"}, &errBuf); blocked {
			t.Fatalf("%s config get was blocked: %q", name, errBuf.String())
		}
	}

	// Admin token is allowed to run local admin commands.
	t.Setenv(envToken, bossTok)
	errBuf.Reset()
	if _, blocked := checkCLIRole([]string{"config", "set", "plugins.enabled", "true"}, &errBuf); blocked {
		t.Fatalf("admin config set was blocked: %q", errBuf.String())
	}

	// Set-role and remove work cleanly.
	t.Setenv(envToken, "")
	if code, _, errOut := runCmd("", "set-role", "op", "read-only"); code != 0 {
		t.Fatalf("user set-role = %d, err=%q", code, errOut)
	}
	if code, _, errOut := runCmd("", "remove", "op"); code != 0 {
		t.Fatalf("user remove = %d, err=%q", code, errOut)
	}

	// Verify permpolicy treats `smind user` as human-only (agents cannot run it).
	if !permpolicy.HumanOnlyCLI([]string{"user", "add", "x", "--role", "admin"}) {
		t.Fatal("permpolicy.HumanOnlyCLI(user add) = false, want true")
	}
}

func extractShownToken(t *testing.T, out string) string {
	t.Helper()
	for _, line := range strings.Split(out, "\n") {
		if tok, ok := strings.CutPrefix(line, "token (shown once): "); ok {
			return strings.TrimSpace(tok)
		}
	}
	t.Fatalf("token not found in output:\n%s", out)
	return ""
}
