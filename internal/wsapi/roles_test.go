package wsapi

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"github.com/spacingmind/smind/internal/accounts"
	"github.com/spacingmind/smind/internal/auth"
	"github.com/spacingmind/smind/internal/permpolicy"
	"github.com/spacingmind/smind/internal/runs"
	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/testutil"
)

// TestRoleTable_CoversAllHandlers guarantees every registered wsapi handler is
// explicitly classified in methodAccessTable and unknown methods fail closed.
func TestRoleTable_CoversAllHandlers(t *testing.T) {
	t.Parallel()
	wm, db := newTestWorkspaceManager(t)
	api, err := New(wm, accounts.New(db), newTestRunner(wm), db, "tok")
	if err != nil {
		t.Fatalf("wsapi.New: %v", err)
	}
	defer api.Close()

	for m := range api.hs {
		if _, ok := methodAccessTable[m]; !ok {
			t.Errorf("wsapi handler %q is missing from methodAccessTable in internal/wsapi/roles.go", m)
		}
	}
	// Unknown methods must fail closed to admin.
	for _, r := range []auth.Role{auth.RoleReadOnly, auth.RoleOperator, auth.RoleServiceAccount} {
		if err := CheckMethodRole(r, "unknown.futureMethod"); err == nil {
			t.Errorf("CheckMethodRole(%q, unknown.futureMethod) = nil, want fail-closed error", r)
		}
	}
	if err := CheckMethodRole(auth.RoleAdmin, "unknown.futureMethod"); err != nil {
		t.Errorf("CheckMethodRole(admin, unknown.futureMethod) = %v, want nil", err)
	}
}

type roleTestEnv struct {
	t      *testing.T
	api    *API
	db     *store.Store
	srv    *httptest.Server
	wsID   int64
	taskID int64
}

func newRoleTestEnv(t *testing.T, rolesEnabled bool) *roleTestEnv {
	t.Helper()
	testutil.Integration(t)

	wm, db := newTestWorkspaceManager(t)
	task := newTestTask(t, wm, "permission")
	runner := newTestRunner(wm)
	api, err := New(wm, accounts.New(db), runner, db, "daemon-tok")
	if err != nil {
		t.Fatalf("wsapi.New: %v", err)
	}
	t.Cleanup(api.Close)

	// Attach a policy engine with audit backing so human approval outcomes are
	// written to permission_policy_audit and can be asserted for actor attribution.
	polPath := filepath.Join(t.TempDir(), "policy.yaml")
	if err := os.WriteFile(polPath, []byte("version: 1\nrules: []\n"), 0o600); err != nil {
		t.Fatalf("write policy.yaml: %v", err)
	}
	eng := permpolicy.NewEngine(permpolicy.Options{
		Path:    polPath,
		Enabled: func() bool { return true },
		Audit:   db,
	})
	api.Runs.SetPolicyEngine(eng)

	tokens := map[string]auth.Principal{
		"tok-ro":  {Name: "viewer", Role: auth.RoleReadOnly},
		"tok-op":  {Name: "alice", Role: auth.RoleOperator},
		"tok-adm": {Name: "boss", Role: auth.RoleAdmin},
		"tok-sa":  {Name: "ci-bot", Role: auth.RoleServiceAccount},
	}
	api.SetRolesEnabled(rolesEnabled)
	if rolesEnabled {
		api.SetAuthorizerWithPrincipal(func(r *http.Request) (auth.Principal, bool) {
			if h := r.Header.Get("Authorization"); strings.HasPrefix(h, "Bearer ") {
				if p, ok := tokens[strings.TrimPrefix(h, "Bearer ")]; ok {
					return p, true
				}
			}
			return auth.Principal{}, false
		})
	}

	srv := httptest.NewServer(api.Handler)
	t.Cleanup(srv.Close)

	return &roleTestEnv{
		t:      t,
		api:    api,
		db:     db,
		srv:    srv,
		wsID:   task.WorkspaceID,
		taskID: task.ID,
	}
}

