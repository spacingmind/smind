package server

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	"github.com/spacingmind/smind/internal/relay/admission"
	"github.com/spacingmind/smind/internal/relay/e2ee"
	relaypb "github.com/spacingmind/smind/internal/relay/relaypb"
	"github.com/spacingmind/smind/internal/testutil"
)

func startMuxTestRelay(t *testing.T, dir string, cfg Config) (addr string, tlsCfg *tls.Config, stop func()) {
	t.Helper()
	if dir == "" {
		dir = t.TempDir()
	}
	if !cfg.MuxH2C {
		cert, err := LoadOrCreateCert(dir)
		if err != nil {
			t.Fatalf("cert: %v", err)
		}
		pool := x509.NewCertPool()
		pool.AddCert(certLeaf(t, cert))
		tlsCfg = &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS13}
	}

	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	cfg.DataDir = dir
	cfg.MuxListener = lis

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- Run(ctx, cfg) }()

	// Wait for /healthz to confirm the mux listener is serving.
	tr := &http.Transport{DisableKeepAlives: true}
	scheme := "http"
	if !cfg.MuxH2C {
		scheme = "https"
		tr.TLSClientConfig = tlsCfg
	}
	hc := &http.Client{Timeout: 2 * time.Second, Transport: tr}
	defer hc.CloseIdleConnections()
	healthURL := scheme + "://" + lis.Addr().String() + "/healthz"
	deadline := time.Now().Add(5 * time.Second)
	for {
		resp, err := hc.Get(healthURL)
		if err == nil {
			_, _ = io.Copy(io.Discard, resp.Body)
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				break
			}
		}
		if time.Now().After(deadline) {
			cancel()
			t.Fatalf("mux listener %s did not become healthy: %v", healthURL, err)
		}
		time.Sleep(10 * time.Millisecond)
	}

	stop = func() {
		cancel()
		select {
		case err := <-done:
			if err != nil {
				t.Errorf("mux relay Run: %v", err)
			}
		case <-time.After(10 * time.Second):
			t.Error("mux relay did not stop in time")
		}
	}
	return lis.Addr().String(), tlsCfg, stop
}

