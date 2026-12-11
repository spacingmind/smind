package wsapi

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/events"
	"github.com/spacingmind/smind/internal/steward"
	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/workspace"
)

func inboxEnv(t *testing.T) (*identEnv, string) {
	t.Helper()
	e := newIdentEnv(t, "hang")
	since := time.Unix(1_700_000_000, 0)
	e.api.SetStalledSource(func() map[int64]time.Time { return map[int64]time.Time{e.seatTask.ID: since} })
	return e, "stall:" + itoa64(e.seatTask.ID) + ":" + itoa64(since.Unix())
}

func itoa64(n int64) string {
	const digits = "0123456789"
	if n == 0 {
		return "0"
	}
	var b []byte
	for ; n > 0; n /= 10 {
		b = append([]byte{digits[n%10]}, b...)
	}
	return string(b)
}

func TestInboxReads_OpenOverRelay(t *testing.T) {
	t.Parallel()
	e, key := inboxEnv(t)
	relay := &requestContext{local: false}
	raw, err := budgetCall(t, e.api, relay, "inbox.list", map[string]any{})
	if err != nil || !strings.Contains(string(raw), key) {
		t.Fatalf("relay inbox.list = %s, %v", raw, err)
	}
	raw, err = budgetCall(t, e.api, relay, "inbox.count", map[string]any{})
	if err != nil || !strings.Contains(string(raw), `"total":1`) {
		t.Fatalf("relay inbox.count = %s, %v", raw, err)
	}
}

func TestInboxSetters_AllowedOverRelay(t *testing.T) {
	t.Parallel()
	e, key := inboxEnv(t)
	relay := &requestContext{local: false, deviceID: "dev1"}
	if _, err := budgetCall(t, e.api, relay, "inbox.seen", map[string]any{"keys": []string{key}}); err != nil {
		t.Fatalf("seen over relay: %v", err)
	}
	until := time.Now().Add(time.Hour).UTC().Format(time.RFC3339)
	if _, err := budgetCall(t, e.api, relay, "inbox.snooze", map[string]any{"keys": []string{key}, "until": until}); err != nil {
		t.Fatalf("snooze over relay: %v", err)
	}
	if _, err := budgetCall(t, e.api, relay, "inbox.resolve", map[string]any{"keys": []string{key}}); err != nil {
		t.Fatalf("resolve over relay: %v", err)
	}
	st, _ := e.db.ListInboxStates()
	if len(st) != 1 || st[0].State != "resolved" || st[0].Actor != "device:dev1" {
		t.Fatalf("states = %+v", st)
	}
}

func TestInboxSetters_RefusedForRunScoped(t *testing.T) {
	t.Parallel()
	e, key := inboxEnv(t)
	agent := &requestContext{runScoped: true, ident: runIdentity{runID: e.runID, taskID: e.seatTask.ID}}
	until := time.Now().Add(time.Hour).UTC().Format(time.RFC3339)
	for _, m := range inboxSetters {
		_, err := budgetCall(t, e.api, agent, m, map[string]any{"keys": []string{key}, "until": until})
		wantErrCode(t, err, codeForbidden)
	}
	for _, m := range inboxMethods { // reads too: the inbox is the Human's console
		_, err := budgetCall(t, e.api, agent, m, map[string]any{})
		wantErrCode(t, err, codeForbidden)
	}
	// an identified connection never reaches a handler: not in RunScopedMethods
	ws := e.identified(t)
	for _, m := range inboxMethods {
		wantForbidden(t, callWS(t, ws, m, map[string]any{"keys": []string{key}}), "not available to agents")
	}
	if st, _ := e.db.ListInboxStates(); len(st) != 0 {
		t.Fatalf("an agent changed inbox state: %+v", st)
	}
}