func (e *roleTestEnv) dial(token string) *websocket.Conn {
	e.t.Helper()
	wsURL := "ws" + strings.TrimPrefix(e.srv.URL, "http")
	hdr := http.Header{}
	if token != "" {
		if e.api.rolesEnabled {
			hdr.Set("Authorization", "Bearer "+token)
		} else {
			wsURL += "?token=" + token
		}
	}
	c, _, err := websocket.DefaultDialer.Dial(wsURL, hdr)
	if err != nil {
		e.t.Fatalf("dial(%q): %v", token, err)
	}
	e.t.Cleanup(func() { _ = c.Close() })
	return c
}

func callRoleWS(t *testing.T, c *websocket.Conn, id, method string, params any) envelope {
	t.Helper()
	sendRequest(t, c, id, method, params)
	return readEnvelopeFor(t, c, id, 5*time.Second)
}

func waitPermissionPrompt(t *testing.T, starter *websocket.Conn, reqID string) (runID, permReqID string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		env := readEnvelopeFor(t, starter, reqID, time.Until(deadline))
		if env.Event == "permission_request" {
			var req permissionRequestParams
			if err := json.Unmarshal(env.Params, &req); err != nil {
				t.Fatalf("decode permission_request: %v", err)
			}
			listResp := callRoleWS(t, starter, reqID+"-list", "run.list", nil)
			if listResp.Error != nil {
				t.Fatalf("run.list error = %v", listResp.Error)
			}
			var summaries []runs.RunSummary
			if err := json.Unmarshal(listResp.Result, &summaries); err != nil || len(summaries) == 0 {
				t.Fatalf("run.list = %+v, err=%v", summaries, err)
			}
			return summaries[0].ID, req.RequestID
		}
	}
	t.Fatal("timed out waiting for permission_request")
	return "", ""
}

// TestRoles_ReadOnly_CannotApproveOrSend is the named scenario from Issue #1299:
// a read-only user can list/read tasks, cannot send prompts or start runs,
// cannot approve/deny permissions, and cannot administer daemon settings.
func TestRoles_ReadOnly_CannotApproveOrSend(t *testing.T) {
	e := newRoleTestEnv(t, true)
	ro := e.dial("tok-ro")
	op := e.dial("tok-op")

	// Read-only can call read methods and sees its own user/role in daemon.info.
	infoResp := callRoleWS(t, ro, "info", "daemon.info", nil)
	if infoResp.Error != nil {
		t.Fatalf("daemon.info error = %v", infoResp.Error)
	}
	var info DaemonInfo
	if err := json.Unmarshal(infoResp.Result, &info); err != nil {
		t.Fatalf("unmarshal daemon.info: %v", err)
	}
	if info.User != "viewer" || info.Role != string(auth.RoleReadOnly) {
		t.Fatalf("daemon.info user/role = %q/%q, want viewer/read-only", info.User, info.Role)
	}

	if resp := callRoleWS(t, ro, "list", "task.list", map[string]any{"workspaceId": e.wsID}); resp.Error != nil {
		t.Fatalf("read-only task.list failed: %v", resp.Error)
	}

	// Read-only cannot send prompts, start runs, or administer config.
	for _, tc := range []struct {
		id     string
		method string
		params any
	}{
		{"start", "run.start", map[string]any{"taskId": e.taskID, "provider": "glm", "prompt": "hi"}},
		{"prompt", "task.prompt", map[string]any{"taskId": e.taskID, "provider": "glm", "prompt": "hi"}},
		{"cfgset", "config.set", map[string]any{"key": "plugins.enabled", "value": true}},
	} {
		resp := callRoleWS(t, ro, tc.id, tc.method, tc.params)
		if resp.Error == nil || resp.Error.Code != codeForbidden {
			t.Fatalf("read-only %s = %+v, want forbidden error", tc.method, resp.Error)
		}
	}

	// Start a run as operator that parks on a permission request, then verify
	// read-only cannot approve or answer it.
	sendRequest(t, op, "op-prompt", "task.prompt", map[string]any{
		"taskId": e.taskID, "provider": "glm", "prompt": "needs approval",
	})
	runID, permReqID := waitPermissionPrompt(t, op, "op-prompt")

	for _, m := range []string{"run.respondPermission", "run.answerPermission"} {
		resp := callRoleWS(t, ro, "ro-"+m, m, map[string]any{
			"runId": runID, "requestId": permReqID, "optionId": "allow-1",
		})
		if resp.Error == nil || resp.Error.Code != codeForbidden {
			t.Fatalf("read-only %s = %+v, want forbidden error", m, resp.Error)
		}
	}

	// Clean up by approving as operator so the run finishes cleanly.
	op2 := e.dial("tok-op")
	if resp := callRoleWS(t, op2, "op-approve", "run.respondPermission", map[string]any{
		"runId": runID, "requestId": permReqID, "optionId": "allow-1",
	}); resp.Error != nil {
		t.Fatalf("operator approve cleanup failed: %v", resp.Error)
	}
}