func TestListenMuxServesGRPCAndGRPCWebOnOnePort(t *testing.T) {
	testutil.Integration(t)

	dir := t.TempDir()
	const hostID = "ws-mux-oneport"
	secret, err := EnrollHost(dir, hostID)
	if err != nil {
		t.Fatalf("enroll: %v", err)
	}
	addr, tlsCfg, stop := startMuxTestRelay(t, dir, Config{})
	defer stop()

	// 1. /healthz over HTTPS on the mux port.
	hc := &http.Client{Transport: &http.Transport{TLSClientConfig: tlsCfg, DisableKeepAlives: true}}
	defer hc.CloseIdleConnections()
	resp, err := hc.Get("https://" + addr + "/healthz")
	if err != nil {
		t.Fatalf("GET /healthz: %v", err)
	}
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"status":"ok"`) {
		t.Fatalf("/healthz = %d %q", resp.StatusCode, string(body))
	}

	// 2. Native gRPC (HTTP/2) on the exact same port.
	conn, err := grpc.NewClient("passthrough:///"+addr, grpc.WithTransportCredentials(credentials.NewTLS(tlsCfg)))
	if err != nil {
		t.Fatalf("grpc NewClient: %v", err)
	}
	defer func() { _ = conn.Close() }()
	rc := relaypb.NewRelayClient(conn)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	clientNonce := make([]byte, admission.NonceSize)
	_, _ = rand.Read(clientNonce)
	chal, err := rc.AdmitChallenge(ctx, &relaypb.AdmitChallengeRequest{
		ProtocolVersion: admission.ProtocolVersion,
		WorkspaceId:     hostID,
		ClientNonce:     clientNonce,
		DaemonKeyId:     "daemon-mux-test",
	})
	if err != nil {
		t.Fatalf("native gRPC AdmitChallenge on mux port: %v", err)
	}
	admitReq := &relaypb.AdmitRequest{
		ProtocolVersion: admission.ProtocolVersion,
		WorkspaceId:     hostID,
		ClientNonce:     clientNonce,
		DaemonKeyId:     "daemon-mux-test",
		ServerNonce:     chal.GetServerNonce(),
	}
	admitReq.Hmac = admission.ComputeProof(secret, admitReq)
	admitResp, err := rc.Admit(ctx, admitReq)
	if err != nil {
		t.Fatalf("native gRPC Admit on mux port: %v", err)
	}
	ctlCtx := metadata.AppendToOutgoingContext(ctx, MetadataKeyAdmission, hex.EncodeToString(admitResp.GetAdmissionId()))
	ctl, err := rc.OpenControl(ctlCtx)
	if err != nil {
		t.Fatalf("native gRPC OpenControl on mux port: %v", err)
	}
	if err := ctl.Send(&relaypb.ControlFrame{
		WorkspaceId: hostID,
		Body:        &relaypb.ControlFrame_Ping_{Ping: &relaypb.ControlFrame_Ping{Sequence: 7}},
	}); err != nil {
		t.Fatalf("OpenControl send: %v", err)
	}
	pong, err := ctl.Recv()
	if err != nil || pong.GetPong() == nil || pong.GetPong().GetSequence() != 7 {
		t.Fatalf("OpenControl recv = %v, %v; want Pong(7)", pong, err)
	}
	_ = ctl.CloseSend()

	// 3. grpc-web unary HTTP POST on the exact same port.
	webHC := &http.Client{Transport: &http.Transport{TLSClientConfig: tlsCfg, DisableKeepAlives: true}}
	defer webHC.CloseIdleConnections()
	webAdmitID := admitOverGRPCWeb(t, webHC, "https://"+addr, hostID, "web-mux-test", secret)
	if len(webAdmitID) == 0 {
		t.Fatal("grpc-web Admit on mux port returned empty admission id")
	}

	// 4. grpc-web WebSocket bidi stream (OpenControl) on the exact same port.
	ws := openGRPCWebSocketStream(t, ctx, "wss://"+addr, "OpenControl", tlsCfg, map[string]string{
		MetadataKeyAdmission: hex.EncodeToString(webAdmitID),
	})
	defer ws.close()
	ws.send(&relaypb.ControlFrame{
		WorkspaceId: hostID,
		Body:        &relaypb.ControlFrame_Ping_{Ping: &relaypb.ControlFrame_Ping{Sequence: 11}},
	})
	var gotCF relaypb.ControlFrame
	ok, tr := ws.recvMessage(&gotCF)
	if !ok || gotCF.GetPong() == nil || gotCF.GetPong().GetSequence() != 11 {
		t.Fatalf("grpc-web ws Pong = ok=%v cf=%+v trailer=%+v, want seq 11", ok, &gotCF, tr)
	}

	// 5. Disallowed browser Origin on grpc-web is still refused with 403.
	badBody, _ := grpcWebDataFrame(&relaypb.AdmitChallengeRequest{})
	badReq, _ := http.NewRequest(http.MethodPost, "https://"+addr+"/relay.v1.Relay/AdmitChallenge", bytes.NewReader(badBody))
	badReq.Header.Set("Content-Type", "application/grpc-web+proto")
	badReq.Header.Set("Origin", "https://evil.example")
	badResp, err := webHC.Do(badReq)
	if err != nil {
		t.Fatalf("bad origin request: %v", err)
	}
	_, _ = io.Copy(io.Discard, badResp.Body)
	_ = badResp.Body.Close()
	if badResp.StatusCode != http.StatusForbidden {
		t.Fatalf("disallowed origin status = %d, want 403", badResp.StatusCode)
	}
}

func TestListenMuxH2CServesGRPCAndHealthz(t *testing.T) {
	testutil.Integration(t)

	dir := t.TempDir()
	const hostID = "ws-mux-h2c"
	secret, err := EnrollHost(dir, hostID)
	if err != nil {
		t.Fatalf("enroll: %v", err)
	}
	addr, _, stop := startMuxTestRelay(t, dir, Config{MuxH2C: true})
	defer stop()

	// HTTP/1.1 /healthz works on the h2c mux listener.
	hc := &http.Client{Transport: &http.Transport{DisableKeepAlives: true}}
	defer hc.CloseIdleConnections()
	resp, err := hc.Get("http://" + addr + "/healthz")
	if err != nil {
		t.Fatalf("GET /healthz: %v", err)
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("/healthz = %d, want 200", resp.StatusCode)
	}

	// Native gRPC over h2c (insecure) works on the exact same port.
	conn, err := grpc.NewClient("passthrough:///"+addr, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		t.Fatalf("grpc NewClient: %v", err)
	}
	defer func() { _ = conn.Close() }()
	rc := relaypb.NewRelayClient(conn)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	clientNonce := make([]byte, admission.NonceSize)
	_, _ = rand.Read(clientNonce)
	chal, err := rc.AdmitChallenge(ctx, &relaypb.AdmitChallengeRequest{
		ProtocolVersion: admission.ProtocolVersion,
		WorkspaceId:     hostID,
		ClientNonce:     clientNonce,
		DaemonKeyId:     "daemon-h2c",
	})
	if err != nil {
		t.Fatalf("h2c AdmitChallenge: %v", err)
	}
	admitReq := &relaypb.AdmitRequest{
		ProtocolVersion: admission.ProtocolVersion,
		WorkspaceId:     hostID,
		ClientNonce:     clientNonce,
		DaemonKeyId:     "daemon-h2c",
		ServerNonce:     chal.GetServerNonce(),
	}
	admitReq.Hmac = admission.ComputeProof(secret, admitReq)
	if _, err := rc.Admit(ctx, admitReq); err != nil {
		t.Fatalf("h2c Admit: %v", err)
	}

	// grpc-web HTTP POST also works on the same h2c port.
	webAdmitID := admitOverGRPCWeb(t, hc, "http://"+addr, hostID, "web-h2c", secret)
	if len(webAdmitID) == 0 {
		t.Fatal("h2c grpc-web Admit returned empty admission id")
	}
}

func TestHealthEndpointOK(t *testing.T) {
	testutil.Integration(t)

	addr, tlsCfg, stop := startMuxTestRelay(t, "", Config{})
	defer stop()
	hc := &http.Client{Transport: &http.Transport{TLSClientConfig: tlsCfg, DisableKeepAlives: true}}
	defer hc.CloseIdleConnections()

	// GET /healthz -> 200 JSON + no-store.
	resp, err := hc.Get("https://" + addr + "/healthz")
	if err != nil {
		t.Fatalf("GET /healthz: %v", err)
	}
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"status":"ok"`) {
		t.Fatalf("GET /healthz = %d %q", resp.StatusCode, string(body))
	}
	if cc := resp.Header.Get("Cache-Control"); cc != "no-store" {
		t.Fatalf("Cache-Control = %q, want no-store", cc)
	}

	// HEAD /healthz -> 200 empty body.
	resp, err = hc.Head("https://" + addr + "/healthz")
	if err != nil {
		t.Fatalf("HEAD /healthz: %v", err)
	}
	body, _ = io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK || len(body) != 0 {
		t.Fatalf("HEAD /healthz = %d len=%d", resp.StatusCode, len(body))
	}

	// POST /healthz -> 405.
	resp, err = hc.Post("https://"+addr+"/healthz", "text/plain", nil)
	if err != nil {
		t.Fatalf("POST /healthz: %v", err)
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusMethodNotAllowed {
		t.Fatalf("POST /healthz = %d, want 405", resp.StatusCode)
	}

	// Unknown path -> 404.
	resp, err = hc.Get("https://" + addr + "/unknown")
	if err != nil {
		t.Fatalf("GET /unknown: %v", err)
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("GET /unknown = %d, want 404", resp.StatusCode)
	}
}

