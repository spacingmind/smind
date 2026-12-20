package wsapi

import (
	"encoding/json"
	"fmt"
	"testing"
	"time"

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
	// #1201: the refusal names the recovery owner and the exact grant.
	wantErr(t, callWS(t, ws, "run.start", map[string]any{
		"taskId": target.ID, "chatId": chat.ID, "provider": "glm", "prompt": "continue",
	}), fmt.Sprintf("only the Human can grant one: smind permission chat-send create %d %d %d %d", e.seatTask.ID, e.seat.ID, target.ID, chat.ID))

	other := e.mkProfile(t, seatProfile("other", "none"))
	_, _ = e.db.CreateChatSendGrant(e.seatTask.ID, other.ID, target.ID, chat.ID) // wrong profile
	wantErr(t, callWS(t, ws, "run.start", map[string]any{
		"taskId": target.ID, "chatId": chat.ID, "provider": "glm", "prompt": "continue",
	}), "no active send grant authorizes this follow-up")

	grant, err := e.db.CreateChatSendGrant(e.seatTask.ID, e.seat.ID, target.ID, chat.ID)
	if err != nil {
		t.Fatal(err)
	}
	// Seed a prior run so grant follow-up can inherit settings.
	seed := startRun(t, e.admin, map[string]any{"taskId": target.ID, "chatId": chat.ID, "provider": "glm", "prompt": "seed"})
	_ = seed

	otherChat, err := e.db.CreateChat(target.ID, "other")
	if err != nil {
		t.Fatal(err)
	}
	wantErr(t, callWS(t, ws, "run.start", map[string]any{
		"taskId": target.ID, "chatId": otherChat.ID, "provider": "glm", "prompt": "continue",
	}), "no active send grant authorizes this follow-up")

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

func TestAdmission_SendGrant_InheritsSettingsAndAllowsAutoApprove(t *testing.T) {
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
	leadProfile := e.mkProfile(t, store.AgentProfile{
		Name: "lead-prof", Provider: "glm", PermissionMode: "build", AutoAccept: true, Model: "iceman-model",
	})
	// Seed last-run settings (chat idle; no in-memory run).
	now := time.Now().UTC()
	if _, err := e.db.CreateRun(store.Run{ID: "seed-run-1", TaskID: target.ID, ChatID: chat.ID, Provider: "glm", Prompt: "seed", Status: "done", StartedAt: now, PermissionMode: "build", AutoAccept: true, Model: "iceman-model", ProfileID: leadProfile.ID}); err != nil {
		t.Fatal(err)
	}

	grant, err := e.db.CreateChatSendGrant(e.seatTask.ID, e.seat.ID, target.ID, chat.ID)
	if err != nil {
		t.Fatal(err)
	}

	res := callWS(t, ws, "run.start", map[string]any{
		"taskId": target.ID, "chatId": chat.ID, "provider": "glm", "prompt": "continue",
	})
	if res.Error != nil {
		t.Fatalf("grant follow-up: %+v", res.Error)
	}
	var out map[string]any
	if err := json.Unmarshal(res.Result, &out); err != nil {
		t.Fatal(err)
	}
	runID, _ := out["runId"].(string)
	if runID == "" {
		t.Fatalf("expected runId, got %v", out)
	}
	run, err := e.db.GetRun(runID)
	if err != nil {
		t.Fatal(err)
	}
	if run.ProfileID != leadProfile.ID {
		t.Fatalf("profile_id=%d want %d", run.ProfileID, leadProfile.ID)
	}
	if run.PermissionMode != "build" {
		t.Fatalf("permissionMode=%q want build", run.PermissionMode)
	}
	if !run.AutoAccept {
		t.Fatalf("autoAccept=false want true")
	}
	if run.Model != "iceman-model" {
		t.Fatalf("model=%q want iceman-model", run.Model)
	}

	// (b) queued path keeps inherited settings in queue config.
	target2 := e.sibling(t)
	chat2, err := e.db.CreateChat(target2.ID, "lead2")
	if err != nil {
		t.Fatal(err)
	}
	busy := startRun(t, e.admin, map[string]any{"taskId": target2.ID, "chatId": chat2.ID, "provider": "glm", "prompt": "busy", "profileId": leadProfile.ID, "permissionMode": "build", "autoAccept": true, "model": "iceman-model"})
	_ = busy
	if _, err := e.db.CreateChatSendGrant(e.seatTask.ID, e.seat.ID, target2.ID, chat2.ID); err != nil {
		t.Fatal(err)
	}
	q := callWS(t, ws, "run.start", map[string]any{"taskId": target2.ID, "chatId": chat2.ID, "provider": "glm", "prompt": "followup", "whenBusy": "queue"})
	if q.Error != nil {
		t.Fatalf("queued followup: %+v", q.Error)
	}
	var qout map[string]any
	if err := json.Unmarshal(q.Result, &qout); err != nil {
		t.Fatal(err)
	}
	qid, _ := qout["queueItemId"].(float64)
	items, err := e.db.ListChatQueue(chat2.ID)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, it := range items {
		if it.ID == int64(qid) {
			found = true
			var cfg map[string]any
			if err := json.Unmarshal([]byte(it.RunConfig), &cfg); err != nil {
				t.Fatal(err)
			}
			if cfg["permissionMode"] != "build" || cfg["autoAccept"] != true || cfg["model"] != "iceman-model" {
				t.Fatalf("queued config lost settings: %v", cfg)
			}
			if int64(cfg["profileId"].(float64)) != leadProfile.ID {
				t.Fatalf("queued config profileId=%v want %d", cfg["profileId"], leadProfile.ID)
			}
		}
	}
	if !found {
		t.Fatalf("queued item %v not found", qid)
	}

	// (c) caller without a grant still cannot get auto-approving settings.
	noGrantTarget := e.sibling(t)
	noGrantChat, err := e.db.CreateChat(noGrantTarget.ID, "lead3")
	if err != nil {
		t.Fatal(err)
	}
	wantErr(t, callWS(t, ws, "run.start", map[string]any{
		"taskId": noGrantTarget.ID, "chatId": noGrantChat.ID, "provider": "glm", "prompt": "x",
	}), "no active send grant authorizes this follow-up")
	_ = grant
}
