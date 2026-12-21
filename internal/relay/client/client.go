// Package client is the daemon-side (and, in tests, mobile-side) gRPC
// client for a smind relay: TLS with pairing-time fingerprint pinning
// (ADR-0011), the admission challenge-response, and data-stream wrappers
// that layer the E2EE session (internal/relay/e2ee) over OpenData so
// callers send/receive plaintext while the relay only ever sees
// ciphertext envelopes.
package client

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"sync"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/metadata"

	"github.com/spacingmind/smind/internal/relay/admission"
	"github.com/spacingmind/smind/internal/relay/e2ee"
	relaypb "github.com/spacingmind/smind/internal/relay/relaypb"
)

// The metadata key the relay's server package reads the admission ID from.
// Mirrored here (not imported) to keep the client package decoupled from
// the server implementation.
const metadataKeyAdmission = "admission-id"

// DialOption adjusts Dial. Production code passes none.
type DialOption func(*dialOptions)

type dialOptions struct {
	roots *x509.CertPool
}

// WithRootCAs verifies a CA-mode connection (empty fingerprint) against pool
// instead of the system roots. For tests with a private CA, and for a
// self-hoster whose relay certificate comes from an internal CA; it has no
// effect on a pinned connection, which trusts no CA at all.
func WithRootCAs(pool *x509.CertPool) DialOption {
	return func(o *dialOptions) { o.roots = pool }
}

// Dial connects to the relay at target (host:port) over TLS 1.3, in one of
// two modes chosen by fingerprint:
//
//   - A non-empty fingerprint (hex SHA-256 of the DER leaf certificate, as
//     printed by `smind relay` at startup and carried in
//     pairing.Offer.RelayFingerprint) pins exactly that certificate and
//     trusts no CA: the self-signed relay of ADR-0011.
//   - An empty fingerprint is CA mode (ADR-0031 P12c): the certificate chain
//     and the host name in target are verified against the system roots, as
//     for any HTTPS site. It is for a relay serving a real certificate
//     (`smind relay --tls-cert/--tls-key`). Nothing is skipped on this path.
//
// A malformed fingerprint is an error, never a fallback to CA mode.
func Dial(target, fingerprint string, opts ...DialOption) (*grpc.ClientConn, error) {
	tlsCfg, err := tlsConfig(fingerprint, opts...)
	if err != nil {
		return nil, err
	}
	return grpc.NewClient(target, grpc.WithTransportCredentials(credentials.NewTLS(tlsCfg)))
}

// tlsConfig builds the client TLS configuration for Dial's two modes.
func tlsConfig(fingerprint string, opts ...DialOption) (*tls.Config, error) {
	var o dialOptions
	for _, opt := range opts {
		opt(&o)
	}
	if fingerprint == "" {
		// RootCAs nil means the system roots; the server name is taken from
		// the dial target by the gRPC transport credentials.
		return &tls.Config{RootCAs: o.roots, MinVersion: tls.VersionTLS13}, nil
	}
	fp, err := hex.DecodeString(fingerprint)
	if err != nil || len(fp) != sha256.Size {
		return nil, fmt.Errorf("relay client: bad fingerprint %q", fingerprint)
	}
	return &tls.Config{
		// Chain verification is replaced by the fingerprint pin below.
		InsecureSkipVerify:    true, //nolint:gosec // pinned leaf, see pinLeaf.
		VerifyPeerCertificate: pinLeaf(fp),
		MinVersion:            tls.VersionTLS13,
	}, nil
}

// pinLeaf checks the leaf certificate only: it is the one the handshake
// proves the server holds the key for. Extra chain certificates are
// attacker-controlled, so a MITM could otherwise append the real relay's
// public certificate and pass the pin.
func pinLeaf(fp []byte) func([][]byte, [][]*x509.Certificate) error {
	return func(rawCerts [][]byte, _ [][]*x509.Certificate) error {
		if len(rawCerts) > 0 {
			if sum := sha256.Sum256(rawCerts[0]); string(sum[:]) == string(fp) {
				return nil
			}
		}
		return fmt.Errorf("relay client: certificate fingerprint does not match pin")
	}
}

