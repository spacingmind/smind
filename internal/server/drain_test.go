package server

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestDrain_Endpoint_RequiresTokenAndSignalsDrain(t *testing.T) {
	srv := newTestServer(t, "test-token")

	// Unauthenticated request is rejected.
	req := loopbackReq(http.MethodPost, "/api/drain", nil)
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated POST /api/drain = %d, want 401", rec.Code)
	}

	// Invalid timeout is rejected with 400.
	reqBad := loopbackReq(http.MethodPost, "/api/drain?timeout=notaduration", nil)
	reqBad.Header.Set("Authorization", "Bearer "+srv.token)
	recBad := httptest.NewRecorder()
	srv.Handler().ServeHTTP(recBad, reqBad)
	if recBad.Code != http.StatusBadRequest {
		t.Fatalf("bad timeout POST /api/drain = %d, want 400", recBad.Code)
	}

	// Valid authenticated drain sets draining immediately and signals DrainSignal.
	reqOK := loopbackReq(http.MethodPost, "/api/drain?timeout=2m", nil)
	reqOK.Header.Set("Authorization", "Bearer "+srv.token)
	recOK := httptest.NewRecorder()
	srv.Handler().ServeHTTP(recOK, reqOK)
	if recOK.Code != http.StatusAccepted {
		t.Fatalf("POST /api/drain = %d, want 202", recOK.Code)
	}
	if !srv.API().Runs.Draining() {
		t.Fatalf("Runs.Draining() = false after POST /api/drain, want true")
	}
	select {
	case d := <-srv.DrainSignal():
		if d != 2*time.Minute {
			t.Fatalf("DrainSignal timeout = %s, want 2m", d)
		}
	case <-time.After(time.Second):
		t.Fatalf("DrainSignal did not fire")
	}
}
