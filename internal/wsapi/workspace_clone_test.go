package wsapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/permpolicy"
	"github.com/spacingmind/smind/internal/plugins/host"
	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/workspace"
)

func TestWorkspaceClone_AuthScope(t *testing.T) {
	t.Setenv("SMIND_HOME", t.TempDir())
	api, _ := newCloseTestAPI(t)
	for _, method := range []string{"workspace.clone", "workspace.clone.cancel"} {
		if !slices.Contains(permpolicy.HumanOnlyRPCs, method) {
			t.Errorf("missing human-only policy %s", method)
		}
		if slices.Contains(RunScopedMethods, method) {
			t.Errorf("run-scoped %s", method)
		}
		for _, kind := range []string{"run", "pairing", "pending", "approved"} {
			t.Run(method+"/"+kind, func(t *testing.T) {
				server, client := newPipeTransportPair()
				defer server.Close()
				defer client.Close()
				c := newConn(server, api.hs)
				c.local = true
				if kind == "run" {
					c.runScoped = true
				} else {
					c.host = &hostPrincipal{kind: kind}
				}
				raw := json.RawMessage(`{"id":"unknown","url":"owner/repo","parent":"/never","name":"repo"}`)
				done := make(chan struct{})
				go func() {
					defer close(done)
					c.dispatch(context.Background(), envelope{ID: "auth", Method: method, Params: raw})
				}()
				timer := time.AfterFunc(5*time.Second, func() { _ = server.Close() })
				defer timer.Stop()
				b, e := client.Receive()
				if e != nil {
					t.Fatal(e)
				}
				<-done
				var response envelope
				if e = json.Unmarshal(b, &response); e != nil {
					t.Fatal(e)
				}
				if response.Error == nil || response.Error.Code != codeForbidden {
					t.Fatalf("accepted: %s", b)
				}
			})
		}
		sess := &pluginSession{caps: map[string]bool{CapTasksRead: true, CapTasksWrite: true, CapEventsObserve: true, CapMcpRead: true, CapProfilesRead: true}}
		_, e := sess.Request(context.Background(), method, json.RawMessage(`{"id":"unknown"}`))
		if e == nil || e.Code != host.ErrCodeForbidden || !strings.Contains(e.Message, "never available") {
			t.Fatalf("plugin accepted %s: %v", method, e)
		}
	}
}
func cloneStart(t *testing.T, ec *eventConn, requestID string) string {
	t.Helper()
	sendRequest(t, ec.ws, requestID, "workspace.clone", map[string]any{"url": "owner/repo", "parent": t.TempDir(), "name": "project"})
	response := ec.nextResponse(requestID, 5*time.Second)
	if response.Error != nil {
		t.Fatal(response.Error)
	}
	var p struct {
		ID string `json:"id"`
	}
	if e := json.Unmarshal(response.Result, &p); e != nil || p.ID == "" {
		t.Fatalf("bad start: %s", response.Result)
	}
	return p.ID
}
func cloneCancel(t *testing.T, ec *eventConn, id string, want bool) {
	t.Helper()
	requestID := "cancel-" + id
	sendRequest(t, ec.ws, requestID, "workspace.clone.cancel", map[string]string{"id": id})
	response := ec.nextResponse(requestID, 5*time.Second)
	if response.Error != nil {
		t.Fatal(response.Error)
	}
	var p struct {
		Cancelled bool `json:"cancelled"`
	}
	if e := json.Unmarshal(response.Result, &p); e != nil || p.Cancelled != want {
		t.Fatalf("cancel=%s want %v", response.Result, want)
	}
}
func cloneTerminal(t *testing.T, ec *eventConn, id, topic string) map[string]any {
	t.Helper()
	event := ec.nextEvent(5 * time.Second)
	if event.Topic != topic {
		t.Fatalf("event=%+v want %s", event, topic)
	}
	var p map[string]any
	decodePayload(t, event, &p)
	if p["id"] != id {
		t.Fatalf("payload %+v expected id %s", p, id)
	}
	return p
}
func cloneActiveCount(h *cloneHost) int { h.mu.Lock(); defer h.mu.Unlock(); return len(h.operations) }

