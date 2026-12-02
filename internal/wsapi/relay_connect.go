package wsapi

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/spacingmind/smind/internal/relay/connecturi"
)

// RelayConnectFunc saves one pasted relay:// URL after the local-human gate.
// The view must not carry the secret.
type RelayConnectFunc func(raw string) (RelayConnectView, error)

// RelayConnectView is what the desktop paste preview confirms. No secret.
type RelayConnectView struct {
	RelayAddress string `json:"relayAddress"`
	HostID       string `json:"hostId"`
	Method       string `json:"method"`
	Fingerprint  string `json:"fingerprint"`
	Trust        string `json:"trust"`
}

// RelayHostURLFunc enrolls a relay host and returns the URLs to copy.
// The host does not type the address, the port, or the query param.
type RelayHostURLFunc func(id, method string) (RelayHostURLView, error)

// RelayHostURLView is the created link. The URLs contain the secret because
// that is the text to copy. Callers must not log this value.
type RelayHostURLView struct {
	Method         string `json:"method"`
	URL            string `json:"url"`
	GRPCURL        string `json:"grpcUrl"`
	SocketURL      string `json:"socketUrl"`
	GRPCSentence   string `json:"grpcSentence"`
	SocketSentence string `json:"socketSentence"`
}

// SetRelayConnect registers relay.client.connect. It is human-only and local.
func (a *API) SetRelayConnect(fn RelayConnectFunc) {
	a.hs["relay.client.connect"] = func(_ context.Context, rc *requestContext, raw json.RawMessage) (any, error) {
		if rc == nil || rc.runScoped || !rc.local || !rc.atMachine() {
			return nil, forbidden("relay.client.connect needs a direct local human connection")
		}
		var p struct {
			URL string `json:"url"`
		}
		if err := json.Unmarshal(raw, &p); err != nil || strings.TrimSpace(p.URL) == "" {
			return nil, errors.New("relay.client.connect: invalid params")
		}
		if fn == nil {
			return nil, errors.New("relay.client.connect: unavailable")
		}
		view, err := fn(p.URL)
		if err != nil {
			return nil, errors.New("relay.client.connect: " + safeLinkErr(err, p.URL))
		}
		return view, nil
	}
}

// SetRelayHostURL registers relay.host.url. It is human-only and local.
// Generating a WebSocket URL does not build a mobile app.
func (a *API) SetRelayHostURL(fn RelayHostURLFunc) {
	a.hs["relay.host.url"] = func(_ context.Context, rc *requestContext, raw json.RawMessage) (any, error) {
		if rc == nil || rc.runScoped || !rc.local || !rc.atMachine() {
			return nil, forbidden("relay.host.url needs a direct local human connection")
		}
		var p struct {
			ID     string `json:"id"`
			Method string `json:"method"`
		}
		if len(raw) > 0 && string(raw) != "null" {
			if err := json.Unmarshal(raw, &p); err != nil {
				return nil, errors.New("relay.host.url: invalid params")
			}
		}
		if fn == nil {
			return nil, errors.New("relay.host.url: unavailable")
		}
		view, err := fn(p.ID, p.Method)
		if err != nil {
			return nil, errors.New("relay.host.url: " + safeLinkErr(err, ""))
		}
		return view, nil
	}
}

// safeLinkErr is a fixed sentence when the error would echo the URL or secret.
func safeLinkErr(err error, raw string) string {
	msg := err.Error()
	if raw != "" && strings.Contains(msg, raw) {
		return "that relay link could not be used; nothing was saved"
	}
	if link, perr := connecturi.Parse(raw); perr == nil && link.SecretHex != "" && strings.Contains(strings.ToLower(msg), link.SecretHex) {
		return "that relay link could not be used; nothing was saved"
	}
	if strings.Contains(strings.ToLower(msg), "secret=") {
		return "that relay link could not be used; nothing was saved"
	}
	return msg
}
