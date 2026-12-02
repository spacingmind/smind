package bridge

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/spacingmind/smind/internal/relay/client"
	"github.com/spacingmind/smind/internal/relay/e2ee"
	relaypb "github.com/spacingmind/smind/internal/relay/relaypb"
)

// DefaultSessionID and DefaultDeviceID are the fixed route ids of the
// single-device protocol (milestone 1). They are what a legacy client (one
// without device identity) uses, and what the hub opens proactively when it
// finds itself behind a relay that predates device announcements.
const (
	DefaultSessionID = "m1-default-session"
	DefaultDeviceID  = "m1-default-device"
)

// reconnectBackoff bounds how long Run waits between failed connect
// attempts, doubling from an initial 1s up to this cap.
const maxReconnectBackoff = 30 * time.Second

// minStableConnection is how long a data session must stay up before Run
// treats it as a real success and resets backoff to its minimum. Without
// this, a connection that keeps dropping within milliseconds of each
// reconnect (a flapping network path, a relay that admits but then
// immediately drops the stream) would reset backoff to 1s on every single
// cycle -- since success only ever came from api.ServeTransport RETURNING
// (which is exactly the failure signal), a rapid-flap connection can never
// escalate its backoff and instead tight-loops, spending its whole retry
// budget on back-to-back reconnect attempts with no pacing at all rather
// than ever giving a struggling relay or network path time to settle.
const minStableConnection = 2 * time.Second

// DaemonKeyID derives a stable admission-time identifier for kp -- the
// same public key material a mobile pairing offer carries, base64'd,
// so a relay operator can recognize which daemon key an admission attempt
// claims without a separate registry.
func DaemonKeyID(kp *e2ee.KeyPair) string {
	return kp.PublicBase64()
}

// Run is the one-call form of Hub.Run for callers that need no device
// registry: the cross-language interop harness and the legacy-client tests,
// whose clients are exactly the pre-identity kind, so it serves them (legacy
// clients allowed). The daemon does not use it — `smind serve` builds a Hub
// from relay.legacyDevices, which defaults to false. See Hub.
func Run(ctx context.Context, cfg Config, kp *e2ee.KeyPair, api Server) error {
	return NewHub(Options{LegacyDevices: true}).Run(ctx, cfg, kp, api)
}

// dialAndAdmit dials cfg's relay and completes admission. The caller closes
// the connection with the returned function. method socket dials the
// WebSocket transport at RelayAddress; it does not add 1 to the port.
func dialAndAdmit(cfg Config, daemonKeyID string, secret []byte) (relaypb.RelayClient, func(), string, error) {
	rc, closeFn, err := dialRelay(cfg)
	if err != nil {
		return nil, nil, "", err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	admissionID, err := client.Admit(ctx, rc, cfg.WorkspaceID, daemonKeyID, secret)
	if err != nil {
		closeFn()
		return nil, nil, "", fmt.Errorf("admit: %w", err)
	}
	return rc, closeFn, admissionID, nil
}

// dialRelay selects the transport stored on the config. An empty method is
// grpc, which is what a config saved before method existed still means.
func dialRelay(cfg Config) (relaypb.RelayClient, func(), error) {
	switch cfg.Method {
	case "", MethodGRPC:
		conn, err := client.Dial(cfg.RelayAddress, cfg.Fingerprint)
		if err != nil {
			return nil, nil, fmt.Errorf("dial: %w", err)
		}
		return relaypb.NewRelayClient(conn), func() { _ = conn.Close() }, nil
	case MethodSocket:
		rc, closeFn, err := client.DialSocket(cfg.RelayAddress, cfg.Fingerprint)
		if err != nil {
			return nil, nil, fmt.Errorf("dial: %w", err)
		}
		return rc, closeFn, nil
	default:
		return nil, nil, errors.New("relay method must be grpc or socket")
	}
}

// sleepCtx waits for d or ctx's cancellation, returning false in the latter
// case so callers can bail out of a retry loop immediately.
func sleepCtx(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return true
	case <-ctx.Done():
		return false
	}
}

func nextBackoff(cur time.Duration) time.Duration {
	next := cur * 2
	if next > maxReconnectBackoff {
		return maxReconnectBackoff
	}
	return next
}