func TestInboxSetters_RefusedForPermissionKeys(t *testing.T) {
	t.Parallel()
	e, _ := inboxEnv(t)
	human := &requestContext{local: true}
	until := time.Now().Add(time.Hour).UTC().Format(time.RFC3339)
	_, err := budgetCall(t, e.api, human, "inbox.snooze", map[string]any{"keys": []string{"perm:abc"}, "until": until})
	wantErrCode(t, err, codeInvalid)
	_, err = budgetCall(t, e.api, human, "inbox.resolve", map[string]any{"keys": []string{"perm:abc"}})
	wantErrCode(t, err, codeInvalid)
	_, err = budgetCall(t, e.api, human, "inbox.snooze", map[string]any{"keys": []string{"stall:1:1"}, "until": "tomorrow"})
	wantErrCode(t, err, codeInvalid)
}

func TestNoInboxApproveAllMethod(t *testing.T) {
	t.Parallel()
	e := newIdentEnv(t, "hang")
	allowed := map[string]bool{}
	for _, m := range inboxMethods {
		allowed[m] = true
		wantRunScoped := m == "inbox.list" || m == "inbox.count"
		if runScopedSet[m] != wantRunScoped {
			t.Errorf("%s runScopedSet = %v, want %v", m, runScopedSet[m], wantRunScoped)
		}
		if e.api.hs[m] == nil {
			t.Errorf("%s is not registered", m)
		}
	}
	for name := range e.api.hs {
		if strings.HasPrefix(name, "inbox.") && !allowed[name] {
			t.Errorf("unexpected inbox RPC %q", name)
		}
		if strings.HasPrefix(name, "inbox.") {
			for _, bad := range []string{"approve", "merge", "all", "respond", "allow"} {
				if strings.Contains(name, bad) {
					t.Errorf("inbox RPC %q must not %s", name, bad)
				}
			}
		}
	}
}

func TestInboxChanged_CoalescedOnPermissionVerdictStall(t *testing.T) {
	t.Parallel()
	e, key := inboxEnv(t)
	var n atomic.Int32
	e.api.bus.setTap(func(ev Event) {
		if ev.Topic == TopicInboxChanged {
			n.Add(1)
		}
	})
	waitCount := func(want int32) {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) && n.Load() < want {
			time.Sleep(10 * time.Millisecond)
		}
		time.Sleep(inboxDebounce * 3) // sleep-ok: negative window, any extra inbox.changed would show up within three debounce periods
		if got := n.Load(); got != want {
			t.Fatalf("inbox.changed count = %d, want %d", got, want)
		}
	}

	// first look: a stalled seat exists -> one event
	e.api.inbox.Poke()
	waitCount(1)
	// nothing changed: a poke publishes nothing
	e.api.inbox.Poke()
	waitCount(1)
	// two setters back to back coalesce into one event
	human := &requestContext{local: true}
	if _, err := budgetCall(t, e.api, human, "inbox.seen", map[string]any{"keys": []string{key}}); err != nil {
		t.Fatal(err)
	}
	e.api.inbox.Poke()
	waitCount(2)
	// the stall ends (no event exists for that): the next check sees it
	e.api.SetStalledSource(func() map[int64]time.Time { return nil })
	e.api.inbox.Poke()
	waitCount(3)
}

