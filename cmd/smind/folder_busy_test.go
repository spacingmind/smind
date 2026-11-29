package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gorilla/websocket"
	"github.com/spacingmind/smind/internal/wsclient"
)

// Exercise callWS through the real websocket client, with a daemon rejection.
func folderBusyCallWS(t *testing.T, rejection error) error {
	t.Helper()
	t.Setenv("SMIND_HOME", t.TempDir())
	rpc := &wsclient.RPCError{Message: rejection.Error()}
	errors.As(rejection, &rpc)
	up := websocket.Upgrader{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := up.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()
		for {
			var request struct {
				ID string `json:"id"`
			}
			if err := conn.ReadJSON(&request); err != nil {
				return
			}
			if request.ID == "" {
				continue
			}
			if err := conn.WriteJSON(map[string]any{"id": request.ID, "error": map[string]any{"code": rpc.Code, "message": rpc.Message}}); err != nil {
				return
			}
		}
	}))
	t.Cleanup(srv.Close)
	client := dialTestClient(t, srv.URL)
	var out json.RawMessage
	return callWS(context.Background(), client, "task_send", "run.start", map[string]any{}, &out)
}

func Test_task_send_names_folder_busy_first(t *testing.T) {
	rpc := &wsclient.RPCError{Code: "folder_busy", Message: "Waiting for X, which is using this folder."}
	err := folderBusyCallWS(t, rpc)
	if err == nil || err.Error() != "task_send: folder_busy: "+rpc.Message {
		t.Fatalf("MCP error = %v", err)
	}
	var got *wsclient.RPCError
	if !errors.As(err, &got) || got.Code != rpc.Code {
		t.Fatalf("lost RPC error: %v", err)
	}
	for _, err := range []error{rpc, fmt.Errorf("wrapped: %w", rpc)} {
		if line := taskSendErrorLine(err); line != "task send: folder_busy: "+err.Error()+"\n" {
			t.Fatalf("CLI line = %q", line)
		}
	}
}

func Test_task_send_leaves_other_errors_alone(t *testing.T) {
	for _, err := range []error{errors.New("plain failure"), &wsclient.RPCError{Code: "other", Message: "Waiting for X, which is using this folder."}} {
		if got := folderBusyCallWS(t, err); got == nil || got.Error() != "task_send: "+err.Error() {
			t.Fatalf("MCP error = %v", got)
		}
		if line := taskSendErrorLine(err); line != "task send: "+err.Error()+"\n" {
			t.Fatalf("CLI line = %q", line)
		}
	}
}
