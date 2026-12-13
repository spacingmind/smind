package wsapi

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/treechannel"
	"github.com/spacingmind/smind/internal/workspace"
)

// routeServer is newTestWSServer with the API handle kept, so a test can set
// the Human-only route confidence floor.
func routeServer(t *testing.T, wm *workspace.Manager, db *store.Store, floor float64) *httptest.Server {
	t.Helper()
	api, err := New(wm, newTestAccountsRegistry(t), newTestRunner(wm), db, "tok")
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	t.Cleanup(api.Close)
	if floor > 0 {
		api.Runs.SetRouteConfidenceFloor(floor)
	}
	srv := httptest.NewServer(api.Handler)
	t.Cleanup(srv.Close)
	return srv
}

type routeStartResult struct {
	RunID    string `json:"runId"`
	Held     bool   `json:"held"`
	Question string `json:"question"`
}

func routeStart(t *testing.T, ws *websocket.Conn, id string, params map[string]any) (routeStartResult, *rpcError) {
	t.Helper()
	sendRequest(t, ws, id, "run.start", params)
	resp := readEnvelopeFor(t, ws, id, 15*time.Second)
	if resp.Error != nil {
		return routeStartResult{}, resp.Error
	}
	var out routeStartResult
	if err := json.Unmarshal(resp.Result, &out); err != nil {
		t.Fatalf("decode run.start: %v", err)
	}
	return out, nil
}

// routeTree builds sup -> child (a hanging fake agent) and returns both.
func routeTree(t *testing.T, wm *workspace.Manager) (sup, child store.Task) {
	t.Helper()
	sup = newTestTask(t, wm, "")
	child, err := wm.CreateTask(sup.WorkspaceID, nil, "coder", workspace.WithParentTask(sup.ID))
	if err != nil {
		t.Fatalf("CreateTask(child) error = %v", err)
	}
	return sup, child
}

// TestRoute_RecordedOnRun_ShownInTree: a run.start carrying route is
// persisted on the run row and shown on the task.tree node of its task; a
// start without route shows none.
func TestRoute_RecordedOnRun_ShownInTree(t *testing.T) {
	t.Parallel()
	wm, db := newTestWorkspaceManager(t)
	srv := routeServer(t, wm, db, 0)
	ws := dialWS(t, srv, "tok")
	sup, child := routeTree(t, wm)

	started, errObj := routeStart(t, ws, "s1", map[string]any{
		"taskId": child.ID, "provider": "glm", "prompt": "hi",
		"route": map[string]any{"profile": "peer-oc-beam", "reason": "small Go fix", "confidence": 0.8},
	})
	if errObj != nil {
		t.Fatalf("run.start: %v", errObj.Message)
	}
	if started.RunID == "" || started.Held {
		t.Fatalf("run.start = %+v, want a started run", started)
	}

	row, err := db.GetRun(started.RunID)
	if err != nil {
		t.Fatalf("GetRun: %v", err)
	}
	r, ok := store.DecodeRunRoute(row.Route)
	if !ok || r.Profile != "peer-oc-beam" || r.Reason != "small Go fix" || r.Confidence != 0.8 {
		t.Fatalf("stored route = %q (%+v, ok=%v), want peer-oc-beam / small Go fix / 0.8", row.Route, r, ok)
	}

	sendRequest(t, ws, "tree", "task.tree", map[string]any{"taskId": sup.ID})
	resp := readEnvelopeFor(t, ws, "tree", 10*time.Second)
	if resp.Error != nil {
		t.Fatalf("task.tree: %v", resp.Error.Message)
	}
	var tree struct {
		Nodes []struct {
			ID  int64 `json:"id"`
			Run struct {
				Route *struct {
					Profile    string  `json:"profile"`
					Reason     string  `json:"reason"`
					Confidence float64 `json:"confidence"`
				} `json:"route"`
			} `json:"run"`
		} `json:"nodes"`
	}
	if err := json.Unmarshal(resp.Result, &tree); err != nil {
		t.Fatalf("decode task.tree: %v", err)
	}
	var seen bool
	for _, n := range tree.Nodes {
		switch n.ID {
		case child.ID:
			seen = true
			if n.Run.Route == nil || n.Run.Route.Profile != "peer-oc-beam" || n.Run.Route.Reason != "small Go fix" || n.Run.Route.Confidence != 0.8 {
				t.Fatalf("child node run.route = %+v, want the recorded route", n.Run.Route)
			}
		case sup.ID:
			if n.Run.Route != nil {
				t.Fatalf("supervisor node run.route = %+v, want none", n.Run.Route)
			}
		}
	}
	if !seen {
		t.Fatalf("child %d not in tree %+v", child.ID, tree.Nodes)
	}
}

// TestRoute_InvalidRoute_Rejected: confidence outside [0,1] or an empty
// profile is refused before anything starts.
func TestRoute_InvalidRoute_Rejected(t *testing.T) {
	t.Parallel()
	wm, db := newTestWorkspaceManager(t)
	srv := routeServer(t, wm, db, 0)
	ws := dialWS(t, srv, "tok")
	_, child := routeTree(t, wm)
	for i, route := range []map[string]any{
		{"profile": "p", "confidence": 1.5},
		{"profile": "p", "confidence": -0.1},
		{"profile": "", "confidence": 0.5},
	} {
		_, errObj := routeStart(t, ws, "bad"+string(rune('a'+i)), map[string]any{"taskId": child.ID, "provider": "glm", "prompt": "hi", "route": route})
		if errObj == nil {
			t.Fatalf("route %v accepted, want a validation error", route)
		}
	}
}

