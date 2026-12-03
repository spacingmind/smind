package wsapi

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/spacingmind/smind/internal/relay/pairing"
)

// RelayOfferCreator reads the configured relay and persistent daemon identity.
// It is called only after the direct-local-human gate and URL validation.
type RelayOfferCreator func(base string, desktop bool) (string, error)

type relayOfferResult struct {
	URL       string `json:"url"`
	ExpiresAt string `json:"expires_at"`
	Remaining int    `json:"remaining"`
	Warning   string `json:"warning"`
}

// SetRelayOffer registers the local Settings browser/desktop pairing method before serving.
// The returned admission URL is sensitive and must never be logged or published.
func (a *API) SetRelayOffer(create RelayOfferCreator, admin RelayDeviceAdmin) {
	a.hs["relay.offer.create"] = func(_ context.Context, rc *requestContext, raw json.RawMessage) (any, error) {
		if rc == nil || rc.runScoped || !rc.local || !rc.atMachine() {
			return nil, forbidden("relay.offer.create needs a direct local human connection")
		}
		var p struct {
			Desktop bool    `json:"desktop"`
			Web     *bool   `json:"web"`
			WebURL  *string `json:"webUrl"`
		}
		if len(raw) > 0 && string(raw) != "null" {
			if err := json.Unmarshal(raw, &p); err != nil {
				return nil, errors.New("relay.offer.create: invalid params")
			}
		}
		if p.Desktop && ((p.Web != nil && *p.Web) || p.WebURL != nil) {
			return nil, errors.New("relay.offer.create: conflicting pairing targets")
		}
		if !p.Desktop && p.Web != nil && !*p.Web {
			return nil, errors.New("relay.offer.create: web must be true")
		}
		base := pairing.DefaultWebURL
		if p.WebURL != nil {
			base = *p.WebURL
		}
		if err := pairing.ValidateWebURL(base); err != nil {
			return nil, errors.New("relay.offer.create: invalid browser URL")
		}
		if create == nil || admin == nil {
			return nil, errors.New("relay.offer.create: pairing unavailable")
		}
		if p.Desktop {
			base = ""
		}
		url, err := create(base, p.Desktop)
		if err != nil {
			return nil, errors.New("relay.offer.create: could not create offer")
		}
		if err := admin.OpenPairingWindow(0, 0); err != nil {
			return nil, errors.New("relay.offer.create: could not open approval window")
		}
		w, ok := admin.PairingWindow()
		if !ok {
			return nil, errors.New("relay.offer.create: approval window unavailable")
		}
		return relayOfferResult{URL: url, ExpiresAt: w.ExpiresAt.UTC().Format(time.RFC3339), Remaining: w.Remaining, Warning: pairing.LinkWarning}, nil
	}
}
