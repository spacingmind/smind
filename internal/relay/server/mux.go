package server

// mux.go — single-port listener (`smind relay --listen-mux`) that serves
// native gRPC, grpc-web (HTTP POST + WebSocket), and an HTTP health endpoint
// (`/healthz`) on one TLS/h2 (or h2c behind a TLS-terminating reverse proxy)
// socket.

import (
	"context"
	"crypto/tls"
	"fmt"
	"log"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/traefik/grpc-web/go/grpcweb"
	"google.golang.org/grpc"
)

// httpPeerInfo snapshots the raw HTTP remote address and proxy headers from
// an incoming HTTP request before handing it to grpc.Server.ServeHTTP or
// grpcweb.WrappedGrpcServer.ServeHTTP, so client-IP extraction works
// identically for native gRPC, mux gRPC, and grpc-web.
type httpPeerInfo struct {
	remoteAddr    string
	cfConnecting  string
	xForwardedFor []string
	xRealIP       string
}

type httpPeerContextKey struct{}

func withHTTPPeerInfo(r *http.Request) *http.Request {
	info := httpPeerInfo{
		remoteAddr:    r.RemoteAddr,
		cfConnecting:  r.Header.Get("CF-Connecting-IP"),
		xForwardedFor: append([]string(nil), r.Header.Values("X-Forwarded-For")...),
		xRealIP:       r.Header.Get("X-Real-IP"),
	}
	return r.WithContext(context.WithValue(r.Context(), httpPeerContextKey{}, info))
}

func httpPeerFromContext(ctx context.Context) (httpPeerInfo, bool) {
	info, ok := ctx.Value(httpPeerContextKey{}).(httpPeerInfo)
	return info, ok
}

// isNativeGRPCRequest reports whether r is a native gRPC HTTP/2 request
// (as opposed to grpc-web HTTP POST, CORS preflight, or WebSocket upgrade).
func isNativeGRPCRequest(r *http.Request, wrapped *grpcweb.WrappedGrpcServer) bool {
	if r.ProtoMajor != 2 {
		return false
	}
	if wrapped.IsGrpcWebRequest(r) || wrapped.IsAcceptableGrpcCorsRequest(r) || wrapped.IsGrpcWebSocketRequest(r) {
		return false
	}
	ct := strings.ToLower(r.Header.Get("Content-Type"))
	return ct == "application/grpc" || strings.HasPrefix(ct, "application/grpc+") || strings.HasPrefix(ct, "application/grpc;")
}

func serveHealthz(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	if r.Method == http.MethodGet {
		_, _ = w.Write([]byte(`{"status":"ok"}` + "\n"))
	}
}

// newMuxHandler builds the HTTP handler shared by TLS/h2 and h2c mux modes.
func newMuxHandler(gs *grpc.Server, policy *originPolicy) http.Handler {
	wrapped := grpcweb.WrapServer(gs,
		grpcweb.WithWebsockets(true),
		grpcweb.WithWebsocketOriginFunc(policy.check),
		grpcweb.WithOriginFunc(policy.allows),
	)
	var refusals originRefusalLog
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/healthz" {
			serveHealthz(w, r)
			return
		}
		r = withHTTPPeerInfo(r)
		if isNativeGRPCRequest(r, wrapped) {
			gs.ServeHTTP(w, r)
			return
		}
		if wrapped.IsGrpcWebRequest(r) || wrapped.IsAcceptableGrpcCorsRequest(r) || wrapped.IsGrpcWebSocketRequest(r) {
			if !policy.check(r) {
				origin := r.Header.Get("Origin")
				if len(origin) > 200 {
					origin = origin[:200]
				}
				if refusals.shouldLog(origin, time.Now()) {
					log.Printf("relay: refused browser origin %q", origin)
				}
				http.Error(w, "origin not allowed", http.StatusForbidden)
				return
			}
			wrapped.ServeHTTP(w, r)
			return
		}
		http.NotFound(w, r)
	})
}

// serveMux serves native gRPC, grpc-web (HTTP + WebSocket), and /healthz on
// a single listener until ctx is cancelled. When h2cMode is false (the
// default) it terminates TLS 1.3 with ALPN h2 + http/1.1. When h2cMode is
// true it speaks plaintext HTTP/1.1 + h2c for deployments behind a
// TLS-terminating reverse proxy.
func serveMux(ctx context.Context, gs *grpc.Server, getCert func(*tls.ClientHelloInfo) (*tls.Certificate, error), lis net.Listener, policy *originPolicy, h2cMode bool) error {
	protocols := new(http.Protocols)
	protocols.SetHTTP1(true)
	if h2cMode {
		protocols.SetUnencryptedHTTP2(true)
	} else {
		protocols.SetHTTP2(true)
	}

	httpSrv := &http.Server{
		Handler:           newMuxHandler(gs, policy),
		Protocols:         protocols,
		ReadHeaderTimeout: 10 * time.Second,
	}
	if !h2cMode {
		httpSrv.TLSConfig = &tls.Config{
			GetCertificate: getCert,
			MinVersion:     tls.VersionTLS13,
			NextProtos:     []string{"h2", "http/1.1"},
		}
	}

	errCh := make(chan error, 1)
	go func() {
		if h2cMode {
			errCh <- httpSrv.Serve(lis)
		} else {
			errCh <- httpSrv.ServeTLS(lis, "", "")
		}
	}()

	select {
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := httpSrv.Shutdown(shutdownCtx); err != nil {
			_ = httpSrv.Close()
			return fmt.Errorf("relay: mux shutdown: %w", err)
		}
		return nil
	case err := <-errCh:
		if err != nil && err != http.ErrServerClosed {
			return fmt.Errorf("relay: mux serve: %w", err)
		}
		return nil
	}
}
