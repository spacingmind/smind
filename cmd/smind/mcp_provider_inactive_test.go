package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/spacingmind/smind/internal/wsclient"
)

func TestMCPProviderList_IncludeInactive(t *testing.T) {
	// The fixture answers differently for the two real WS requests: forgetting
	// to forward the option must lose the inactive row and fail this test.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := (&websocket.Upgrader{}).Upgrade(w, r, nil)
		if err != nil {
			t.Error(err)
			return
		}
		defer conn.Close()
		for range 2 {
			var req struct {
				ID     string `json:"id"`
				Method string `json:"method"`
				Params struct {
					IncludeInactive bool `json:"includeInactive"`
				} `json:"params"`
			}
			if err := conn.ReadJSON(&req); err != nil {
				t.Error(err)
				return
			}
			if req.Method != "provider.list" {
				t.Errorf("method = %q", req.Method)
				return
			}
			rows := []map[string]any{}
			if req.Params.IncludeInactive {
				rows = append(rows, map[string]any{"id": "acme/agent", "plugin": "acme", "inactive": true, "pluginState": "disabled", "secretSlots": []any{map[string]any{"name": "TOKEN", "required": true}}, "gate": map[string]any{"reason": "plugin_unavailable", "action": map[string]any{"kind": "enable_plugin", "label": "Enable plugin acme"}}})
			}
			if err := conn.WriteJSON(map[string]any{"id": req.ID, "result": map[string]any{"providers": rows}}); err != nil {
				t.Error(err)
				return
			}
		}
	}))
	t.Cleanup(srv.Close)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	client, err := wsclient.DialURL(ctx, "ws"+strings.TrimPrefix(srv.URL, "http"), nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = client.Close() })
	for _, inactive := range []bool{false, true} {
		_, out, err := mcpProviderList(client)(ctx, nil, providerListInput{IncludeInactive: inactive})
		if err != nil {
			t.Fatal(err)
		}
		if !inactive {
			if len(out.Providers) != 0 {
				t.Fatalf("default catalog = %+v", out)
			}
			continue
		}
		if len(out.Providers) != 1 {
			t.Fatalf("inactive catalog = %+v", out)
		}
		row := out.Providers[0]
		gate := row["gate"].(map[string]any)
		if row["plugin"] != "acme" || row["inactive"] != true || row["pluginState"] != "disabled" || len(row["secretSlots"].([]any)) != 1 || gate["reason"] != "plugin_unavailable" || gate["action"].(map[string]any)["kind"] != "enable_plugin" {
			t.Fatalf("inactive metadata lost: %+v", row)
		}
	}
}
