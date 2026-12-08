package wsapi

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"github.com/spacingmind/smind/internal/testutil"
)

// A peer that stops reading makes Send fail within the write deadline (which
// ends the connection), while another connection on the same server keeps
// being served.
func TestWsapi_WriteDeadlineClosesStuckPeer(t *testing.T) {
	testutil.Integration(t)
	stuckErr := make(chan error, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ws, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer ws.Close()
		tr := wsTransport{ws: ws, writeTimeout: 300 * time.Millisecond}
		payload := []byte(strings.Repeat("a", 1<<20))
		if r.URL.Query().Get("stuck") == "" {
			if err := tr.Send([]byte("hello")); err != nil {
				t.Errorf("healthy peer Send: %v", err)
			}
			return
		}
		for {
			if err := tr.Send(payload); err != nil {
				stuckErr <- err
				return
			}
		}
	}))
	defer srv.Close()
	url := "ws" + strings.TrimPrefix(srv.URL, "http")

	stuck, _, err := websocket.DefaultDialer.Dial(url+"?stuck=1", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer stuck.Close() // never read from it

	healthy, _, err := websocket.DefaultDialer.Dial(url, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer healthy.Close()
	_ = healthy.SetReadDeadline(time.Now().Add(5 * time.Second))
	if _, msg, err := healthy.ReadMessage(); err != nil || string(msg) != "hello" {
		t.Fatalf("healthy connection read = %q, %v", msg, err)
	}

	select {
	case <-stuckErr:
	case <-time.After(15 * time.Second):
		t.Fatal("stuck peer was not disconnected within the write deadline")
	}
}