// TestRoles_Operator_CanRunNotAdminister is the named scenario from Issue #1299:
// an operator can create tasks, run agents, and approve permissions (with the
// approval attributed to the operator), but cannot call admin RPCs.
func TestRoles_Operator_CanRunNotAdminister(t *testing.T) {
	e := newRoleTestEnv(t, true)
	op := e.dial("tok-op")
	op2 := e.dial("tok-op")

	// Operator can start a run and approve a pending permission.
	sendRequest(t, op, "op-prompt", "task.prompt", map[string]any{
		"taskId": e.taskID, "provider": "glm", "prompt": "do work",
	})
	runID, permReqID := waitPermissionPrompt(t, op, "op-prompt")

	// Operator can approve the permission, and it is attributed to user:alice.
	if resp := callRoleWS(t, op2, "approve", "run.respondPermission", map[string]any{
		"runId": runID, "requestId": permReqID, "optionId": "allow-1",
	}); resp.Error != nil {
		t.Fatalf("operator run.respondPermission failed: %v", resp.Error)
	}

	// Verify permission_resolved on the live stream carries actor = "user:alice".
	resolvedEnv := readEnvelopeFor(t, op, "op-prompt", 5*time.Second)
	if resolvedEnv.Event != "permission_resolved" {
		t.Fatalf("expected permission_resolved event, got %+v", resolvedEnv)
	}
	var resolved permissionResolvedParams
	if err := json.Unmarshal(resolvedEnv.Params, &resolved); err != nil {
		t.Fatalf("decode permission_resolved: %v", err)
	}
	if resolved.Actor != "user:alice" {
		t.Fatalf("permission_resolved Actor = %q, want user:alice", resolved.Actor)
	}

	// Verify permission_policy_audit also recorded actor = "user:alice".
	deadline := time.Now().Add(5 * time.Second)
	var rows []store.PolicyAuditRow
	for time.Now().Before(deadline) {
		var err error
		rows, err = e.db.ListPolicyAudit(store.PolicyAuditFilter{TaskID: e.taskID, Decision: permpolicy.OutcomeHumanAllow})
		if err != nil {
			t.Fatalf("ListPolicyAudit: %v", err)
		}
		if len(rows) > 0 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if len(rows) == 0 || rows[0].Actor != "user:alice" {
		t.Fatalf("permission_policy_audit rows = %+v, want Actor=user:alice", rows)
	}

	// Operator cannot administer the daemon.
	for _, m := range []string{"config.set", "config.reload", "daemon.setPassword", "account.add", "provider.setSecret", "workspace.policy.set", "workspace.delete"} {
		resp := callRoleWS(t, op2, "adm-"+m, m, map[string]any{})
		if resp.Error == nil || resp.Error.Code != codeForbidden {
			t.Fatalf("operator %s = %+v, want forbidden error", m, resp.Error)
		}
	}
}

// TestRoles_ServiceAccount_CanRunNotApproveOrAdminister verifies that the
// service-account role can trigger runs/tasks but can never approve permissions
// or administer the daemon.
func TestRoles_ServiceAccount_CanRunNotApproveOrAdminister(t *testing.T) {
	e := newRoleTestEnv(t, true)
	sa := e.dial("tok-sa")
	sa2 := e.dial("tok-sa")
	op := e.dial("tok-op")

	sendRequest(t, sa, "sa-prompt", "task.prompt", map[string]any{
		"taskId": e.taskID, "provider": "glm", "prompt": "automated job",
	})
	runID, permReqID := waitPermissionPrompt(t, sa, "sa-prompt")

	for _, m := range []string{"run.respondPermission", "run.answerPermission", "run.answerQuestion", "config.set", "daemon.setPassword"} {
		resp := callRoleWS(t, sa2, "sa-"+m, m, map[string]any{
			"runId": runID, "requestId": permReqID, "optionId": "allow-1",
		})
		if resp.Error == nil || resp.Error.Code != codeForbidden {
			t.Fatalf("service-account %s = %+v, want forbidden error", m, resp.Error)
		}
	}

	// Operator resolves the pending permission so the run exits cleanly.
	if resp := callRoleWS(t, op, "op-approve", "run.respondPermission", map[string]any{
		"runId": runID, "requestId": permReqID, "optionId": "allow-1",
	}); resp.Error != nil {
		t.Fatalf("operator approve failed: %v", resp.Error)
	}
}

// TestRoles_Off_SingleUserUnchanged is the named scenario from Issue #1299:
// with roles disabled (the default), single-user behaviour is completely unchanged.
func TestRoles_Off_SingleUserUnchanged(t *testing.T) {
	e := newRoleTestEnv(t, false)
	c := e.dial("daemon-tok")
	c2 := e.dial("daemon-tok")

	// daemon.info omits user and role.
	infoResp := callRoleWS(t, c, "info", "daemon.info", nil)
	if infoResp.Error != nil {
		t.Fatalf("daemon.info error = %v", infoResp.Error)
	}
	var info DaemonInfo
	_ = json.Unmarshal(infoResp.Result, &info)
	if info.User != "" || info.Role != "" {
		t.Fatalf("roles off: daemon.info user/role = %q/%q, want empty", info.User, info.Role)
	}

	// Normal prompt, permission approval, and admin-level calls all work without a user principal.
	sendRequest(t, c, "p1", "task.prompt", map[string]any{
		"taskId": e.taskID, "provider": "glm", "prompt": "single user",
	})
	runID, permReqID := waitPermissionPrompt(t, c, "p1")

	if resp := callRoleWS(t, c2, "approve", "run.respondPermission", map[string]any{
		"runId": runID, "requestId": permReqID, "optionId": "allow-1",
	}); resp.Error != nil {
		t.Fatalf("roles off run.respondPermission failed: %v", resp.Error)
	}

	resolvedEnv := readEnvelopeFor(t, c, "p1", 5*time.Second)
	if resolvedEnv.Event != "permission_resolved" {
		t.Fatalf("roles off: expected permission_resolved, got %+v", resolvedEnv)
	}
	var resolved permissionResolvedParams
	_ = json.Unmarshal(resolvedEnv.Params, &resolved)
	if resolved.Actor != "" {
		t.Fatalf("roles off: permission_resolved Actor = %q, want empty", resolved.Actor)
	}

	// Admin RPC does not return role-forbidden when roles are off.
	reloadResp := callRoleWS(t, c2, "reload", "config.reload", nil)
	if reloadResp.Error != nil && reloadResp.Error.Code == codeForbidden {
		t.Fatalf("roles off: config.reload returned forbidden: %v", reloadResp.Error)
	}

	// inboxActor still returns "local" when roles are off.
	if got := inboxActor(&requestContext{local: true}); got != "local" {
		t.Fatalf("inboxActor(local, roles off) = %q, want local", got)
	}
	// CheckMethodRole returns a coded forbidden error.
	var ce *rpcCodeError
	if err := CheckMethodRole(auth.RoleReadOnly, "run.start"); !errors.As(err, &ce) || ce.code != codeForbidden {
		t.Fatalf("CheckMethodRole(read-only, run.start) = %v, want codeForbidden", err)
	}
}