// Admit completes the admission exchange (ADR-0011) over c: obtains a
// server nonce and proves possession of the raw relay host secret with the
// SCRAM-style proof of admission.ComputeProof (the secret itself never
// leaves the process). Returns the admission ID (hex) to present on
// subsequent streams.
func Admit(ctx context.Context, c relaypb.RelayClient, workspaceID, daemonKeyID string, secret []byte) (string, error) {
	clientNonce := make([]byte, admission.NonceSize)
	if _, err := rand.Read(clientNonce); err != nil {
		return "", fmt.Errorf("relay client: nonce: %w", err)
	}
	chal, err := c.AdmitChallenge(ctx, &relaypb.AdmitChallengeRequest{
		ProtocolVersion: admission.ProtocolVersion,
		WorkspaceId:     workspaceID,
		ClientNonce:     clientNonce,
		DaemonKeyId:     daemonKeyID,
	})
	if err != nil {
		return "", fmt.Errorf("relay client: challenge: %w", err)
	}
	req := &relaypb.AdmitRequest{
		ProtocolVersion: admission.ProtocolVersion,
		WorkspaceId:     workspaceID,
		ClientNonce:     clientNonce,
		DaemonKeyId:     daemonKeyID,
		ServerNonce:     chal.GetServerNonce(),
	}
	req.Hmac = admission.ComputeProof(secret, req)
	resp, err := c.Admit(ctx, req)
	if err != nil {
		return "", fmt.Errorf("relay client: admit: %w", err)
	}
	return hex.EncodeToString(resp.GetAdmissionId()), nil
}

// Enrol calls the relay's additive Enrol RPC to obtain a server-generated
// relay host id and raw 256-bit admission secret. The secret is returned once
// and must be persisted at mode 0600 by the caller and never logged.
func Enrol(ctx context.Context, c relaypb.RelayClient) (hostID string, secret []byte, err error) {
	resp, err := c.Enrol(ctx, &relaypb.EnrolRequest{ProtocolVersion: 1})
	if err != nil {
		return "", nil, fmt.Errorf("relay client: enrol: %w", err)
	}
	if resp.GetHostId() == "" || len(resp.GetSecret()) != 32 {
		return "", nil, errors.New("relay client: enrol returned an invalid host id or secret")
	}
	return resp.GetHostId(), resp.GetSecret(), nil
}

// OpenControl opens the control stream under the given admission. It
// sends one initial ping and returns the raw stream for liveness use;
// device lifecycle announcements are a later concern.
//
// The first frame sent on OpenControl must carry a Ping body:
// internal/relay/server.Server.OpenControl treats any first frame without
// one as an unhandled control frame type and terminates the stream (a
// bare, payload-less registration frame -- the OpenData convention -- is
// NOT a valid OpenControl registration, unlike OpenData's route-derived
// first frame).
func OpenControl(ctx context.Context, c relaypb.RelayClient, admissionID, workspaceID string) (relaypb.Relay_OpenControlClient, error) {
	sctx := metadata.AppendToOutgoingContext(ctx, metadataKeyAdmission, admissionID)
	stream, err := c.OpenControl(sctx)
	if err != nil {
		return nil, fmt.Errorf("relay client: open control: %w", err)
	}
	if err := stream.Send(&relaypb.ControlFrame{
		WorkspaceId: workspaceID,
		Body:        &relaypb.ControlFrame_Ping_{Ping: &relaypb.ControlFrame_Ping{Sequence: 0}},
	}); err != nil {
		return nil, fmt.Errorf("relay client: control register: %w", err)
	}
	return stream, nil
}

// DataConn is one end of an E2EE session carried over an OpenData stream.
// It is a thin wrapper: plaintext in/out (Send/Receive from the underlying
// e2ee.Channel), with the relay seeing only framed ciphertext.
//
// New session vs resume (ADR-0007 (e) + 2026-09-17 amendment) is an
// explicit caller choice, never implicit:
//
//   - Handshake starts a FRESH session: fresh ephemeral keys on both ends,
//     counters reset. For first pairing, explicit re-pair, suspected
//     compromise, or lost session state.
//   - Resume reopens the transport after a network drop and KEEPS the
//     established session (same key, same counters), so the relay's
//     buffered frames decrypt normally. For transport-level reconnects
//     with no security event.
type DataConn struct {
	channel *e2ee.Channel
	frames  *frameConn
	pin     []e2ee.HandshakeOption
}