// TestInboxChanged_CoalescedOnStewardUpdated: a steward review landing pokes
// the inbox through the service's publish (steward.cancel ends a review with
// WriteBlocked), two quick updates coalesce into one inbox.changed, and the
// newest review of the task is the one review row.
func TestInboxChanged_CoalescedOnStewardUpdated(t *testing.T) {
	t.Parallel()
	e := newIdentEnv(t, "hang")
	head, err := workspace.GitHead(context.Background(), *e.seatTask.WorktreePath)
	if err != nil {
		t.Fatal(err)
	}
	insertPending := func() int64 {
		row, err := e.db.InsertStewardReview(store.StewardReview{TaskID: e.seatTask.ID, TriggerKind: steward.TriggerHuman,
			HeadSHA: head, Status: "pending"}, time.Now().UTC())
		if err != nil {
			t.Fatal(err)
		}
		return row.ID
	}
	var n atomic.Int32
	e.api.bus.setTap(func(ev Event) {
		if ev.Topic == TopicInboxChanged {
			n.Add(1)
		}
	})
	waitCount := func(want int32) {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) && n.Load() < want {
			time.Sleep(10 * time.Millisecond)
		}
		time.Sleep(inboxDebounce * 3) // sleep-ok: negative window, any extra inbox.changed would show up within three debounce periods
		if got := n.Load(); got != want {
			t.Fatalf("inbox.changed count = %d, want %d", got, want)
		}
	}

	human := &requestContext{local: true}
	cancel := func(id int64) {
		if _, err := budgetCall(t, e.api, human, "steward.cancel", map[string]any{"reviewId": id}); err != nil {
			t.Fatal(err)
		}
	}
	// two reviews end back to back: the second supersedes the first, and the
	// two service publishes coalesce into one inbox.changed
	r1 := insertPending()
	cancel(r1)
	r2 := insertPending()
	cancel(r2)
	waitCount(1)

	raw, err := budgetCall(t, e.api, human, "inbox.list", map[string]any{})
	if err != nil {
		t.Fatal(err)
	}
	var listed struct {
		Items []struct {
			Key, Kind, Attention string
		}
	}
	if err := json.Unmarshal(raw, &listed); err != nil {
		t.Fatal(err)
	}
	reviews := 0
	for _, it := range listed.Items {
		if it.Kind != "review" {
			continue
		}
		reviews++
		if it.Key != "review:"+itoa64(r2) || it.Attention != "high" {
			t.Fatalf("review item = %+v, want review:%d with high attention", it, r2)
		}
	}
	if reviews != 1 {
		t.Fatalf("review items = %d of %s, want exactly the task's newest review", reviews, raw)
	}
}

// TestInboxList_LivePermission_AnsweredThroughExistingRPC: a real pending
// permission appears in the inbox (redacted), cannot be snoozed or resolved
// there, and leaves it when answered through the unchanged run.respondPermission.
func TestInboxList_LivePermission_AnsweredThroughExistingRPC(t *testing.T) {
	t.Parallel()
	wm, db := newTestWorkspaceManager(t)
	task := newTestTask(t, wm, "permission")
	api, err := New(wm, newTestAccountsRegistry(t), newTestRunner(wm), db, "tok")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(api.Close)
	srv := httptest.NewServer(api.Handler)
	t.Cleanup(srv.Close)

	starter := dialWS(t, srv, "tok")
	sendRequest(t, starter, "1", "task.prompt", map[string]any{"taskId": task.ID, "provider": "glm", "prompt": "hi"})
	permEnv := readEnvelopeFor(t, starter, "1", 5*time.Second)
	if permEnv.Event != "permission_request" {
		t.Fatalf("first message = %+v", permEnv)
	}
	var req permissionRequestParams
	if err := json.Unmarshal(permEnv.Params, &req); err != nil {
		t.Fatal(err)
	}

	human := &requestContext{local: true}
	raw, err := budgetCall(t, api, human, "inbox.list", map[string]any{})
	if err != nil {
		t.Fatal(err)
	}
	var listed struct {
		Items []struct {
			Key, Kind, Summary string
			Links              struct{ RunID, PermissionRequestID string }
		}
	}
	if err := json.Unmarshal(raw, &listed); err != nil {
		t.Fatal(err)
	}
	if len(listed.Items) != 1 || listed.Items[0].Key != "perm:"+req.RequestID || listed.Items[0].Kind != "permission" {
		t.Fatalf("inbox = %s", raw)
	}
	if strings.Contains(listed.Items[0].Summary, "risky") {
		t.Fatalf("the request's own text must not reach the inbox summary: %q", listed.Items[0].Summary)
	}
	if c, _ := budgetCall(t, api, human, "inbox.count", map[string]any{}); !strings.Contains(string(c), `"unseen":1`) {
		t.Fatalf("count = %s", c)
	}
	_, err = budgetCall(t, api, human, "inbox.resolve", map[string]any{"keys": []string{"perm:" + req.RequestID}})
	wantErrCode(t, err, codeInvalid)

	// acting on it is the existing, guarded RPC
	if _, err := budgetCall(t, api, human, "run.respondPermission", map[string]any{"runId": listed.Items[0].Links.RunID, "requestId": req.RequestID, "optionId": "allow-1"}); err != nil {
		t.Fatalf("run.respondPermission: %v", err)
	}
	api.inbox.Poke() // production: the journal pokes after the answer
	raw, _ = budgetCall(t, api, human, "inbox.list", map[string]any{})
	if !strings.Contains(string(raw), `"items":[]`) {
		t.Fatalf("an answered permission must leave the inbox: %s", raw)
	}
}