func TestWorkspaceClone_EventsAndCancel(t *testing.T) {
	t.Run("cancel-before-start-response", func(t *testing.T) {
		h := &cloneHost{operations: make(map[string]*cloneOperation)}
		var called atomic.Bool
		h.clone = func(context.Context, workspace.CloneRequest, func(string)) (store.Workspace, error) {
			called.Store(true)
			return store.Workspace{}, nil
		}
		c := &conn{eventsSub: newSubscriber()}
		rc := &requestContext{conn: c, connectionContext: context.Background()}
		result, err := h.start(context.Background(), rc, json.RawMessage(`{"url":"owner/repo","parent":"/unused","name":"repo"}`))
		if err != nil {
			t.Fatal(err)
		}
		id := result.(map[string]string)["id"]
		raw, _ := json.Marshal(map[string]string{"id": id})
		response, err := h.cancel(context.Background(), rc, raw)
		if err != nil || !response.(map[string]bool)["cancelled"] {
			t.Fatalf("cancel %v %v", response, err)
		}
		h.close()
		if called.Load() {
			t.Fatal("cancelled operation executed")
		}
		event, _, ok := c.eventsSub.next()
		if !ok || event.Topic != TopicWorkspaceCloneFailed {
			t.Fatalf("missing early cancellation terminal: %+v", event)
		}
		payload := event.Payload.(map[string]any)
		if payload["id"] != id || payload["cancelled"] != true {
			t.Fatal(payload)
		}
		if _, _, ok = c.eventsSub.next(); ok {
			t.Fatal("duplicate terminal")
		}
	})
	t.Run("immediate-success-subscription-and-no-terminal-loss", func(t *testing.T) {
		t.Setenv("SMIND_HOME", t.TempDir())
		api, srv := newCloseTestAPI(t)
		api.clones.clone = func(_ context.Context, r workspace.CloneRequest, progress func(string)) (store.Workspace, error) {
			progress("Cloning repository…\n")
			return store.Workspace{ID: 42, Title: "Cloned", Vcs: store.VcsGit}, nil
		}
		owner := newEventConn(t, dialWS(t, srv, "tok"))
		other := newEventConn(t, dialWS(t, srv, "tok"))
		other.subscribe("sub", cloneTopics...)
		for i := range 10 {
			id := cloneStart(t, owner, fmt.Sprint("start", i))
			p := cloneTerminal(t, owner, id, TopicWorkspaceCloneProgress)
			if p["output"] != "Cloning repository…\n" {
				t.Fatal(p)
			}
			p = cloneTerminal(t, owner, id, TopicWorkspaceCloneDone)
			if p["workspace"].(map[string]any)["ID"] != float64(42) {
				t.Fatal(p)
			}
			cloneCancel(t, owner, id, false)
		}
		if n := cloneActiveCount(api.clones); n != 0 {
			t.Fatalf("retained %d completed ops", n)
		}
		other.expectNoEvent(50 * time.Millisecond)
		owner.expectNoEvent(50 * time.Millisecond)
	})
	t.Run("cancel-owned-operation-only", func(t *testing.T) {
		t.Setenv("SMIND_HOME", t.TempDir())
		api, srv := newCloseTestAPI(t)
		started := make(chan struct{}, 2)
		api.clones.clone = func(ctx context.Context, _ workspace.CloneRequest, _ func(string)) (store.Workspace, error) {
			started <- struct{}{}
			<-ctx.Done()
			return store.Workspace{}, ctx.Err()
		}
		owner := newEventConn(t, dialWS(t, srv, "tok"))
		other := newEventConn(t, dialWS(t, srv, "tok"))
		id := cloneStart(t, owner, "start")
		<-started
		second := cloneStart(t, other, "start2")
		<-started
		cloneCancel(t, other, id, false)
		cloneCancel(t, owner, "unknown", false)
		cloneCancel(t, owner, id, true)
		p := cloneTerminal(t, owner, id, TopicWorkspaceCloneFailed)
		if p["cancelled"] != true || p["workspace"] != nil {
			t.Fatal(p)
		}
		cloneCancel(t, owner, id, false)
		if n := cloneActiveCount(api.clones); n != 1 {
			t.Fatalf("cancel affected other operation: %d", n)
		}
		cloneCancel(t, other, second, true)
		cloneTerminal(t, other, second, TopicWorkspaceCloneFailed)
	})
	t.Run("failure-redaction-and-panic", func(t *testing.T) {
		t.Setenv("SMIND_HOME", t.TempDir())
		api, srv := newCloseTestAPI(t)
		var calls atomic.Int32
		api.clones.clone = func(context.Context, workspace.CloneRequest, func(string)) (store.Workspace, error) {
			switch calls.Add(1) {
			case 1:
				return store.Workspace{}, errors.New("secret-token")
			case 2:
				panic("secret-token")
			case 3:
				return store.Workspace{}, fmt.Errorf("%w: /secret/path/exists", workspace.ErrCloneDestinationExists)
			default:
				return store.Workspace{}, workspace.ErrCloneEmptyRepo
			}
		}
		ec := newEventConn(t, dialWS(t, srv, "tok"))
		for i := range 4 {
			id := cloneStart(t, ec, fmt.Sprint("failure", i))
			p := cloneTerminal(t, ec, id, TopicWorkspaceCloneFailed)
			if strings.Contains(fmt.Sprint(p), "secret-token") || strings.Contains(fmt.Sprint(p), "/secret/path") || p["workspace"] != nil {
				t.Fatal(p)
			}
			if i == 2 && !strings.Contains(fmt.Sprint(p["error"]), "already exists") {
				t.Fatalf("expected existing-destination guidance, got %v", p)
			}
			if i == 3 && !strings.Contains(fmt.Sprint(p["error"]), "no commits or default branch") {
				t.Fatalf("expected empty-repo guidance, got %v", p)
			}
		}
	})
	t.Run("disconnect-and-close-drain", func(t *testing.T) {
		t.Setenv("SMIND_HOME", t.TempDir())
		api, srv := newCloseTestAPI(t)
		entered := make(chan struct{}, 2)
		finished := make(chan struct{}, 2)
		api.clones.clone = func(ctx context.Context, _ workspace.CloneRequest, _ func(string)) (store.Workspace, error) {
			entered <- struct{}{}
			<-ctx.Done()
			finished <- struct{}{}
			return store.Workspace{}, ctx.Err()
		}
		ec := newEventConn(t, dialWS(t, srv, "tok"))
		cloneStart(t, ec, "disconnect")
		<-entered
		_ = ec.ws.Close()
		select {
		case <-finished:
		case <-time.After(5 * time.Second):
			t.Fatal("disconnect did not cancel")
		}
		ec = newEventConn(t, dialWS(t, srv, "tok"))
		cloneStart(t, ec, "shutdown")
		<-entered
		api.clones.close()
		select {
		case <-finished:
		default:
			t.Fatal("Close did not drain worker")
		}
		if n := cloneActiveCount(api.clones); n != 0 {
			t.Fatalf("leaked %d ops", n)
		}
		sendRequest(t, ec.ws, "late", "workspace.clone", map[string]string{"url": "owner/repo", "parent": t.TempDir(), "name": "project"})
		if r := ec.nextResponse("late", 5*time.Second); r.Error == nil {
			t.Fatal("accepted clone after Close")
		}
	})
	t.Run("strict-no-token-no-fleet-and-active-limit", func(t *testing.T) {
		t.Setenv("SMIND_HOME", t.TempDir())
		api, srv := newCloseTestAPI(t)
		api.clones.clone = func(ctx context.Context, _ workspace.CloneRequest, _ func(string)) (store.Workspace, error) {
			<-ctx.Done()
			return store.Workspace{}, ctx.Err()
		}
		ec := newEventConn(t, dialWS(t, srv, "tok"))
		for _, field := range []string{"token", "host", "accountId"} {
			sendRequest(t, ec.ws, field, "workspace.clone", map[string]any{"url": "owner/repo", "parent": t.TempDir(), "name": "repo", field: "forbidden"})
			if r := ec.nextResponse(field, 5*time.Second); r.Error == nil {
				t.Fatalf("accepted field %s", field)
			}
		}
		for i := range 4 {
			cloneStart(t, ec, fmt.Sprint("active", i))
		}
		sendRequest(t, ec.ws, "limit", "workspace.clone", map[string]string{"url": "owner/repo", "parent": t.TempDir(), "name": "repo"})
		if r := ec.nextResponse("limit", 5*time.Second); r.Error == nil {
			t.Fatal("unbounded active operations")
		}
		api.clones.close()
	})
	t.Run("terminal-event-survives-queue-overflow", func(t *testing.T) {
		s := newSubscriber()
		s.subscribe(append([]string{TopicTaskStatus}, cloneTopics...))
		s.offer(Event{Topic: TopicWorkspaceCloneDone, Payload: map[string]any{"id": "op-keep"}})
		for i := range subscriberQueueCap + 50 {
			s.offer(Event{Topic: TopicTaskStatus, Payload: map[string]any{"n": i}})
		}
		found := false
		for {
			ev, _, ok := s.next()
			if !ok {
				break
			}
			if ev.Topic == TopicWorkspaceCloneDone {
				found = true
			}
		}
		if !found {
			t.Fatal("terminal clone event was evicted under queue overflow")
		}
	})
}