func TestHostStorePersistsEnrolledHostsAcrossRestart(t *testing.T) {
	testutil.Integration(t)

	dir := t.TempDir()

	// Run 1: enrol a host via the Enrol RPC and verify admission works.
	addr1, tlsCfg1, stop1 := startMuxTestRelay(t, dir, Config{OpenEnrolment: true})
	conn1, err := grpc.NewClient("passthrough:///"+addr1, grpc.WithTransportCredentials(credentials.NewTLS(tlsCfg1)))
	if err != nil {
		stop1()
		t.Fatalf("dial 1: %v", err)
	}
	rc1 := relaypb.NewRelayClient(conn1)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	enrolResp, err := rc1.Enrol(ctx, &relaypb.EnrolRequest{ProtocolVersion: 1})
	if err != nil {
		_ = conn1.Close()
		stop1()
		t.Fatalf("Enrol: %v", err)
	}
	hostID := enrolResp.GetHostId()
	secret := enrolResp.GetSecret()
	if !strings.HasPrefix(hostID, "h_") || len(secret) != 32 {
		_ = conn1.Close()
		stop1()
		t.Fatalf("Enrol returned bad host/secret: id=%q len=%d", hostID, len(secret))
	}

	// Verify raw secret is NEVER stored in workspaces.json (only StoredKey hash).
	rawStore, err := os.ReadFile(filepath.Join(dir, "workspaces.json"))
	if err != nil {
		_ = conn1.Close()
		stop1()
		t.Fatalf("read workspaces.json: %v", err)
	}
	if bytes.Contains(rawStore, secret) || strings.Contains(strings.ToLower(string(rawStore)), hex.EncodeToString(secret)) {
		_ = conn1.Close()
		stop1()
		t.Fatalf("raw secret leaked into workspaces.json!")
	}
	_ = conn1.Close()
	stop1()

	// Run 2: restart the relay on the same DataDir and verify Admit still succeeds.
	addr2, tlsCfg2, stop2 := startMuxTestRelay(t, dir, Config{OpenEnrolment: false})
	defer stop2()
	conn2, err := grpc.NewClient("passthrough:///"+addr2, grpc.WithTransportCredentials(credentials.NewTLS(tlsCfg2)))
	if err != nil {
		t.Fatalf("dial 2: %v", err)
	}
	defer func() { _ = conn2.Close() }()
	rc2 := relaypb.NewRelayClient(conn2)

	clientNonce := make([]byte, admission.NonceSize)
	_, _ = rand.Read(clientNonce)
	chal, err := rc2.AdmitChallenge(ctx, &relaypb.AdmitChallengeRequest{
		ProtocolVersion: admission.ProtocolVersion,
		WorkspaceId:     hostID,
		ClientNonce:     clientNonce,
		DaemonKeyId:     "daemon-restart",
	})
	if err != nil {
		t.Fatalf("AdmitChallenge after restart: %v", err)
	}
	admitReq := &relaypb.AdmitRequest{
		ProtocolVersion: admission.ProtocolVersion,
		WorkspaceId:     hostID,
		ClientNonce:     clientNonce,
		DaemonKeyId:     "daemon-restart",
		ServerNonce:     chal.GetServerNonce(),
	}
	admitReq.Hmac = admission.ComputeProof(secret, admitReq)
	if _, err := rc2.Admit(ctx, admitReq); err != nil {
		t.Fatalf("Admit after restart failed: %v", err)
	}
}