func TestInboxList_VerdictFromStoredValidation(t *testing.T) {
	t.Parallel()
	e := newIdentEnv(t, "hang")
	svc := newValidationService(e.db, nil)
	rec, err := svc.SubmitContract(e.seatTask.ID, []byte(vContractDoc))
	if err != nil {
		t.Fatal(err)
	}
	head, err := workspace.GitHead(context.Background(), *e.seatTask.WorktreePath)
	if err != nil {
		t.Fatal(err)
	}
	val, _, err := svc.CreateValidation(e.seatTask.ID, rec.ID, head, "", "")
	if err != nil {
		t.Fatal(err)
	}
	human := &requestContext{local: true}
	if raw, _ := budgetCall(t, e.api, human, "inbox.list", map[string]any{}); strings.Contains(string(raw), "verdict:") {
		t.Fatalf("a running validation has no verdict and is not an inbox item: %s", raw)
	}
	if err := svc.WriteBlocked(val.ID, "timeout", "ran out of time"); err != nil {
		t.Fatal(err)
	}
	e.api.inbox.Poke() // production: the journal pokes after the write
	raw, _ := budgetCall(t, e.api, human, "inbox.list", map[string]any{})
	if !strings.Contains(string(raw), "verdict:"+itoa64(val.ID)) || !strings.Contains(string(raw), "blocked: timeout") {
		t.Fatalf("inbox = %s", raw)
	}
	// a human resolves it; it stays resolved while it derives, and is hidden
	if _, err := budgetCall(t, e.api, human, "inbox.resolve", map[string]any{"keys": []string{"verdict:" + itoa64(val.ID)}}); err != nil {
		t.Fatal(err)
	}
	raw, _ = budgetCall(t, e.api, human, "inbox.list", map[string]any{})
	if strings.Contains(string(raw), "verdict:") {
		t.Fatalf("a resolved verdict must be hidden: %s", raw)
	}
}

