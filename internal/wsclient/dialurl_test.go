package wsclient

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"github.com/spacingmind/smind/internal/testutil"
)

func TestDialURLSendsHeaderAndServes(t *testing.T) {
	up := websocket.Upgrader{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer t1" {
			http.Error(w, "no", http.StatusUnauthorized)
			return
		}
		ws, err := up.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer ws.Close()
		var req envelope
		if err := ws.ReadJSON(&req); err != nil {
			return
		}
		_ = ws.WriteJSON(envelope{ID: req.ID, Result: json.RawMessage(`{"ok":true}`)})
		_, _, _ = ws.ReadMessage()
	}))
	defer srv.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c, err := DialURL(ctx, "ws"+strings.TrimPrefix(srv.URL, "http")+"/ws", http.Header{"Authorization": {"Bearer t1"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	var out struct{ OK bool }
	if err := c.Call(ctx, "x", nil, &out); err != nil || !out.OK {
		t.Fatalf("call: %v %+v", err, out)
	}
}

// A refused upgrade names the HTTP status and nothing else: not the url (it may carry a token), not the body.
func TestDialURLRefusedUpgradeReportsStatusOnly(t *testing.T) {
	testutil.Integration(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "body-canary", http.StatusUnauthorized)
	}))
	defer srv.Close()

	_, err := DialURL(context.Background(), "ws"+strings.TrimPrefix(srv.URL, "http")+"/ws?token=url-canary", nil, nil)
	var se *StatusError
	if !errors.As(err, &se) || se.Status != http.StatusUnauthorized {
		t.Fatalf("got %v, want a StatusError with HTTP 401", err)
	}
	if !errors.Is(err, websocket.ErrBadHandshake) {
		t.Fatalf("StatusError must unwrap to the dial error: %v", err)
	}
	for _, s := range []string{"body-canary", "url-canary", "/ws"} {
		if strings.Contains(err.Error(), s) {
			t.Fatalf("error %q contains %q", err, s)
		}
	}
}
