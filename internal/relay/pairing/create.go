package pairing

import (
	"encoding/hex"
	"errors"
	"net"
	"net/url"
	"strconv"
	"strings"

	"github.com/spacingmind/smind/internal/relay/connecturi"
)

const DefaultWebURL = "https://app.spacingmind.com/"

// ErrPublicRelayMobile means this connection is the public desktop host.
// Mobile pairing is not available there, and no :444 URL is printed.
var ErrPublicRelayMobile = errors.New("mobile pairing is not available on the public host yet")

const LinkWarning = "Treat this link like a password: anyone with it can reach this daemon through the relay.\n" +
	"To revoke it, run `smind relay host rotate <id>` (then `smind relay connect` again with the new secret).\n" +
	"Traffic is end-to-end encrypted; the relay cannot read your code or messages."

// Connection contains the configured relay and persisted daemon identity.
// Callers must never log it: SecretHex is the persistent admission secret.
type Connection struct {
	DaemonID                                          string
	PublicKey                                         []byte
	RelayAddress, SecretHex, Fingerprint, WorkspaceID string
}

// ValidateWebURL accepts HTTPS or loopback HTTP, without server-visible
// parameters, credentials or a preexisting fragment. Errors never echo input.
func ValidateWebURL(raw string) error {
	u, err := url.Parse(raw)
	if err == nil {
		host := strings.ToLower(u.Hostname())
		loopback := host == "localhost" || host == "127.0.0.1" || host == "::1"
		if u.IsAbs() && host != "" && u.User == nil &&
			(u.Scheme == "https" || (u.Scheme == "http" && loopback)) &&
			u.RawQuery == "" && !u.ForceQuery && !strings.Contains(raw, "#") {
			return nil
		}
	}
	return errors.New("invalid browser pairing URL")
}

// GRPCWebAddress follows the relay's default native-port + 1 convention.
func GRPCWebAddress(native string) (string, error) {
	host, portString, err := net.SplitHostPort(native)
	if err != nil {
		return "", errors.New("invalid relay address")
	}
	port, err := strconv.Atoi(portString)
	if err != nil || port < 1 || port >= 65535 {
		return "", errors.New("invalid relay port")
	}
	// Port 443 must not become 444. The public host has no mobile pairing.
	if port == 443 {
		if connecturi.IsOfficial(native) {
			return "", ErrPublicRelayMobile
		}
		return "", errors.New("refusing to invent a mobile address for a relay on port 443")
	}
	return net.JoinHostPort(host, strconv.Itoa(port+1)), nil
}

// CreateURL is shared by the CLI and daemon. Empty base retains mobile links.
func CreateURL(c Connection, base string) (string, error) {
	addr, err := GRPCWebAddress(c.RelayAddress)
	if err != nil {
		return "", err
	}
	secret, err := hex.DecodeString(c.SecretHex)
	if err != nil {
		return "", errors.New("invalid relay secret")
	}
	o := Offer{DaemonID: c.DaemonID, PublicKey: c.PublicKey, Relay: "https://" + addr,
		RelayFingerprint: c.Fingerprint, Secret: secret, WorkspaceID: c.WorkspaceID}
	result, err := o.URL(base)
	if err != nil {
		return "", errors.New("could not construct pairing offer")
	}
	return result, nil
}