// A verdict for a commit the branch has moved past is stale and drops out of the inbox.
func TestInboxList_StaleVerdictDropsOut_E2E(t *testing.T) {
	t.Parallel()
	e := newIdentEnv(t, "hang")
	svc := newValidationService(e.db, nil)
	rec, _ := svc.SubmitContract(e.seatTask.ID, []byte(vContractDoc))
	val, _, err := svc.CreateValidation(e.seatTask.ID, rec.ID, strings.Repeat("b", 40), "", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.WriteBlocked(val.ID, "crashed", "x"); err != nil {
		t.Fatal(err)
	}
	raw, _ := budgetCall(t, e.api, &requestContext{local: true}, "inbox.list", map[string]any{})
	if strings.Contains(string(raw), "verdict:") {
		t.Fatalf("a verdict for another commit is stale and must not be listed: %s", raw)
	}
}

// TestInbox_UpdatesWithoutPolling verifies E5 (#1274): the inbox updates from
// the event journal consumer when a matching state transition commits, and
// performs zero periodic polling while subscribed and idle.
func TestInbox_UpdatesWithoutPolling(t *testing.T) {
	t.Parallel()
	e := newIdentEnv(t, "hang")
	head, err := workspace.GitHead(context.Background(), *e.seatTask.WorktreePath)
	if err != nil {
		t.Fatal(err)
	}
	svc := newValidationService(e.db, nil)
	rec, err := svc.SubmitContract(e.seatTask.ID, []byte(vContractDoc))
	if err != nil {
		t.Fatal(err)
	}
	val, _, err := svc.CreateValidation(e.seatTask.ID, rec.ID, head, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.WriteBlocked(val.ID, "crashed", "x"); err != nil {
		t.Fatal(err)
	}

	var deriveCalls atomic.Int64
	e.api.SetStalledSource(func() map[int64]time.Time {
		deriveCalls.Add(1)
		return nil
	})
	// Capture the initial fingerprint (with the blocked verdict present).
	e.api.inbox.check()

	disp := events.NewDispatcher(e.db.DB(), events.Retention{})
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	if err := disp.Register(ctx, e.api.InboxConsumer(), events.FromLatest); err != nil {
		t.Fatal(err)
	}
	e.db.SetEventWake(disp.Notify)
	t.Cleanup(func() { e.db.SetEventWake(nil) })
	go disp.Run(ctx)

	ec := newEventConn(t, dialWS(t, e.srv, "tok"))
	ec.subscribe("inbox-sub", TopicInboxChanged)

	// Part 1: archiving the task appends task.archived to the journal; the
	// inbox consumer pokes inboxHost after commit and publishes inbox.changed.
	if _, err := e.db.ArchiveTask(e.seatTask.ID); err != nil {
		t.Fatal(err)
	}
	ev := ec.nextEvent(5 * time.Second)
	if ev.Topic != TopicInboxChanged {
		t.Fatalf("event topic = %q, want %q", ev.Topic, TopicInboxChanged)
	}

	// Part 2: while subscribed and idle for > 2 s (the retired poll period),
	// the inbox must not poll.
	time.Sleep(inboxDebounce * 2) // sleep-ok: let the debounce window settle before counting idle polls
	deriveCalls.Store(0)
	time.Sleep(2300 * time.Millisecond) // sleep-ok: negative window exceeding the retired 2 s poll period
	if got := deriveCalls.Load(); got != 0 {
		t.Fatalf("idle derive calls over 2.3s = %d, want 0 (periodic poll must be disabled)", got)
	}
}

func TestInbox_PokeWithNoSubscribers_NoDerive(t *testing.T) {
	t.Parallel()
	e := newIdentEnv(t, "hang")
	var calls atomic.Int64
	e.api.SetStalledSource(func() map[int64]time.Time { calls.Add(1); return nil })
	// Let any startup poke settle, then measure.
	time.Sleep(350 * time.Millisecond) // sleep-ok: inbox debounce is 250ms
	calls.Store(0)

	e.api.inbox.Poke()
	time.Sleep(350 * time.Millisecond) // sleep-ok: inbox debounce is 250ms

	if n := calls.Load(); n != 0 {
		t.Fatalf("derive ran %d times with no subscribers", n)
	}
}

func TestInboxList_AgentWithOrchestrationToolsAllowed(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		mk   func(e *admEnv) store.AgentProfile
	}{
		{
			name: "lead",
			mk: func(e *admEnv) store.AgentProfile {
				return e.mkProfile(t, seatProfile("lead", "leaf"))
			},
		},
		{
			name: "supervisor",
			mk: func(e *admEnv) store.AgentProfile {
				lead := e.mkProfile(t, seatProfile("child-lead", "leaf"))
				return e.mkProfile(t, seatProfile("supervisor", "profiles", lead.ID))
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			e := newAdmEnv(t, tc.mk)
			since := time.Unix(1_700_000_000, 0)
			e.api.SetStalledSource(func() map[int64]time.Time { return map[int64]time.Time{e.seatTask.ID: since} })
			key := "stall:" + itoa64(e.seatTask.ID) + ":" + itoa64(since.Unix())

			human := &requestContext{local: true}
			humanList, err := budgetCall(t, e.api, human, "inbox.list", map[string]any{})
			if err != nil {
				t.Fatalf("human inbox.list: %v", err)
			}
			humanCount, err := budgetCall(t, e.api, human, "inbox.count", map[string]any{})
			if err != nil {
				t.Fatalf("human inbox.count: %v", err)
			}

			ws := e.identified(t)
			listResp := callWS(t, ws, "inbox.list", map[string]any{})
			wantOK(t, listResp, "inbox.list")
			if string(listResp.Result) != string(humanList) {
				t.Fatalf("seat inbox.list = %s, want human %s", listResp.Result, humanList)
			}
			if !strings.Contains(string(listResp.Result), key) {
				t.Fatalf("seat inbox.list = %s, want key %s", listResp.Result, key)
			}

			countResp := callWS(t, ws, "inbox.count", map[string]any{})
			wantOK(t, countResp, "inbox.count")
			if string(countResp.Result) != string(humanCount) {
				t.Fatalf("seat inbox.count = %s, want human %s", countResp.Result, humanCount)
			}

			// Filter params work identically for the seat.
			filtered := callWS(t, ws, "inbox.list", map[string]any{"kinds": []string{"permission"}, "limit": 5})
			wantOK(t, filtered, "filtered inbox.list")
			if !strings.Contains(string(filtered.Result), `"items":[]`) {
				t.Fatalf("filtered inbox.list = %s, want empty items", filtered.Result)
			}
		})
	}
}

func TestInboxList_PeerAndValidatorRefused(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		mk   func(e *admEnv) store.AgentProfile
	}{
		{
			name: "peer",
			mk: func(e *admEnv) store.AgentProfile {
				return e.peer(t, "peer-sonnet")
			},
		},
		{
			name: "validator",
			mk: func(e *admEnv) store.AgentProfile {
				return e.mkProfile(t, store.AgentProfile{Name: "validator", OrchestrationTools: boolp(false), ChildPolicy: "none"})
			},
		},
		{
			name: "unmanaged",
			mk: func(e *admEnv) store.AgentProfile {
				return e.mkProfile(t, store.AgentProfile{Name: "plain"})
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			e := newAdmEnv(t, tc.mk)
			ws := e.identified(t)
			for _, m := range []string{"inbox.list", "inbox.count"} {
				wantForbidden(t, callWS(t, ws, m, map[string]any{}), "not available to agents")
			}
		})
	}
}

