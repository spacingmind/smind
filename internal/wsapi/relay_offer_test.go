package wsapi

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/spacingmind/smind/internal/fleet/wire"
	"github.com/spacingmind/smind/internal/permpolicy"
	"github.com/spacingmind/smind/internal/relay/pairing"
)

func realOfferURL(base string, desktop bool) (string, error) {
	return pairing.CreateURL(pairing.Connection{DaemonID: "daemon-test", PublicKey: bytes.Repeat([]byte{0x11}, 32),
		RelayAddress: "relay.example.test:7400", SecretHex: strings.Repeat("ab", 32), WorkspaceID: "host-test"}, base, desktop)
}

func Test_relay_offer_create_direct_loopback(t *testing.T) {
	e := newProcEnv(t)
	admin := newFakeAdmin()
	var calls atomic.Int32
	e.api.SetRelayOffer(func(base string, desktop bool) (string, error) { calls.Add(1); return realOfferURL(base, desktop) }, admin)
	srv := httptest.NewServer(e.api.Handler)
	t.Cleanup(srv.Close)
	for _, params := range []any{nil, map[string]any{"web": true}, map[string]any{"webUrl": "http://localhost:5173/self/"}} {
		ws, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(srv.URL, "http")+"/ws?token=tok", nil)
		if err != nil {
			t.Fatal(err)
		}
		sendRequest(t, ws, "offer", "relay.offer.create", params)
		env := readEnvelopeFor(t, ws, "offer", 5*time.Second)
		ws.Close()
		if env.Error != nil {
			t.Fatalf("direct refused: %+v", env.Error)
		}
		var keys map[string]json.RawMessage
		if err := json.Unmarshal(env.Result, &keys); err != nil {
			t.Fatal(err)
		}
		if len(keys) != 4 {
			t.Fatal("response must have exactly four fields")
		}
		var got relayOfferResult
		if err := json.Unmarshal(env.Result, &got); err != nil {
			t.Fatal(err)
		}
		if _, err := time.Parse(time.RFC3339, got.ExpiresAt); err != nil {
			t.Fatal(err)
		}
		if got.Remaining != 1 || got.Warning != pairing.LinkWarning {
			t.Fatal("wrong window/warning")
		}
		parsed, err := pairing.ParseURL(got.URL)
		if err != nil || parsed.WorkspaceID != "host-test" || parsed.Relay != "https://relay.example.test:7401" {
			t.Fatal("wrong offer")
		}
	}
	if calls.Load() != 3 || admin.winArgs != [2]int64{0, 0} {
		t.Fatal("creator/window calls differ")
	}
}

func Test_relay_offer_create_refuses_origins(t *testing.T) {
	e := newProcEnv(t)
	admin := newFakeAdmin()
	var calls atomic.Int32
	e.api.SetRelayOffer(func(base string, desktop bool) (string, error) { calls.Add(1); return realOfferURL(base, desktop) }, admin)
	for name, rc := range map[string]*requestContext{
		"run":          {local: true, strictLocal: true, channel: ChannelLoopback, runScoped: true},
		"relay":        {local: false, strictLocal: true, channel: ChannelLoopback},
		"non-loopback": {local: true, channel: ChannelTLS},
		"forwarded":    {local: true, channel: ChannelLoopback},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := e.api.hs["relay.offer.create"](context.Background(), rc, json.RawMessage(`{"web":true}`))
			var rpc *rpcCodeError
			if !errors.As(err, &rpc) || rpc.RPCCode() != "forbidden" {
				t.Fatalf("want forbidden, got %v", err)
			}
			if calls.Load() != 0 || len(admin.callList()) != 0 {
				t.Fatal("refusal read secrets/opened window")
			}
		})
	}
	srv := httptest.NewServer(e.api.Handler)
	t.Cleanup(srv.Close)
	for name, h := range map[string]http.Header{
		"forwarded-for": {"X-Forwarded-For": {"203.0.113.9"}, "X-Forwarded-Proto": {"https"}},
		"forwarded":     {"Forwarded": {"for=203.0.113.9;proto=https"}},
		"real-ip":       {"X-Real-Ip": {"203.0.113.9"}},
		"external-host": {"Host": {"smind.example.com"}},
	} {
		t.Run("boundary/"+name, func(t *testing.T) {
			ws, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(srv.URL, "http")+"/ws?token=tok", h)
			if err != nil {
				t.Fatal(err)
			}
			defer ws.Close()
			sendRequest(t, ws, "offer", "relay.offer.create", map[string]any{"web": true})
			if env := readEnvelopeFor(t, ws, "offer", 5*time.Second); env.Error == nil {
				t.Fatal("proxy accepted")
			}
			if calls.Load() != 0 || len(admin.callList()) != 0 {
				t.Fatal("proxy read secrets/opened window")
			}
		})
	}
}

func Test_relay_offer_create_closed_surfaces(t *testing.T) {
	const method = "relay.offer.create"
	if slices.Contains(RunScopedMethods, method) || runScopedSet[method] {
		t.Fatal("MCP/run catalog admits offer")
	}
	if !slices.Contains(permpolicy.HumanOnlyRPCs, method) {
		t.Fatal("missing human policy floor")
	}
	if !pluginNever(method) || pluginMethodCap[method] != "" {
		t.Fatal("plugin catalog admits offer")
	}
	if slices.Contains(wire.ReadMethods, method) || slices.Contains(wire.WriteMethods, method) {
		t.Fatal("fleet wire admits offer")
	}
	for kind, ms := range fleetHostAllowed {
		if slices.Contains(ms, method) {
			t.Fatalf("fleet %s admits offer", kind)
		}
	}
	for _, c := range []*conn{{runScoped: true}, {host: &hostPrincipal{kind: "pairing"}}, {host: &hostPrincipal{kind: "pending"}}, {host: &hostPrincipal{kind: "approved"}}} {
		var ce *rpcCodeError
		if err := c.gate(method); !errors.As(err, &ce) || ce.code != codeForbidden {
			t.Fatalf("closed dispatcher accepted offer: %v", err)
		}
	}
	e := newProcEnv(t, procPlugin{id: "evil", caps: allCaps, mode: "report"})
	admin := newFakeAdmin()
	var calls atomic.Int32
	e.api.SetRelayOffer(func(base string, desktop bool) (string, error) { calls.Add(1); return realOfferURL(base, desktop) }, admin)
	if res, err := e.hostCall(t, "evil", method, map[string]any{"web": true}); err == nil || res != nil {
		t.Fatal("plugin reached offer")
	}
	if calls.Load() != 0 || len(admin.callList()) != 0 {
		t.Fatal("closed caller caused side effects")
	}
}