// TestRoute_BelowFloor_QueuesQuestionNotStart: with a floor set, a route
// below it does not start the child; a question is posted to the tree for the
// parent. A route at or above the floor, and a start with no route, still
// start.
func TestRoute_BelowFloor_QueuesQuestionNotStart(t *testing.T) {
	t.Parallel()
	wm, db := newTestWorkspaceManager(t)
	srv := routeServer(t, wm, db, 0.7)
	ws := dialWS(t, srv, "tok")
	sup, child := routeTree(t, wm)

	held, errObj := routeStart(t, ws, "low", map[string]any{
		"taskId": child.ID, "provider": "glm", "prompt": "hi",
		"route": map[string]any{"profile": "peer-oc-beam", "reason": "unsure", "confidence": 0.4},
	})
	if errObj != nil {
		t.Fatalf("run.start: %v", errObj.Message)
	}
	if !held.Held || held.RunID != "" || held.Question == "" {
		t.Fatalf("run.start = %+v, want held with a question and no run", held)
	}
	rows, err := db.ListRunsByTask(child.ID, 10)
	if err != nil {
		t.Fatalf("ListRunsByTask: %v", err)
	}
	if len(rows) != 0 {
		t.Fatalf("child has %d runs, want none started below the floor", len(rows))
	}

	res, err := treechannel.Read(t.Context(), db.DB(), sup.ID, 0, 0)
	if err != nil {
		t.Fatalf("tree read: %v", err)
	}
	var found bool
	for _, p := range res.Posts {
		if strings.Contains(p.Body, "peer-oc-beam") && strings.Contains(p.Body, "0.4") && p.Mention == sup.ID {
			found = true
		}
	}
	if !found {
		t.Fatalf("no question post mentioning the parent in %+v", res.Posts)
	}

	// At the floor and without a route: the child starts.
	ok, errObj := routeStart(t, ws, "ok", map[string]any{
		"taskId": child.ID, "provider": "glm", "prompt": "hi",
		"route": map[string]any{"profile": "peer-oc-beam", "reason": "sure", "confidence": 0.7},
	})
	if errObj != nil || ok.RunID == "" || ok.Held {
		t.Fatalf("at-floor start = %+v err=%v, want a started run", ok, errObj)
	}
}

// TestRoute_FloorOff_StartsLowConfidence: the floor is off by default, so a
// low-confidence route is only recorded.
func TestRoute_FloorOff_StartsLowConfidence(t *testing.T) {
	t.Parallel()
	wm, db := newTestWorkspaceManager(t)
	srv := routeServer(t, wm, db, 0)
	ws := dialWS(t, srv, "tok")
	_, child := routeTree(t, wm)
	got, errObj := routeStart(t, ws, "low", map[string]any{
		"taskId": child.ID, "provider": "glm", "prompt": "hi",
		"route": map[string]any{"profile": "p", "confidence": 0.01},
	})
	if errObj != nil || got.RunID == "" || got.Held {
		t.Fatalf("start = %+v err=%v, want a started run with the floor off", got, errObj)
	}
}

// TestRunStart_AgentExchangeCap_CountsHumanSourcedSend: an identified agent's
// send counts against the parent/child exchange cap whatever source it
// claims (a profile-based task_send rides as source=human) (#1282).
func TestRunStart_AgentExchangeCap_CountsHumanSourcedSend(t *testing.T) {
	t.Parallel()
	wm, db := newTestWorkspaceManager(t)
	api, err := New(wm, newTestAccountsRegistry(t), newTestRunner(wm), db, "tok")
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	t.Cleanup(api.Close)
	api.Runs.SetMaxParentChildExchanges(1)
	sup, child := routeTree(t, wm)
	rc := &requestContext{runScoped: true, ident: runIdentity{runID: "r", taskID: sup.ID, chatID: 1}}
	raw, _ := json.Marshal(map[string]any{"taskId": child.ID, "provider": "glm", "prompt": "hi", "source": "human"})

	// A refused send (unknown profile) gives its exchange back, however often.
	bad, _ := json.Marshal(map[string]any{"taskId": child.ID, "provider": "glm", "prompt": "hi", "source": "human", "profileId": -1})
	for i := 0; i < 3; i++ {
		if _, err := api.hs["run.start"](context.Background(), rc, bad); err == nil || strings.Contains(err.Error(), "exchange cap") {
			t.Fatalf("refused send %d = %v, want a profile error, never the cap", i, err)
		}
	}

	_, err1 := api.hs["run.start"](context.Background(), rc, raw)
	if err1 != nil && strings.Contains(err1.Error(), "exchange cap") {
		t.Fatalf("first send hit the cap: %v", err1)
	}
	_, err2 := api.hs["run.start"](context.Background(), rc, raw)
	if err2 == nil || !strings.Contains(err2.Error(), "exchange cap") {
		t.Fatalf("second send = %v, want the exchange cap refusal", err2)
	}
}