func TestInboxSetters_AlwaysRefuseAgents(t *testing.T) {
	t.Parallel()
	e := newAdmEnv(t, func(e *admEnv) store.AgentProfile {
		lead := e.mkProfile(t, seatProfile("child-lead", "leaf"))
		return e.mkProfile(t, seatProfile("supervisor", "profiles", lead.ID))
	})
	since := time.Unix(1_700_000_000, 0)
	e.api.SetStalledSource(func() map[int64]time.Time { return map[int64]time.Time{e.seatTask.ID: since} })
	key := "stall:" + itoa64(e.seatTask.ID) + ":" + itoa64(since.Unix())

	mutators := append(append([]string(nil), inboxSetters...), "inbox.act")
	until := time.Now().Add(time.Hour).UTC().Format(time.RFC3339)
	agent := &requestContext{runScoped: true, ident: runIdentity{runID: e.runID, taskID: e.seatTask.ID}}
	ws := e.identified(t)

	for _, m := range mutators {
		if runScopedSet[m] {
			t.Errorf("%s must not be in RunScopedMethods", m)
		}
		params := map[string]any{"keys": []string{key}, "key": key, "until": until}
		_, err := budgetCall(t, e.api, agent, m, params)
		wantErrCode(t, err, codeForbidden)
		wantForbidden(t, callWS(t, ws, m, params), "not available to agents")
	}
	if st, _ := e.db.ListInboxStates(); len(st) != 0 {
		t.Fatalf("an agent mutated inbox state: %+v", st)
	}
}

