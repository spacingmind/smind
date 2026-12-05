package wsapi

import (
	"encoding/json"
	"testing"

	"github.com/spacingmind/smind/internal/store"
)

func TestAdmission_SendGrant_AuthorizedFollowUp(t *testing.T) {
	t.Parallel()
	e := newAdmEnv(t, func(e *admEnv) store.AgentProfile {
		return e.mkProfile(t, seatProfile("supervisor", "none"))
	})
	ws := e.identified(t)
	target := e.sibling(t)
	chat, err := e.db.CreateChat(target.ID, "lead")
	if err != nil {
		t.Fatal(err)
	}

	wantErr(t, callWS(t, ws, "run.start", map[string]any{
		"taskId": target.ID, "chatId": chat.ID, "provider": "glm", "prompt": "continue",
	}), "no active send grant authorizes this follow-up")

	other := e.mkProfile(t, seatProfile("other", "none"))
	_, _ = e.db.CreateChatSendGrant(e.seatTask.ID, other.ID, target.ID, chat.ID) // wrong profile
	wantErr(t, callWS(t, ws, "run.start", map[string]any{
		"taskId": target.ID, "chatId": chat.ID, "provider": "glm", "prompt": "continue",
	}), "no active send grant authorizes this follow-up")

	grant, err := e.db.CreateChatSendGrant(e.seatTask.ID, e.seat.ID, target.ID, chat.ID)
	if err != nil {
		t.Fatal(err)
	}

	otherChat, err := e.db.CreateChat(target.ID, "other")
	if err != nil {
		t.Fatal(err)
	}
	wantErr(t, callWS(t, ws, "run.start", map[string]any{
		"taskId": target.ID, "chatId": otherChat.ID, "provider": "glm", "prompt": "continue",
	}), "no active send grant authorizes this follow-up")

	res := callWS(t, ws, "run.start", map[string]any{
		"taskId": target.ID, "chatId": chat.ID, "provider": "glm", "prompt": "continue",
	})
	if res.Error != nil {
		t.Fatalf("authorized send: %+v", res.Error)
	}
	var out map[string]any
	if err := json.Unmarshal(res.Result, &out); err != nil {
		t.Fatal(err)
	}
	if out["runId"] == nil || out["runId"] == "" {
		t.Fatalf("expected runId, got %v", out)
	}

	// grant-backed interrupt/steer are disallowed
	wantErr(t, callWS(t, ws, "run.start", map[string]any{
		"taskId": target.ID, "chatId": chat.ID, "provider": "glm", "prompt": "interrupt",
		"whenBusy": "interrupt",
	}), "may not use whenBusy=interrupt")
	wantErr(t, callWS(t, ws, "run.start", map[string]any{
		"taskId": target.ID, "chatId": chat.ID, "provider": "glm", "prompt": "steer",
		"whenBusy": "steer",
	}), "may not use whenBusy=steer")

	// busy chat queues once
	res2 := callWS(t, ws, "run.start", map[string]any{
		"taskId": target.ID, "chatId": chat.ID, "provider": "glm", "prompt": "status?",
		"whenBusy": "queue",
	})
	if res2.Error != nil {
		t.Fatalf("second send: %+v", res2.Error)
	}
	var out2 map[string]any
	if err := json.Unmarshal(res2.Result, &out2); err != nil {
		t.Fatal(err)
	}
	if out2["queued"] != true {
		t.Fatalf("expected queued, got %v", out2)
	}
	qid := out2["queueItemId"]

	// repeated check does not duplicate pending work
	res3 := callWS(t, ws, "run.start", map[string]any{
		"taskId": target.ID, "chatId": chat.ID, "provider": "glm", "prompt": "status again?",
		"whenBusy": "queue",
	})
	if res3.Error != nil {
		t.Fatalf("third send: %+v", res3.Error)
	}
	var out3 map[string]any
	if err := json.Unmarshal(res3.Result, &out3); err != nil {
		t.Fatal(err)
	}
	if out3["queued"] != true || out3["queueItemId"] != qid {
		t.Fatalf("expected dedup queueItemId %v, got %v", qid, out3)
	}

	// revoke before delivery prevents start (delivery recheck)
	target2 := e.sibling(t)
	chat2, err := e.db.CreateChat(target2.ID, "lead2")
	if err != nil {
		t.Fatal(err)
	}
	grant2, err := e.db.CreateChatSendGrant(e.seatTask.ID, e.seat.ID, target2.ID, chat2.ID)
	if err != nil {
		t.Fatal(err)
	}
	// make target2 busy via admin run
	busy := startRun(t, e.admin, map[string]any{"taskId": target2.ID, "chatId": chat2.ID, "provider": "glm", "prompt": "busy"})
	_ = busy
	q := callWS(t, ws, "run.start", map[string]any{"taskId": target2.ID, "chatId": chat2.ID, "provider": "glm", "prompt": "followup", "whenBusy": "queue"})
	if q.Error != nil {
		t.Fatalf("queued followup: %+v", q.Error)
	}
	if _, err := e.db.RevokeChatSendGrant(grant2.ID); err != nil {
		t.Fatal(err)
	}
	e.api.Runs.DeliverQueued()
	items, err := e.db.ListChatQueue(chat2.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range items {
		if it.Status == store.ChatQueueStatusDelivered {
			t.Fatalf("revoked grant item was delivered: %+v", it)
		}
	}
	_ = grant
}
