package wsapi

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/spacingmind/smind/internal/automation"
	"github.com/spacingmind/smind/internal/store"
)

var agentScheduleMethods = []string{"agentSchedule.create", "agentSchedule.list", "agentSchedule.update", "agentSchedule.delete", "agentSchedule.run", "agentSchedule.logs"}

func TestAgentSchedule_Refusals(t *testing.T) {
	t.Setenv("SMIND_HOME", t.TempDir())
	e := newIdentEnv(t, "hang")
	ws := e.identified(t)
	for _, m := range agentScheduleMethods {
		wantForbidden(t, callWS(t, e.admin, m, map[string]any{"id": 1}), "is for agent runs")
	}
	e.api.Runs.SetToolSwitch(onlySets())
	for _, m := range agentScheduleMethods {
		wantForbidden(t, callWS(t, ws, m, map[string]any{"id": 1}), "tool set is off")
	}
	e.api.Runs.SetToolSwitch(onlySets("automations"))

	// A person's automation and one of another task tree.
	add := func(name string, creator *int64) int64 {
		a, err := automation.Create(e.db, automation.Def{Name: name, WorkspaceID: e.seatTask.WorkspaceID,
			Signal:   automation.SignalSpec{Kind: automation.KindCron, Cron: "0 * * * *"},
			Template: automation.Template{Provider: "glm", TitleTemplate: "t", PromptTemplate: "p"}},
			automation.Limits{MaxBudgetUSD: 10})
		if err != nil {
			t.Fatal(err)
		}
		if err := e.db.SetAutomationCreator(a.ID, creator); err != nil {
			t.Fatal(err)
		}
		return a.ID
	}
	other := newTestTask(t, e.wm, "")
	for _, id := range []int64{add("persons", nil), add("theirs", &other.ID)} {
		for _, m := range []string{"agentSchedule.update", "agentSchedule.delete", "agentSchedule.run", "agentSchedule.logs"} {
			wantErr(t, callWS(t, ws, m, map[string]any{"id": id, "paused": true}), "no such schedule")
		}
		if a, err := e.db.GetAutomation(id); err != nil || a.Status != store.AutomationActive {
			t.Fatalf("automation %d was changed: %+v %v", id, a, err)
		}
	}
	var list struct{ Schedules []agentScheduleView }
	resp := callWS(t, ws, "agentSchedule.list", map[string]any{})
	wantOK(t, resp, "list")
	if err := json.Unmarshal(resp.Result, &list); err != nil || len(list.Schedules) != 0 {
		t.Fatalf("list = %s", resp.Result)
	}
}

func TestAgentSchedule_HeartbeatOwnChatPauseAndArchive(t *testing.T) {
	t.Setenv("SMIND_HOME", t.TempDir())
	e := newIdentEnv(t, "hang")
	e.api.Runs.SetToolSwitch(onlySets("automations"))
	ws := e.identified(t)
	other := newTestTask(t, e.wm, "")
	// A chat or task named by the caller is ignored: the run identity decides.
	resp := callWS(t, ws, "agentSchedule.create", map[string]any{"heartbeat": true, "name": "beat", "prompt": "p", "everyMinutes": 10,
		"taskId": other.ID, "chatId": 999, "target": map[string]any{"taskId": other.ID, "chatId": 999}})
	wantOK(t, resp, "heartbeat")
	var v agentScheduleView
	if err := json.Unmarshal(resp.Result, &v); err != nil {
		t.Fatal(err)
	}
	a, err := e.db.GetAutomation(v.ID)
	if err != nil || *a.TargetTaskID != e.seatTask.ID || *a.TargetChatID != e.chatID {
		t.Fatalf("target = %+v, %v", a, err)
	}

	set := func(paused bool) envelope {
		return callWS(t, ws, "agentSchedule.update", map[string]any{"id": v.ID, "paused": paused})
	}
	wantOK(t, set(true), "pause")
	wantOK(t, set(false), "resume its own pause")
	if err := e.db.PauseAutomation(v.ID, "paused after 3 consecutive failed runs", a.CreatedAt); err != nil {
		t.Fatal(err)
	}
	wantForbidden(t, set(false), "only a person can resume")
	if err := e.db.SetAutomationEnabled(v.ID, false); err != nil {
		t.Fatal(err)
	}
	wantForbidden(t, set(false), "only a person can enable")
	wantForbidden(t, callWS(t, ws, "agentSchedule.run", map[string]any{"id": v.ID}), "only a person can enable")

	if err := e.db.SetAutomationEnabled(v.ID, true); err != nil {
		t.Fatal(err)
	}
	if _, err := e.db.ArchiveTask(e.seatTask.ID); err != nil {
		t.Fatal(err)
	}
	automation.New(automation.Deps{Store: e.db, Config: func() automation.Config { return automation.Config{Enabled: true} }}).Tick(context.Background())
	if a, err = e.db.GetAutomation(v.ID); err != nil || a.Enabled {
		t.Fatalf("heartbeat of an archived task is still enabled: %+v %v", a, err)
	}
}

// A task a schedule started may not write schedules, or they would multiply; a
// task its own heartbeat prompted still may.
func TestAgentSchedule_ScheduledTaskCannotCreate(t *testing.T) {
	t.Setenv("SMIND_HOME", t.TempDir())
	e := newIdentEnv(t, "hang")
	e.api.Runs.SetToolSwitch(onlySets("automations"))
	ws := e.identified(t)
	create := func(name string) envelope {
		return callWS(t, ws, "agentSchedule.create", map[string]any{"heartbeat": true, "name": name, "prompt": "p", "everyMinutes": 10})
	}
	resp := create("beat")
	wantOK(t, resp, "heartbeat")
	var v agentScheduleView
	if err := json.Unmarshal(resp.Result, &v); err != nil {
		t.Fatal(err)
	}
	fire := func(automationID int64) {
		t.Helper()
		if _, err := e.db.InsertAutomationAudit(store.AutomationAudit{AutomationID: automationID, SignalKind: automation.KindCron, Decision: store.AuditFire, TaskID: &e.seatTask.ID}); err != nil {
			t.Fatal(err)
		}
	}
	fire(v.ID)
	wantOK(t, create("second"), "after its own heartbeat fired")

	a, err := automation.Create(e.db, automation.Def{Name: "parent", WorkspaceID: e.seatTask.WorkspaceID,
		Signal:   automation.SignalSpec{Kind: automation.KindCron, Cron: "0 * * * *"},
		Template: automation.Template{Provider: "glm", TitleTemplate: "t", PromptTemplate: "p"}}, automation.Limits{MaxBudgetUSD: 10})
	if err != nil {
		t.Fatal(err)
	}
	fire(a.ID)
	wantForbidden(t, create("third"), "an automation started this task")
}