func Test_relay_offer_create_does_not_log_offer(t *testing.T) {
	e := newProcEnv(t)
	e.api.SetRelayOffer(realOfferURL, newFakeAdmin())
	var captured bytes.Buffer
	old := log.Writer()
	log.SetOutput(&captured)
	defer log.SetOutput(old)
	srv := httptest.NewServer(e.api.Handler)
	defer srv.Close()
	ws, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(srv.URL, "http")+"/ws?token=tok", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer ws.Close()
	sendRequest(t, ws, "offer", "relay.offer.create", map[string]any{"web": true})
	env := readEnvelopeFor(t, ws, "offer", 5*time.Second)
	if env.Error != nil {
		t.Fatalf("offer failed: %+v", env.Error)
	}
	var got relayOfferResult
	if err := json.Unmarshal(env.Result, &got); err != nil {
		t.Fatal(err)
	}
	_, fragment, _ := strings.Cut(got.URL, "#")
	for _, s := range []string{got.URL, fragment, "#offer=", strings.Repeat("ab", 32), base64.RawURLEncoding.EncodeToString(bytes.Repeat([]byte{0xab}, 32))} {
		if strings.Contains(captured.String(), s) {
			t.Fatal("offer leaked into daemon logs")
		}
	}
}

type failingOfferAdmin struct{ *fakeDeviceAdmin }

func (*failingOfferAdmin) OpenPairingWindow(time.Duration, int) error {
	return errors.New("SECRET-CONFIG")
}

func TestRelayOfferFixedFailures(t *testing.T) {
	e := newProcEnv(t)
	admin := newFakeAdmin()
	calls := 0
	e.api.SetRelayOffer(func(base string, desktop bool) (string, error) { calls++; return realOfferURL(base, desktop) }, admin)
	for _, raw := range []string{`{"web":false}`, `{"webUrl":"https://user:SECRET@example.test"}`, `{"webUrl":"https://example.test#SECRET"}`, `{"webUrl":""}`, `{"web":123}`, `{SECRET`} {
		_, err := e.api.hs["relay.offer.create"](context.Background(), localRC(), json.RawMessage(raw))
		if err == nil || strings.Contains(err.Error(), "SECRET") {
			t.Fatal("unsafe error")
		}
	}
	if calls != 0 || len(admin.callList()) != 0 {
		t.Fatal("invalid params had effects")
	}
	e.api.SetRelayOffer(func(string, bool) (string, error) { return "", errors.New("SECRET-CONFIG") }, admin)
	_, err := e.api.hs["relay.offer.create"](context.Background(), localRC(), nil)
	if err == nil || strings.Contains(err.Error(), "SECRET") || len(admin.callList()) != 0 {
		t.Fatal("creator failure leaked/opened window")
	}
	e.api.SetRelayOffer(realOfferURL, &failingOfferAdmin{admin})
	result, err := e.api.hs["relay.offer.create"](context.Background(), localRC(), nil)
	if result != nil || err == nil || strings.Contains(err.Error(), "SECRET") {
		t.Fatal("window failure leaked offer/config")
	}
}

func Test_relay_offer_create_desktop(t *testing.T) {
	e := newProcEnv(t)
	admin := newFakeAdmin()
	calls := 0
	e.api.SetRelayOffer(func(base string, desktop bool) (string, error) {
		calls++
		return pairing.CreateURL(pairing.Connection{DaemonID: "daemon", PublicKey: bytes.Repeat([]byte{1}, 32), RelayAddress: "relay.spacingmind.com:443", SecretHex: strings.Repeat("ab", 32)}, base, desktop)
	}, admin)
	result, err := e.api.hs["relay.offer.create"](context.Background(), localRC(), json.RawMessage(`{"desktop":true}`))
	if err != nil {
		t.Fatal(err)
	}
	got, err := pairing.ParseURL(result.(relayOfferResult).URL)
	if err != nil || got.NativeAddress != "relay.spacingmind.com:443" || got.Method != "grpc" {
		t.Fatal("desktop transport missing")
	}
	for _, raw := range []string{`{"desktop":true,"web":true}`, `{"desktop":true,"webUrl":"https://example.com"}`} {
		if _, err := e.api.hs["relay.offer.create"](context.Background(), localRC(), json.RawMessage(raw)); err == nil {
			t.Fatal("mixed target accepted")
		}
	}
	for _, rc := range []*requestContext{{local: true, strictLocal: true, channel: ChannelLoopback, runScoped: true}, {local: true, channel: ChannelTLS}, {local: false, channel: ChannelE2EE}} {
		if _, err := e.api.hs["relay.offer.create"](context.Background(), rc, json.RawMessage(`{"desktop":true}`)); err == nil {
			t.Fatal("desktop offer escaped human gate")
		}
	}
	if calls != 1 {
		t.Fatal("invalid request read credentials")
	}
}
