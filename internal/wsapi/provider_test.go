package wsapi

import (
	"encoding/json"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/spacingmind/smind/internal/accounts"
	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/workspace"
)

// callProviderTest sends a provider.test request for provider and decodes
// its providerTestResult, failing the test on a wire-level error.
func callProviderTest(t *testing.T, ws *websocket.Conn, id, provider string) providerTestResult {
	t.Helper()
	sendRequest(t, ws, id, "provider.test", map[string]string{"provider": provider})
	resp := readEnvelopeFor(t, ws, id, 5*time.Second)
	if resp.Error != nil {
		t.Fatalf("provider.test error = %v", resp.Error.Message)
	}
	var result providerTestResult
	if err := json.Unmarshal(resp.Result, &result); err != nil {
		t.Fatalf("decode provider.test result: %v", err)
	}
	return result
}

// TestServer_ProviderTest_CredentialMissing proves an account-credential
// provider (here "anthropic") with no stored account at all comes back
// not-ok with a detail explaining why -- the "credential missing" case a
// freshly-installed daemon hits for every provider before anyone connects
// an account.
func TestServer_ProviderTest_CredentialMissing(t *testing.T) {
	t.Parallel()
	wm, db := newTestWorkspaceManager(t)
	runner := newTestRunner(wm)
	srv := newTestWSServer(t, wm, runner, db, "tok")
	ws := dialWS(t, srv, "tok")

	result := callProviderTest(t, ws, "1", "anthropic")
	if result.OK {
		t.Fatalf("provider.test ok = true, want false (no account configured): detail = %q", result.Detail)
	}
	if result.Detail == "" {
		t.Fatalf("provider.test detail is empty, want an explanation")
	}
}

// TestServer_ProviderTest_CredentialPresent proves an account-credential
// provider with a stored, unexpired OAuth account comes back ok.
func TestServer_ProviderTest_CredentialPresent(t *testing.T) {
	t.Parallel()
	s, err := store.Open(filepath.Join(t.TempDir(), "smind.db"))
	if err != nil {
		t.Fatalf("store.Open() error = %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })
	wm := workspace.New(s)
	registry := accounts.New(s)
	if _, err := registry.AddAPIKey("anthropic", "work", "sk-ant-test"); err != nil {
		t.Fatalf("AddAPIKey() error = %v", err)
	}
	runner := newTestRunner(wm)
	srv := newTestWSServerWithAccounts(t, wm, registry, runner, s, "tok")
	ws := dialWS(t, srv, "tok")

	result := callProviderTest(t, ws, "1", "anthropic")
	if !result.OK {
		t.Fatalf("provider.test ok = false, want true: detail = %q", result.Detail)
	}
	if result.Detail == "" {
		t.Fatalf("provider.test detail is empty, want a description of which account it used")
	}
}

// TestTestProviderCLI_MissingDetailNamesPathSource proves the not-found
// detail stays as-is without SMIND_PATH_SOURCE and, with it (set by the
// desktop app when it starts the daemon), names the source and the effective
// PATH.
func TestTestProviderCLI_MissingDetailNamesPathSource(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	t.Setenv("SMIND_PATH_SOURCE", "")

	plain := testProviderCLI([]string{"smind-no-such-cli"})
	if plain.OK {
		t.Fatalf("ok = true for a missing binary: %q", plain.Detail)
	}
	if !strings.HasPrefix(plain.Detail, `"smind-no-such-cli" not found on PATH: `) || strings.Contains(plain.Detail, "daemon started by") {
		t.Fatalf("detail without SMIND_PATH_SOURCE = %q, want the plain not-found message", plain.Detail)
	}

	t.Setenv("SMIND_PATH_SOURCE", "desktop app, PATH from login shell")
	withSrc := testProviderCLI([]string{"smind-no-such-cli"})
	want := " (daemon started by the desktop app, PATH from login shell: " + dir + ")"
	if withSrc.OK || !strings.HasSuffix(withSrc.Detail, want) {
		t.Fatalf("detail = %q (ok=%v), want suffix %q", withSrc.Detail, withSrc.OK, want)
	}
}

// TestProviderList_CooldownUntil: provider.list reports cooldownUntil
// (RFC 3339 UTC) only for a provider on cooldown and leaves every other
// field unchanged (ADR-0041 F1).
func TestProviderList_CooldownUntil(t *testing.T) {
	t.Parallel()
	wm, db := newTestWorkspaceManager(t)
	runner := newTestRunner(wm)
	srv := newTestWSServer(t, wm, runner, db, "tok")
	ws := dialWS(t, srv, "tok")

	list := func(id string) (providerListResult, map[string]json.RawMessage) {
		sendRequest(t, ws, id, "provider.list", nil)
		resp := readEnvelopeFor(t, ws, id, 5*time.Second)
		if resp.Error != nil {
			t.Fatalf("provider.list error = %v", resp.Error.Message)
		}
		var typed providerListResult
		if err := json.Unmarshal(resp.Result, &typed); err != nil {
			t.Fatal(err)
		}
		var raw struct {
			Providers []map[string]json.RawMessage `json:"providers"`
		}
		if err := json.Unmarshal(resp.Result, &raw); err != nil {
			t.Fatal(err)
		}
		byID := map[string]json.RawMessage{}
		for _, p := range raw.Providers {
			var id string
			_ = json.Unmarshal(p["id"], &id)
			if c, ok := p["cooldownUntil"]; ok {
				byID[id] = c
			}
		}
		return typed, byID
	}

	before, cooling := list("1")
	if len(cooling) != 0 {
		t.Fatalf("cooldownUntil present with no cooldown: %v", cooling)
	}

	until := time.Now().Add(time.Hour).UTC().Truncate(time.Second)
	if err := db.SetProviderCooldown("glm", until, "r", time.Now()); err != nil {
		t.Fatal(err)
	}
	after, cooling := list("2")
	if len(cooling) != 1 {
		t.Fatalf("cooldownUntil on %v, want only glm", cooling)
	}
	var got string
	_ = json.Unmarshal(cooling["glm"], &got)
	if got != until.Format(time.RFC3339) || !strings.HasSuffix(got, "Z") {
		t.Fatalf("glm cooldownUntil = %q, want %q (UTC)", got, until.Format(time.RFC3339))
	}
	for i := range after.Providers {
		a, b := after.Providers[i], before.Providers[i]
		a.CooldownUntil = ""
		a.Gate = nil // the cooldown also gates the row (internal/gate), additive
		if !reflect.DeepEqual(a, b) {
			t.Fatalf("provider %s changed besides cooldownUntil:\n%+v\n%+v", a.ID, a, b)
		}
	}
}
