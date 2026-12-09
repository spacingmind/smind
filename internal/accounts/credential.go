// Package accounts is a typed layer over internal/store's account rows,
// marshaling API-key credentials to and from Account.CredentialData.
package accounts

import (
	"fmt"
	"net/url"
)

// CredentialTypeAPIKey is the stored discriminator for API-key accounts.
const CredentialTypeAPIKey = "api_key"

// APIKeyCredential is a static bearer credential. BaseURL optionally
// overrides the provider's default upstream URL for this account (empty =
// provider default); see ValidateBaseURL for the accepted forms.
type APIKeyCredential struct {
	Key     string `json:"key"`
	BaseURL string `json:"base_url,omitempty"`
}

// ValidateBaseURL checks a per-account upstream override. Empty means
// "provider default" and is always valid. Otherwise https is always
// allowed; http is allowed only for loopback hosts (localhost, 127.0.0.1,
// ::1) so arbitrary LAN URLs cannot turn the daemon into an SSRF relay.
func ValidateBaseURL(baseURL string) error {
	if baseURL == "" {
		return nil
	}
	u, err := url.Parse(baseURL)
	if err != nil {
		return fmt.Errorf("parse base_url: %w", err)
	}
	host := u.Hostname()
	switch u.Scheme {
	case "https":
		if host == "" {
			return fmt.Errorf("base_url %q: https requires a host", baseURL)
		}
		return nil
	case "http":
		switch host {
		case "localhost", "127.0.0.1", "::1":
			return nil
		}
		return fmt.Errorf("base_url %q: http is only allowed for loopback hosts (localhost, 127.0.0.1, ::1); use https for %q", baseURL, host)
	default:
		return fmt.Errorf("base_url %q: scheme must be https (or http for loopback)", baseURL)
	}
}