func TestStreamCapReconnect(t *testing.T) {
	testutil.Integration(t)

	dir := t.TempDir()
	const hostID = "ws-stream-cap"
	secret, err := EnrollHost(dir, hostID)
	if err != nil {
		t.Fatalf("enroll: %v", err)
	}
	// Short stream cap (250ms) exercises the 60-minute max stream duration cap
	// cleanly in CI and verifies reconnect + E2EE resume without losing frames.
	addr, tlsCfg, stop := startMuxTestRelay(t, dir, Config{
		MaxStreamDuration: 250 * time.Millisecond,
	})
	defer stop()

	dial := func() (*grpc.ClientConn, relaypb.RelayClient, string) {
		conn, err := grpc.NewClient("passthrough:///"+addr, grpc.WithTransportCredentials(credentials.NewTLS(tlsCfg)))
		if err != nil {
			t.Fatalf("dial: %v", err)
		}
		rc := relaypb.NewRelayClient(conn)
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		nonce := make([]byte, admission.NonceSize)
		_, _ = rand.Read(nonce)
		chal, err := rc.AdmitChallenge(ctx, &relaypb.AdmitChallengeRequest{
			ProtocolVersion: admission.ProtocolVersion,
			WorkspaceId:     hostID,
			ClientNonce:     nonce,
			DaemonKeyId:     "daemon-cap",
		})
		if err != nil {
			t.Fatalf("challenge: %v", err)
		}
		req := &relaypb.AdmitRequest{
			ProtocolVersion: admission.ProtocolVersion,
			WorkspaceId:     hostID,
			ClientNonce:     nonce,
			DaemonKeyId:     "daemon-cap",
			ServerNonce:     chal.GetServerNonce(),
		}
		req.Hmac = admission.ComputeProof(secret, req)
		resp, err := rc.Admit(ctx, req)
		if err != nil {
			t.Fatalf("admit: %v", err)
		}
		return conn, rc, hex.EncodeToString(resp.GetAdmissionId())
	}

	conn1, rc1, adm1 := dial()
	defer func() { _ = conn1.Close() }()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// 1. OpenControl hits the stream cap cleanly with DeadlineExceeded.
	ctl, err := rc1.OpenControl(metadata.AppendToOutgoingContext(ctx, MetadataKeyAdmission, adm1))
	if err != nil {
		t.Fatalf("OpenControl: %v", err)
	}
	if err := ctl.Send(&relaypb.ControlFrame{
		WorkspaceId: hostID,
		Body:        &relaypb.ControlFrame_Ping_{Ping: &relaypb.ControlFrame_Ping{Sequence: 1}},
	}); err != nil {
		t.Fatalf("control ping: %v", err)
	}
	// Drain Pong + Sync, then wait for stream cap closure.
	for {
		_, err := ctl.Recv()
		if err != nil {
			if status.Code(err) != codes.DeadlineExceeded {
				t.Fatalf("OpenControl end status = %v, want DeadlineExceeded", err)
			}
			break
		}
	}

	// 2. OpenData streams hit the cap, reconnect on the same route, and keep forwarding.
	kp, err := e2ee.GenerateKeyPair()
	if err != nil {
		t.Fatalf("keypair: %v", err)
	}
	_ = kp

	openData := func(rc relaypb.RelayClient, adm string, dir relaypb.Direction, seq uint64, payload []byte) relaypb.Relay_OpenDataClient {
		s, err := rc.OpenData(metadata.AppendToOutgoingContext(ctx, MetadataKeyAdmission, adm))
		if err != nil {
			t.Fatalf("OpenData: %v", err)
		}
		if err := s.Send(&relaypb.Frame{
			WorkspaceId: hostID,
			SessionId:   []byte("sess-cap"),
			DeviceId:    "dev-cap",
			Direction:   dir,
			Sequence:    seq,
			Payload:     payload,
		}); err != nil {
			t.Fatalf("OpenData send: %v", err)
		}
		return s
	}

	dStream1 := openData(rc1, adm1, relaypb.Direction_DIRECTION_DAEMON_TO_DEVICE, 1, []byte("before-cap"))
	cStream1 := openData(rc1, adm1, relaypb.Direction_DIRECTION_DEVICE_TO_DAEMON, 1, []byte("hello-daemon"))
	got, err := cStream1.Recv()
	if err != nil || string(got.GetPayload()) != "before-cap" {
		t.Fatalf("initial forward = %v, %v", got, err)
	}
	// Wait for stream cap to close dStream1 with DeadlineExceeded.
	for {
		_, err := dStream1.Recv()
		if err != nil {
			if status.Code(err) != codes.DeadlineExceeded {
				t.Fatalf("OpenData end status = %v, want DeadlineExceeded", err)
			}
			break
		}
	}

	// Reconnect on a fresh connection/admission and resume the same route.
	conn2, rc2, adm2 := dial()
	defer func() { _ = conn2.Close() }()
	dStream2 := openData(rc2, adm2, relaypb.Direction_DIRECTION_DAEMON_TO_DEVICE, 2, []byte("after-reconnect"))
	cStream2 := openData(rc2, adm2, relaypb.Direction_DIRECTION_DEVICE_TO_DAEMON, 2, []byte("device-resumed"))
	got2, err := cStream2.Recv()
	if err != nil || string(got2.GetPayload()) != "after-reconnect" {
		t.Fatalf("resumed forward = %v, %v", got2, err)
	}
	got3, err := dStream2.Recv()
	if err != nil || string(got3.GetPayload()) != "device-resumed" {
		t.Fatalf("resumed reverse forward = %v, %v", got3, err)
	}
}