func TestInboxList_ReadDoesNotMarkSeen(t *testing.T) {
	t.Parallel()
	e := newAdmEnv(t, func(e *admEnv) store.AgentProfile {
		return e.mkProfile(t, seatProfile("lead", "leaf"))
	})
	since := time.Unix(1_700_000_000, 0)
	e.api.SetStalledSource(func() map[int64]time.Time { return map[int64]time.Time{e.seatTask.ID: since} })
	// Establish initial fingerprint before counting pokes/events.
	e.api.inbox.check()

	var changed atomic.Int32
	e.api.bus.setTap(func(ev Event) {
		if ev.Topic == TopicInboxChanged {
			changed.Add(1)
		}
	})

	ws := e.identified(t)
	for range 2 {
		listResp := callWS(t, ws, "inbox.list", map[string]any{})
		wantOK(t, listResp, "inbox.list")
		var listed struct {
			Items []struct {
				Key, State string
			}
		}
		if err := json.Unmarshal(listResp.Result, &listed); err != nil {
			t.Fatal(err)
		}
		if len(listed.Items) != 1 || listed.Items[0].State != "new" {
			t.Fatalf("items = %+v, want 1 item still in state new", listed.Items)
		}

		countResp := callWS(t, ws, "inbox.count", map[string]any{})
		wantOK(t, countResp, "inbox.count")
		if !strings.Contains(string(countResp.Result), `"total":1`) || !strings.Contains(string(countResp.Result), `"unseen":1`) {
			t.Fatalf("count = %s, want total=1 unseen=1", countResp.Result)
		}
	}

	if st, err := e.db.ListInboxStates(); err != nil || len(st) != 0 {
		t.Fatalf("inbox_states after reads = %+v (err=%v), want empty", st, err)
	}
	time.Sleep(inboxDebounce * 2) // sleep-ok: negative window confirming reads did not poke the inbox consumer
	if n := changed.Load(); n != 0 {
		t.Fatalf("inbox.changed emitted %d times during reads, want 0", n)
	}
}

func TestInboxList_PermissionRowMatchesTaskPermissionsDetail(t *testing.T) {
	t.Parallel()
	e := newAdmEnv(t, func(e *admEnv) store.AgentProfile {
		return e.mkProfile(t, seatProfile("lead", "leaf"))
	})
	permTask := newTestTask(t, e.wm, "permission")
	starter := dialWS(t, e.srv, "tok")
	sendRequest(t, starter, "1", "task.prompt", map[string]any{"taskId": permTask.ID, "provider": "glm", "prompt": "hi"})
	permEnv := readEnvelopeFor(t, starter, "1", 5*time.Second)
	if permEnv.Event != "permission_request" {
		t.Fatalf("first message = %+v", permEnv)
	}
	var req permissionRequestParams
	if err := json.Unmarshal(permEnv.Params, &req); err != nil {
		t.Fatal(err)
	}
	e.api.inbox.Poke()

	ws := e.identified(t)
	listResp := callWS(t, ws, "inbox.list", map[string]any{"kinds": []string{"permission"}})
	wantOK(t, listResp, "inbox.list")

	var listed struct {
		Items []map[string]any `json:"items"`
	}
	if err := json.Unmarshal(listResp.Result, &listed); err != nil {
		t.Fatal(err)
	}
	if len(listed.Items) != 1 {
		t.Fatalf("permission items = %s, want 1", listResp.Result)
	}
	row := listed.Items[0]
	if row["key"] != "perm:"+req.RequestID || row["kind"] != "permission" {
		t.Fatalf("permission row = %+v, want key perm:%s", row, req.RequestID)
	}
	summary, _ := row["summary"].(string)
	if strings.Contains(summary, "risky") {
		t.Fatalf("permission summary leaked raw request text: %q", summary)
	}
	// Permission row must not expose fields beyond the redacted inbox.Item
	// shape (never options, raw detail, command, diff, or preview).
	for _, forbiddenField := range []string{"options", "detail", "command", "diff", "preview", "input", "raw"} {
		if _, has := row[forbiddenField]; has {
			t.Fatalf("permission row contains unexpected field %q: %+v", forbiddenField, row)
		}
	}
	links, _ := row["links"].(map[string]any)
	if links["permissionRequestId"] != req.RequestID || links["runId"] == "" {
		t.Fatalf("permission links = %+v, want permissionRequestId=%s and runId", links, req.RequestID)
	}

	// Clean up the pending permission so the run exits cleanly before TempDir cleanup.
	runID, _ := links["runId"].(string)
	_, _ = budgetCall(t, e.api, &requestContext{local: true}, "run.respondPermission", map[string]any{
		"runId": runID, "requestId": req.RequestID, "optionId": "allow-1",
	})
}