// DataOption configures OpenData.
type DataOption func(*DataConn)

// WithExpectedPeerKey pins the peer's E2EE public key for this connection's
// Handshake (see e2ee.WithExpectedPeerKey): a mobile-role connection made
// from a pairing offer passes the offer's daemon key, so a handshake with
// any other key fails with e2ee.ErrPeerKeyMismatch. Omit it only when no
// offer key is known.
func WithExpectedPeerKey(pub []byte) DataOption {
	return func(d *DataConn) { d.pin = append(d.pin, e2ee.WithExpectedPeerKey(pub)) }
}

// Handshake runs the E2EE handshake over the relay, starting a fresh
// session (see the DataConn doc for when to choose this over Resume).
// A key pinned via WithExpectedPeerKey is enforced here.
//
// When the relay refuses the stream (a revoked device, a full relay host) the
// stream is already terminated by the time the first frame is written, and
// gRPC then reports the write as a bare io.EOF; the actual status (e.g.
// PermissionDenied) is only available from the receive side. Whether the
// caller sees the status or the EOF would depend on timing, so a handshake
// that failed this way returns the stream's terminal status instead.
func (d *DataConn) Handshake(ctx context.Context) error {
	err := d.channel.Handshake(ctx, d.pin...)
	if err != nil && errors.Is(err, io.EOF) {
		if st := d.frames.terminalStatus(); st != nil {
			return fmt.Errorf("relay client: handshake: %w", st)
		}
	}
	return err
}

// Resume reopens the OpenData stream over a newly dialled client after a
// transport-level drop, resuming the previously established session: the
// e2ee.Channel, its session key, and both direction counters are kept, so
// frames the relay buffered during the gap decrypt in order (ADR-0007 (e)
// amendment). It requires a completed Handshake and must not race a
// blocked Receive on the dead stream (call it after the transport error
// surfaces, not concurrently); it cannot be used after Close, which tears
// down the session itself.
func (d *DataConn) Resume(ctx context.Context, c relaypb.RelayClient, admissionID string) error {
	if !d.channel.Established() {
		return fmt.Errorf("relay client: resume: no established session to resume (call Handshake for a fresh one)")
	}
	if d.frames.isClosed() {
		return fmt.Errorf("relay client: resume: transport already closed cleanly; start a new session instead")
	}
	sctx, cancel := context.WithCancel(ctx)
	sctx = metadata.AppendToOutgoingContext(sctx, metadataKeyAdmission, admissionID)
	stream, err := c.OpenData(sctx)
	if err != nil {
		cancel()
		return fmt.Errorf("relay client: resume: open data: %w", err)
	}
	d.frames.reopen(stream, cancel)
	return nil
}

// TranscriptHash is the E2EE v2 transcript hash th once the handshake
// completed (nil before): SHA-256(label ‖ daemon key ‖ daemon ephemeral ‖
// client ephemeral). It names this very session, so an application-layer
// identity proof (device_hello) can be bound to it.
func (d *DataConn) TranscriptHash() []byte { return d.channel.TranscriptHash() }

// Send encrypts and forwards one application message.
func (d *DataConn) Send(msg []byte) error { return d.channel.Send(msg) }

// Receive blocks for and decrypts one application message.
func (d *DataConn) Receive() ([]byte, error) { return d.channel.Receive() }

// DropTransport kills the underlying OpenData stream WITHOUT tearing down
// the e2ee session — the model of a network drop, after which Resume can
// reopen the transport and keep the session (key + counters). A blocked
// Receive on the dropped stream returns an error, like a real transport
// failure would.
func (d *DataConn) DropTransport() { d.frames.drop() }

// Close tears down the stream and session.
func (d *DataConn) Close() error { return d.channel.Close() }

