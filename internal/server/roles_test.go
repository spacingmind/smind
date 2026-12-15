package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gorilla/websocket"

	"github.com/spacingmind/smind/internal/auth"
	"github.com/spacingmind/smind/internal/config"
	"github.com/spacingmind/smind/internal/testutil"
)

func newRolesServer(t *testing.T, authCfg config.AuthConfig) (*Server, *httptest.Server) {
	t.Helper()
	testutil.Integration(t)

	cfg := config.Default()
	cfg.Auth = authCfg
	s := newTestServerCfg(t, "daemon-secret", cfg)

	ts := httptest.NewServer(s.Handler())
	t.Cleanup(ts.Close)
	return s, ts
}

func TestServer_Roles_LoginAndAdminEndpoints(t *testing.T) {
	pwHash, err := auth.HashPassword("correct-horse-battery")
	if err != nil {
		t.Fatalf("HashPassword: %v", err)
	}
	opTok, opHash, err := auth.GenerateUserToken(auth.RoleOperator)
	if err != nil {
		t.Fatalf("GenerateUserToken(op): %v", err)
	}
	roTok, roHash, err := auth.GenerateUserToken(auth.RoleReadOnly)
	if err != nil {
		t.Fatalf("GenerateUserToken(ro): %v", err)
	}
	saTok, saHash, err := auth.GenerateUserToken(auth.RoleServiceAccount)
	if err != nil {
		t.Fatalf("GenerateUserToken(sa): %v", err)
	}
	admTok, admHash, err := auth.GenerateUserToken(auth.RoleAdmin)
	if err != nil {
		t.Fatalf("GenerateUserToken(admin): %v", err)
	}

	_, ts := newRolesServer(t, config.AuthConfig{
		Enabled: true,
		Users: []config.AuthUserConfig{
			{Name: "viewer", Role: string(auth.RoleReadOnly), PasswordHash: pwHash, TokenHash: roHash},
			{Name: "op", Role: string(auth.RoleOperator), TokenHash: opHash},
			{Name: "ci", Role: string(auth.RoleServiceAccount), TokenHash: saHash},
			{Name: "boss", Role: string(auth.RoleAdmin), TokenHash: admHash},
		},
	})

	// /healthz reports authRequired=true and usersEnabled=true.
	resp, err := http.Get(ts.URL + "/healthz")
	if err != nil {
		t.Fatalf("GET /healthz: %v", err)
	}
	var health map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&health)
	_ = resp.Body.Close()
	if health["authRequired"] != true || health["usersEnabled"] != true {
		t.Fatalf("/healthz = %+v, want authRequired=true and usersEnabled=true", health)
	}

	// GET /api/token is refused when roles are enabled.
	tokResp, err := http.Get(ts.URL + "/api/token")
	if err != nil {
		t.Fatalf("GET /api/token: %v", err)
	}
	_ = tokResp.Body.Close()
	if tokResp.StatusCode != http.StatusForbidden {
		t.Fatalf("GET /api/token status = %d, want 403", tokResp.StatusCode)
	}

	// POST /api/login with username + password returns session token + user + role.
	loginBody, _ := json.Marshal(map[string]string{"username": "viewer", "password": "correct-horse-battery"})
	loginResp, err := http.Post(ts.URL+"/api/login", "application/json", bytes.NewReader(loginBody))
	if err != nil {
		t.Fatalf("POST /api/login: %v", err)
	}
	if loginResp.StatusCode != http.StatusOK {
		t.Fatalf("POST /api/login status = %d, want 200", loginResp.StatusCode)
	}
	var loginOut struct {
		Token string `json:"token"`
		User  string `json:"user"`
		Role  string `json:"role"`
	}
	_ = json.NewDecoder(loginResp.Body).Decode(&loginOut)
	_ = loginResp.Body.Close()
	if loginOut.Token == "" || loginOut.User != "viewer" || loginOut.Role != "read-only" {
		t.Fatalf("login response = %+v, want viewer/read-only + token", loginOut)
	}

	// Session token works on /ws and binds the read-only principal.
	wsURL := "ws" + strings.TrimPrefix(ts.URL, "http") + "/ws"
	ws, _, err := websocket.DefaultDialer.Dial(wsURL, http.Header{"Authorization": {"Bearer " + loginOut.Token}})
	if err != nil {
		t.Fatalf("dial /ws with session token: %v", err)
	}
	defer ws.Close()
	if err := ws.WriteJSON(map[string]any{"id": "1", "method": "daemon.info"}); err != nil {
		t.Fatalf("write daemon.info: %v", err)
	}
	var env struct {
		ID     string          `json:"id"`
		Result json.RawMessage `json:"result"`
		Error  *struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := ws.ReadJSON(&env); err != nil {
		t.Fatalf("read daemon.info: %v", err)
	}
	if env.Error != nil {
		t.Fatalf("daemon.info error = %+v", env.Error)
	}
	if !strings.Contains(string(env.Result), `"user":"viewer"`) || !strings.Contains(string(env.Result), `"role":"read-only"`) {
		t.Fatalf("daemon.info result = %s, want user=viewer role=read-only", env.Result)
	}

	// Non-admin roles get 403 on POST /api/shutdown.
	for name, tok := range map[string]string{"read-only": roTok, "operator": opTok, "service-account": saTok, "session-ro": loginOut.Token} {
		req, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/shutdown", nil)
		req.Header.Set("Authorization", "Bearer "+tok)
		r, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("shutdown (%s): %v", name, err)
		}
		_ = r.Body.Close()
		if r.StatusCode != http.StatusForbidden {
			t.Fatalf("POST /api/shutdown (%s) = %d, want 403", name, r.StatusCode)
		}
	}

	// Admin user token gets 202 Accepted on POST /api/shutdown.
	req, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/shutdown", nil)
	req.Header.Set("Authorization", "Bearer "+admTok)
	r, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("shutdown (admin): %v", err)
	}
	_ = r.Body.Close()
	if r.StatusCode != http.StatusAccepted {
		t.Fatalf("POST /api/shutdown (admin) = %d, want 202", r.StatusCode)
	}
}