// OpenDaemonData opens a data stream for (relay host, session, device) under
// the admission as the E2EE responder (the daemon): the stream is wrapped as
// an io.ReadWriteCloser of framed ciphertext with an e2ee.Channel on top,
// using the daemon's persisted static keypair. The returned DataConn must
// complete Handshake before Send/Receive.
func OpenDaemonData(ctx context.Context, c relaypb.RelayClient, admissionID, workspaceID, sessionID, deviceID string, kp *e2ee.KeyPair, opts ...DataOption) (*DataConn, error) {
	return openData(ctx, c, admissionID, workspaceID, sessionID, deviceID, e2ee.RoleDaemon, func(fc *frameConn) (*e2ee.Channel, error) {
		return e2ee.NewDaemonChannel(fc, kp)
	}, opts)
}

// OpenClientData is OpenDaemonData for the initiator (a device or test
// client). There is no key parameter by design: the E2EE client generates a
// fresh ephemeral key inside every Handshake (ADR-0035).
func OpenClientData(ctx context.Context, c relaypb.RelayClient, admissionID, workspaceID, sessionID, deviceID string, opts ...DataOption) (*DataConn, error) {
	return openData(ctx, c, admissionID, workspaceID, sessionID, deviceID, e2ee.RoleMobile, func(fc *frameConn) (*e2ee.Channel, error) {
		return e2ee.NewClientChannel(fc)
	}, opts)
}

func openData(ctx context.Context, c relaypb.RelayClient, admissionID, workspaceID, sessionID, deviceID string, role e2ee.Role, newChannel func(*frameConn) (*e2ee.Channel, error), opts []DataOption) (*DataConn, error) {
	// The stream gets its own cancellable context so the keepalive dead-stream
	// rule can break a blocked Receive (see keepalive.go).
	sctx, cancel := context.WithCancel(ctx)
	sctx = metadata.AppendToOutgoingContext(sctx, metadataKeyAdmission, admissionID)
	stream, err := c.OpenData(sctx)
	if err != nil {
		cancel()
		return nil, fmt.Errorf("relay client: open data: %w", err)
	}
	fc := &frameConn{
		stream:       stream,
		cancelStream: cancel,
		route: route{
			workspaceID: workspaceID,
			sessionID:   sessionID,
			deviceID:    deviceID,
		},
		direction: directionFor(role),
	}
	// Registration: the relay derives a stream's route from its first
	// frame, so an empty-payload registration frame is sent immediately.
	fc.register()
	channel, err := newChannel(fc)
	if err != nil {
		fc.Close()
		return nil, fmt.Errorf("relay client: e2ee channel: %w", err)
	}
	d := &DataConn{channel: channel, frames: fc}
	for _, opt := range opts {
		opt(d)
	}
	return d, nil
}

func directionFor(role e2ee.Role) relaypb.Direction {
	if role == e2ee.RoleDaemon {
		return relaypb.Direction_DIRECTION_DAEMON_TO_DEVICE
	}
	return relaypb.Direction_DIRECTION_DEVICE_TO_DAEMON
}

// frameConn adapts one OpenData stream to io.ReadWriteCloser: writes
// become outbound Frames (payload = the e2ee Channel's wire bytes, opaque
// here too), reads return inbound Frame payloads. Frame.sequence is this
// adapter's own monotonic counter, used by the relay for buffer ordering;
// E2EE replay protection stays inside the e2ee session, which keeps its
// own counters.
type frameConn struct {
	stream    relaypb.Relay_OpenDataClient
	route     route
	direction relaypb.Direction

	sendMu  sync.Mutex
	recvMu  sync.Mutex
	seq     uint64
	pending []byte
	closed  bool

	// cancelStream cancels the current stream's context; ka is the optional
	// keepalive state (see keepalive.go). ctlMu guards both and is a leaf
	// lock (never held while taking sendMu/recvMu), so the read path and the
	// keepalive loop can use them without ordering against those.
	ctlMu        sync.Mutex
	cancelStream context.CancelFunc
	ka           *keepalive
}

type route struct {
	workspaceID string
	sessionID   string
	deviceID    string
}

// register sends the routing frame the relay requires as a stream's first
// frame (payload empty — the e2ee handshake follows as ordinary frames).
func (f *frameConn) register() {
	_, _ = f.Write(nil)
}

func (f *frameConn) Write(p []byte) (int, error) {
	f.sendMu.Lock()
	defer f.sendMu.Unlock()
	if f.closed {
		return 0, io.ErrClosedPipe
	}
	frame := &relaypb.Frame{
		WorkspaceId: f.route.workspaceID,
		SessionId:   []byte(f.route.sessionID),
		DeviceId:    f.route.deviceID,
		Direction:   f.direction,
		Sequence:    f.seq,
		Payload:     append([]byte(nil), p...),
	}
	f.seq++
	if err := f.stream.Send(frame); err != nil {
		return 0, f.streamErr(err)
	}
	return len(p), nil
}

func (f *frameConn) Read(p []byte) (int, error) {
	f.recvMu.Lock()
	defer f.recvMu.Unlock()
	if len(f.pending) > 0 {
		return f.drain(p)
	}
	if f.closed {
		return 0, io.ErrClosedPipe
	}
	for {
		frame, err := f.stream.Recv()
		if err != nil {
			return 0, f.streamErr(err)
		}
		if k := f.keepaliveState(); k != nil {
			k.noteRecv(frame)
		}
		if frame.GetKeepalive() {
			// A liveness frame (an echo of ours, or a peer's probe a relay
			// forwarded): never application data.
			continue
		}
		f.pending = frame.GetPayload()
		return f.drain(p)
	}
}

func (f *frameConn) drain(p []byte) (int, error) {
	n := copy(p, f.pending)
	f.pending = f.pending[n:]
	return n, nil
}

// reopen swaps the underlying stream after a transport drop, keeping the
// adapter's sequence counter (relay buffer ordering) and clearing any
// partial payload left over from the dead stream, then re-registers the
// route (the relay derives a stream's route from its first frame).
func (f *frameConn) reopen(stream relaypb.Relay_OpenDataClient, cancel context.CancelFunc) {
	f.sendMu.Lock()
	f.recvMu.Lock()
	f.ctlMu.Lock()
	if f.cancelStream != nil {
		f.cancelStream() // release the dead stream's context
	}
	f.cancelStream = cancel
	f.ctlMu.Unlock()
	f.stream = stream
	f.pending = nil
	f.recvMu.Unlock()
	f.sendMu.Unlock()
	f.register()
	f.startKeepaliveLoop()
}

// drop kills the stream (network-drop model): the adapter stays resumable
// (not closed), unlike Close. CloseSend makes the server see EOF, which is
// what makes its OpenData handler return and its send pump get cancelled
// (server.attachRoute) -- but that is asynchronous relative to this call,
// and a caller that immediately pushes traffic through the peer and
// reconnects can otherwise win a race against it: the relay's pump for
// this side is still live in that gap, so it can pop and "deliver" the
// caller's buffered frames onto this already-abandoned stream (a
// send into a half-closed-for-send-only stream still succeeds -- the
// peer just never reads it) before the relay ever notices the drop,
// losing them silently. Draining Recv() to its own error return blocks
// until the relay's handler has actually returned and its pump is
// confirmed dead, closing that window instead of hoping CloseSend
// propagates fast enough.
func (f *frameConn) drop() {
	f.stopKeepalive()
	f.sendMu.Lock()
	f.recvMu.Lock()
	st := f.stream
	f.sendMu.Unlock()
	_ = st.CloseSend()
	for {
		if _, err := st.Recv(); err != nil {
			break
		}
	}
	f.recvMu.Unlock()
}

// terminalStatus returns the error that ended the stream, for a stream whose
// send side already reported io.EOF (so it is terminated and Recv returns
// promptly). Frames still buffered ahead of the status are discarded: this is
// only used after a failed handshake, when the session is dead anyway. nil if
// the stream ended cleanly or no status can be read.
func (f *frameConn) terminalStatus() error {
	f.recvMu.Lock()
	defer f.recvMu.Unlock()
	for i := 0; i < 64; i++ {
		_, err := f.stream.Recv()
		if err == nil {
			continue
		}
		if errors.Is(err, io.EOF) {
			return nil
		}
		return f.streamErr(err)
	}
	return nil
}

func (f *frameConn) isClosed() bool {
	f.sendMu.Lock()
	defer f.sendMu.Unlock()
	return f.closed
}

func (f *frameConn) Close() error {
	f.stopKeepalive()
	f.sendMu.Lock()
	f.recvMu.Lock()
	f.closed = true
	f.recvMu.Unlock()
	f.sendMu.Unlock()
	return f.stream.CloseSend()
}
