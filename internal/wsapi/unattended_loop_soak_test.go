package wsapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/spacingmind/smind/internal/accounts"
	"github.com/spacingmind/smind/internal/automation"
	"github.com/spacingmind/smind/internal/config"
	"github.com/spacingmind/smind/internal/events"
	"github.com/spacingmind/smind/internal/runs"
	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/taskrunner"
	"github.com/spacingmind/smind/internal/testutil"
	"github.com/spacingmind/smind/internal/workspace"
)

// soakStarter mirrors cmd/smind's target-mode automationStarter so the
// wsapi-level soak exercises real existing-chat automation firing, sticky
// profile inheritance, and audit-row run linking without an import cycle.
type soakStarter struct {
	wm     *workspace.Manager
	reg    *runs.Registry
	runner *taskrunner.Runner
	db     *store.Store
}

func (s soakStarter) Start(ctx context.Context, req automation.StartRequest) (automation.StartResult, error) {
	if req.Def.Target == nil {
		return automation.StartResult{}, fmt.Errorf("soakStarter: expected target-mode automation")
	}
	last, ok, err := s.reg.LatestChatRun(req.Def.Target.ChatID)
	if err != nil || !ok {
		return automation.StartResult{TaskID: req.Def.Target.TaskID}, fmt.Errorf("target chat has no prior run")
	}
	provider := taskrunner.Provider(last.Provider)
	perm := taskrunner.PermissionSettings{Mode: last.PermissionMode, AutoAccept: last.AutoAccept}
	model := last.Model
	profileID := s.reg.InheritedProfile(req.Def.Target.ChatID)
	var thinking taskrunner.ThinkingLevel
	if profileID > 0 {
		if prof, perr := s.db.GetAgentProfile(profileID); perr == nil && prof.Provider == last.Provider {
			perm = taskrunner.PermissionSettings{Mode: prof.PermissionMode, AutoAccept: prof.AutoAccept}
			model = prof.Model
			thinking = taskrunner.ThinkingLevel(prof.ThinkingLevel)
		}
	}
	opts := []runs.StartOption{
		runs.WithOrigin(automation.OriginAutomation),
		runs.WithAutomationAuditID(req.AuditID),
		runs.WithModel(model),
	}
	if profileID > 0 {
		opts = append(opts, runs.WithProfile(profileID))
	}
	out, err := s.reg.StartWhenBusy(context.WithoutCancel(ctx), s.wm, s.runner,
		req.Def.Target.TaskID, req.Def.Target.ChatID, provider, req.Prompt, perm, thinking,
		runs.WhenBusyQueue, store.ChatQueueSourceAutomation, 0, 0, opts...)
	if err != nil {
		return automation.StartResult{TaskID: req.Def.Target.TaskID}, err
	}
	return automation.StartResult{TaskID: req.Def.Target.TaskID, RunID: out.RunID}, nil
}

func (s soakStarter) Status(taskID int64, runID string) (automation.RunStatus, error) {
	if runID == "" {
		return automation.RunStatus{State: string(runs.StatusRunning)}, nil
	}
	if f, ok := s.reg.TaskRunFacts()[taskID]; ok {
		for _, rid := range f.RunningRunIDs {
			if rid == runID {
				return automation.RunStatus{State: string(runs.StatusRunning)}, nil
			}
		}
	}
	for _, h := range s.reg.ListTaskHistory(taskID) {
		if h.ID == runID {
			return automation.RunStatus{State: string(h.Status)}, nil
		}
	}
	return automation.RunStatus{State: string(runs.StatusRunning)}, nil
}

func (s soakStarter) Stop(taskID int64, _ string) error {
	if f, ok := s.reg.TaskRunFacts()[taskID]; ok {
		for _, rid := range f.RunningRunIDs {
			if err := s.reg.Stop(rid); err != nil {
				return err
			}
		}
	}
	return nil
}

type soakInstance struct {
	db         *store.Store
	acctDB     *store.Store
	wm         *workspace.Manager
	api        *API
	srv        *httptest.Server
	disp       *events.Dispatcher
	eng        *automation.Engine
	cancelDisp context.CancelFunc
	dispDone   chan struct{}
	closed     sync.Once
}

func bootSoakInstance(t *testing.T, dbPath, acctDBPath, homeDir, token string) *soakInstance {
	t.Helper()
	db, err := store.Open(dbPath)
	if err != nil {
		t.Fatalf("store.Open(%s): %v", dbPath, err)
	}
	acctDB, err := store.Open(acctDBPath)
	if err != nil {
		_ = db.Close()
		t.Fatalf("store.Open(accounts): %v", err)
	}
	wm := workspace.New(db)
	runner := taskrunner.New(wm, taskrunner.WithACPCommand(taskrunner.ProviderGLM, []string{fakeACPAgentPath, "models"}))
	api, err := New(wm, accounts.New(acctDB), runner, db, token)
	if err != nil {
		_ = acctDB.Close()
		_ = db.Close()
		t.Fatalf("wsapi.New: %v", err)
	}
	api.Runs.SetNotifyParent(true)
	api.Runs.SetNotifyDebounce(100 * time.Millisecond)
	api.Runs.SetOnAutomationDelivered(func(auditID, taskID int64, runID string) {
		_ = db.SetAutomationAuditTask(auditID, taskID, runID)
	})

	dispCtx, cancelDisp := context.WithCancel(context.Background())
	disp := events.NewDispatcher(db.DB(), events.Retention{})
	followC := api.Runs.FollowConsumer()
	if err := disp.Register(dispCtx, followC, events.FromLatest); err != nil {
		cancelDisp()
		api.Close()
		_ = acctDB.Close()
		_ = db.Close()
		t.Fatalf("register follow consumer: %v", err)
	}
	if err := disp.Register(dispCtx, api.InboxConsumer(), events.FromLatest); err != nil {
		cancelDisp()
		api.Close()
		_ = acctDB.Close()
		_ = db.Close()
		t.Fatalf("register inbox consumer: %v", err)
	}
	db.SetEventWake(disp.Notify)

	eng := automation.New(automation.Deps{
		Store:   db,
		Starter: soakStarter{wm: wm, reg: api.Runs, runner: runner, db: db},
		Memory:  automation.Memory{Home: homeDir},
		Sink:    api.AutomationSink(),
		Config: func() automation.Config {
			return automation.Config{Enabled: true, Limits: automation.Limits{MaxBudgetUSD: 50}}
		},
	})
	api.SetAutomations(eng)

	dispDone := make(chan struct{})
	go func() {
		defer close(dispDone)
		disp.Run(dispCtx)
	}()
	followC.Sweep(dispCtx)
	api.Runs.DeliverQueued()

	srv := httptest.NewServer(api.Handler)
	inst := &soakInstance{
		db: db, acctDB: acctDB, wm: wm, api: api, srv: srv,
		disp: disp, eng: eng, cancelDisp: cancelDisp, dispDone: dispDone,
	}
	t.Cleanup(inst.shutdown)
	return inst
}

func (i *soakInstance) shutdown() {
	i.closed.Do(func() {
		i.cancelDisp()
		<-i.dispDone
		i.srv.Close()
		i.api.Close()
		_ = i.acctDB.Close()
		_ = i.db.Close()
	})
}

func soakCall(t *testing.T, ws *websocket.Conn, seq *int, method string, params, out any) error {
	t.Helper()
	*seq++
	id := fmt.Sprintf("soak-%d", *seq)
	sendRequest(t, ws, id, method, params)
	resp := readEnvelopeFor(t, ws, id, 15*time.Second)
	if resp.Error != nil {
		return fmt.Errorf("%s: [%s] %s", method, resp.Error.Code, resp.Error.Message)
	}
	if out != nil && len(resp.Result) > 0 {
		if err := json.Unmarshal(resp.Result, out); err != nil {
			return fmt.Errorf("%s: decode: %w", method, err)
		}
	}
	return nil
}

func soakMustCall(t *testing.T, ws *websocket.Conn, seq *int, method string, params, out any) {
	t.Helper()
	if err := soakCall(t, ws, seq, method, params, out); err != nil {
		t.Fatalf("%v", err)
	}
}

type soakRunView struct {
	ID             string `json:"id"`
	TaskID         int64  `json:"taskId"`
	ChatID         int64  `json:"chatId"`
	Status         string `json:"status"`
	Prompt         string `json:"prompt"`
	Origin         string `json:"origin"`
	ProfileID      int64  `json:"profileId"`
	PermissionMode string `json:"permissionMode"`
	Model          string `json:"model"`
}

func soakWaitRun(t *testing.T, ws *websocket.Conn, seq *int, taskID int64, seen map[string]bool, match func(soakRunView) bool, desc string) soakRunView {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		var list []soakRunView
		soakMustCall(t, ws, seq, "run.list", map[string]any{"taskId": taskID}, &list)
		for _, r := range list {
			if seen[r.ID] {
				continue
			}
			if (match == nil || match(r)) && r.Status != string(runs.StatusRunning) {
				seen[r.ID] = true
				return r
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s on task %d", desc, taskID)
	return soakRunView{}
}

func soakWaitRunStatus(t *testing.T, ws *websocket.Conn, seq *int, taskID int64, runID, want string) {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		var list []soakRunView
		soakMustCall(t, ws, seq, "run.list", map[string]any{"taskId": taskID}, &list)
		for _, r := range list {
			if r.ID == runID && r.Status == want {
				return
			}
		}
		time.Sleep(40 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for run %s to reach %s", runID, want)
}

// TestUnattendedLoopSoak deterministically verifies smind's self-driving
// multi-cycle development loop (#1225) and goal/spend/autonomy integration (#1571):
//   - Existing-chat automation targets the standing supervisor chat across
//     multiple cycles (idle and post-restart), preserving its sticky profile
//     and linking audit rows to delivered runs;
//   - Child peer completion triggers builder gate verification on handoff.submit
//     and delivers an exactly-once [child event] notice to the parent chat;
//   - Simulated daemon restart (closing and reopening the same SQLite store,
//     event dispatcher, follow consumer, automation engine, and wsapi server)
//     preserves the durable follow cursor and delivers pending child_event
//     notices with zero duplicate wakes and zero lost child events;
//   - Goal autonomy gating (L0 refuse, L1 Inbox decision + immediate inbox.act,
//     L3 auto-approve) and multi-cycle goal spend ledger rollups stay accurate
//     across the restart boundary.
func TestUnattendedLoopSoak(t *testing.T) {
	testutil.Integration(t)

	// Enable automations in the package-level config hook for this test.
	oldAutoCfg := configAutomations
	configAutomations = func() config.AutomationsConfig {
		return config.AutomationsConfig{Enabled: true, MaxBudgetUSD: 50}
	}
	t.Cleanup(func() { configAutomations = oldAutoCfg })

	// Create a real git repo with a workspace-owned builder gate (.smind/gate.json).
	repo := newTestRepo(t)
	if err := os.MkdirAll(filepath.Join(repo, "scripts"), 0o755); err != nil {
		t.Fatal(err)
	}
	verifySh := "#!/bin/sh\nif [ ! -f PASS_MARKER ]; then echo 'VERIFY: FAIL'; exit 1; fi\necho 'VERIFY: PASS'\nexit 0\n"
	if err := os.WriteFile(filepath.Join(repo, "scripts", "verify.sh"), []byte(verifySh), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(repo, ".smind"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, ".smind", "gate.json"), []byte(`{"command":"sh scripts/verify.sh","timeoutSec":60}`), 0o644); err != nil {
		t.Fatal(err)
	}
	runGitT(t, repo, "add", ".")
	runGitT(t, repo, "commit", "-m", "add builder gate")

	tmp := t.TempDir()
	dbPath := filepath.Join(tmp, "smind.db")
	acctDBPath := filepath.Join(tmp, "accounts.db")
	homeDir := filepath.Join(tmp, "home")
	const token = "soak-tok"

	inst1 := bootSoakInstance(t, dbPath, acctDBPath, homeDir, token)
	ws1 := dialWS(t, inst1.srv, token)
	seq := 0

	// 1. Provision workspace, profiles, goal, and standing supervisor task/chat.
	var wsRow struct {
		ID int64 `json:"id"`
	}
	soakMustCall(t, ws1, &seq, "workspace.create", map[string]any{"path": repo, "title": "soak-repo", "routingPolicy": "hard"}, &wsRow)

	orchTrue := true
	var supProf, peerProf struct {
		ID int64 `json:"id"`
	}
	soakMustCall(t, ws1, &seq, "profile.create", map[string]any{
		"name": "soak-supervisor", "provider": "glm", "model": "fake-model-a",
		"permissionMode": "default", "orchestrationTools": &orchTrue,
	}, &supProf)
	soakMustCall(t, ws1, &seq, "profile.create", map[string]any{
		"name": "soak-peer", "provider": "glm", "model": "fake-model-a",
		"permissionMode": "default",
	}, &peerProf)

	var goalOut struct {
		Goal struct {
			ID int64 `json:"id"`
		} `json:"goal"`
	}
	soakMustCall(t, ws1, &seq, "goal.create", map[string]any{
		"goal": map[string]any{
			"title": "Unattended Loop Soak", "pack": "engineering",
			"budgetUsd": 10.0, "autonomy": "L0",
		},
	}, &goalOut)
	goalID := goalOut.Goal.ID
	soakMustCall(t, ws1, &seq, "goal.setState", map[string]any{"id": goalID, "state": "active"}, nil)
	soakMustCall(t, ws1, &seq, "goal.setPrices", map[string]any{
		"prices": []map[string]any{{"model": "fake-model-a", "inputPerMTok": 10.0, "outputPerMTok": 30.0}},
	}, nil)

	var supTask struct {
		ID           int64   `json:"id"`
		WorktreePath *string `json:"worktreePath"`
	}
	soakMustCall(t, ws1, &seq, "task.create", map[string]any{
		"workspaceId": wsRow.ID, "title": "Standing Supervisor", "profileId": supProf.ID,
	}, &supTask)
	var supChats []struct {
		ID int64 `json:"ID"`
	}
	soakMustCall(t, ws1, &seq, "chat.list", map[string]any{"taskId": supTask.ID}, &supChats)
	supChatID := supChats[0].ID
	supWT := *supTask.WorktreePath
	soakMustCall(t, ws1, &seq, "goal.linkTask", map[string]any{"goalId": goalID, "taskId": supTask.ID}, nil)

	// Seed run (held) to establish sticky profile and exercise L0/L1/L3 autonomy gating.
	if err := os.WriteFile(filepath.Join(supWT, "scenario"), []byte("hold"), 0o644); err != nil {
		t.Fatal(err)
	}
	var seedStart struct {
		RunID string `json:"runId"`
	}
	soakMustCall(t, ws1, &seq, "run.start", map[string]any{
		"taskId": supTask.ID, "chatId": supChatID, "provider": "glm",
		"model": "fake-model-a", "profileId": supProf.ID, "permissionMode": "default",
		"prompt": "Seed standing supervisor",
	}, &seedStart)
	soakWaitRunStatus(t, ws1, &seq, supTask.ID, seedStart.RunID, string(runs.StatusRunning))
	waitForFile(t, filepath.Join(supWT, "session-init-method"))

	// Prime the inbox cache before goal.submitPlan so we verify inbox cache invalidation.
	soakMustCall(t, ws1, &seq, "inbox.list", map[string]any{}, nil)

	agentWS := dialWS(t, inst1.srv, token)
	agentSeq := 0
	soakMustCall(t, agentWS, &agentSeq, "session.identify", map[string]any{"runId": seedStart.RunID}, nil)
	planParams := map[string]any{
		"goalId": goalID,
		"plan": map[string]any{
			"summary": "Soak autopilot plan",
			"items": []map[string]any{
				{"title": "Deliver cycle work", "function": "engineering", "scope": "internal/wsapi", "effect": "internal", "size": "S"},
			},
		},
	}
	// L0 must refuse goal.submitPlan.
	if err := soakCall(t, agentWS, &agentSeq, "goal.submitPlan", planParams, nil); err == nil {
		t.Fatal("L0 goal.submitPlan succeeded, want refusal")
	}
	// L1 raises a waiting plan + plan_approval decision immediately actionable via inbox.act.
	soakMustCall(t, ws1, &seq, "goal.edit", map[string]any{"id": goalID, "edit": map[string]any{"autonomy": "L1"}}, nil)
	var l1Plan struct {
		Plan struct {
			State string `json:"state"`
		} `json:"plan"`
		Decision *struct {
			ID int64 `json:"id"`
		} `json:"decision"`
	}
	soakMustCall(t, agentWS, &agentSeq, "goal.submitPlan", planParams, &l1Plan)
	if l1Plan.Plan.State != "waiting" || l1Plan.Decision == nil {
		t.Fatalf("L1 submitPlan = %+v, want waiting + decision", l1Plan)
	}
	soakMustCall(t, ws1, &seq, "inbox.act", map[string]any{
		"key": fmt.Sprintf("goal_decision:%d", l1Plan.Decision.ID), "option": "reject",
	}, nil)
	// L3 auto-approves cleanly without Human intervention.
	soakMustCall(t, ws1, &seq, "goal.edit", map[string]any{"id": goalID, "edit": map[string]any{"autonomy": "L3"}}, nil)
	var l3Plan struct {
		Plan struct {
			State string `json:"state"`
		} `json:"plan"`
	}
	soakMustCall(t, agentWS, &agentSeq, "goal.submitPlan", planParams, &l3Plan)
	if l3Plan.Plan.State != "approved" {
		t.Fatalf("L3 submitPlan state = %q, want approved", l3Plan.Plan.State)
	}
	_ = agentWS.Close()

	if err := os.WriteFile(filepath.Join(supWT, "release"), []byte("go"), 0o644); err != nil {
		t.Fatal(err)
	}
	soakWaitRunStatus(t, ws1, &seq, supTask.ID, seedStart.RunID, string(runs.StatusDone))
	_ = os.Remove(filepath.Join(supWT, "release"))
	if err := os.WriteFile(filepath.Join(supWT, "scenario"), []byte("usage in=1000 out=500 used=1500 size=100000 cost=0.10 currency=USD"), 0o644); err != nil {
		t.Fatal(err)
	}

	seenSup := map[string]bool{seedStart.RunID: true}

	// Create existing-chat automation targeting the standing supervisor chat.
	var autoOut struct {
		ID int64 `json:"id"`
	}
	soakMustCall(t, ws1, &seq, "automation.create", map[string]any{
		"name":        "standing-supervisor-soak",
		"workspaceId": wsRow.ID,
		"signal":      map[string]any{"kind": "cron", "cron": "0 * * * *"},
		"target":      map[string]any{"taskId": supTask.ID, "chatId": supChatID},
		"template": map[string]any{
			"profileId": supProf.ID, "model": "fake-model-a",
			"titleTemplate": "tick", "promptTemplate": "Supervisor tick",
		},
		"rails": map[string]any{"maxRunsPerHour": 12},
	}, &autoOut)
	autoID := autoOut.ID
	soakMustCall(t, ws1, &seq, "automation.enable", map[string]any{"id": autoID}, nil)

	runPeerCycle := func(ws *websocket.Conn, cycle int, peerScenario string) string {
		t.Helper()
		var child struct {
			ID           int64   `json:"id"`
			WorktreePath *string `json:"worktreePath"`
		}
		soakMustCall(t, ws, &seq, "task.create", map[string]any{
			"workspaceId": wsRow.ID, "parentTaskId": supTask.ID,
			"title": fmt.Sprintf("Cycle %d Peer", cycle), "profileId": peerProf.ID,
		}, &child)
		wt := *child.WorktreePath
		if err := os.WriteFile(filepath.Join(wt, "PASS_MARKER"), []byte("ok\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		fileName := fmt.Sprintf("cycle%d.txt", cycle)
		if err := os.WriteFile(filepath.Join(wt, fileName), []byte("deliverable\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		runGitT(t, wt, "add", "PASS_MARKER", fileName)
		runGitT(t, wt, "commit", "-m", fmt.Sprintf("cycle %d commit", cycle))
		baseSHA := strings.TrimSpace(gitIn(t, wt, "rev-parse", "HEAD~1"))
		sha := strings.TrimSpace(gitIn(t, wt, "rev-parse", "HEAD"))

		if err := os.WriteFile(filepath.Join(wt, "scenario"), []byte(peerScenario), 0o644); err != nil {
			t.Fatal(err)
		}
		var start struct {
			RunID string `json:"runId"`
		}
		soakMustCall(t, ws, &seq, "run.start", map[string]any{
			"taskId": child.ID, "provider": "glm", "model": "fake-model-a",
			"profileId": peerProf.ID, "permissionMode": "default",
			"prompt": fmt.Sprintf("Run cycle %d", cycle),
		}, &start)
		if peerScenario == "hold" {
			soakWaitRunStatus(t, ws, &seq, child.ID, start.RunID, string(runs.StatusRunning))
			waitForFile(t, filepath.Join(wt, "session-init-method"))
		} else {
			soakWaitRunStatus(t, ws, &seq, child.ID, start.RunID, string(runs.StatusDone))
		}

		var ho struct {
			Stored bool `json:"stored"`
			Gate   *struct {
				State string `json:"state"`
			} `json:"gate"`
		}
		soakMustCall(t, ws, &seq, "handoff.submit", map[string]any{
			"runId": start.RunID, "outcome": "delivered",
			"summary": fmt.Sprintf("Cycle %d delivered", cycle),
			"candidate": map[string]any{
				"commit": sha, "base": baseSHA, "changedPaths": []string{"PASS_MARKER", fileName},
			},
			"verification": map[string]any{
				"verified": []string{"sh scripts/verify.sh: PASS"}, "untested": []string{}, "failed": []string{}, "unknown": []string{},
			},
			"residualRisk": "none", "ownership": "gives up write scope",
		}, &ho)
		if !ho.Stored || ho.Gate == nil || ho.Gate.State != "PASS" {
			t.Fatalf("cycle %d builder gate = %+v, want stored + PASS", cycle, ho)
		}
		if peerScenario == "hold" {
			if err := os.WriteFile(filepath.Join(wt, "release"), []byte("go"), 0o644); err != nil {
				t.Fatal(err)
			}
			soakWaitRunStatus(t, ws, &seq, child.ID, start.RunID, string(runs.StatusDone))
		}
		return start.RunID
	}

	// ==================== CYCLE 1 ====================
	soakMustCall(t, ws1, &seq, "automation.fire", map[string]any{"id": autoID}, nil)
	supC1 := soakWaitRun(t, ws1, &seq, supTask.ID, seenSup, func(r soakRunView) bool { return r.Origin == "automation" }, "cycle 1 automation run")
	if supC1.ProfileID != supProf.ID {
		t.Fatalf("cycle 1 sticky profile = %d, want %d", supC1.ProfileID, supProf.ID)
	}
	peer1Run := runPeerCycle(ws1, 1, "hold")
	_ = soakWaitRun(t, ws1, &seq, supTask.ID, seenSup, func(r soakRunView) bool {
		return strings.Contains(r.Prompt, "[child event]") && strings.Contains(r.Prompt, peer1Run)
	}, "cycle 1 parent [child event] wake")

	// ==================== CYCLE 2 (SIMULATED DAEMON RESTART MID-FLIGHT) ====================
	soakMustCall(t, ws1, &seq, "automation.fire", map[string]any{"id": autoID}, nil)
	_ = soakWaitRun(t, ws1, &seq, supTask.ID, seenSup, func(r soakRunView) bool { return r.Origin == "automation" }, "cycle 2 automation run")

	// Hold standing supervisor busy so Child 2's [child event] queues durably before restart.
	if err := os.WriteFile(filepath.Join(supWT, "scenario"), []byte("hold"), 0o644); err != nil {
		t.Fatal(err)
	}
	var holdStart struct {
		RunID string `json:"runId"`
	}
	soakMustCall(t, ws1, &seq, "run.start", map[string]any{
		"taskId": supTask.ID, "chatId": supChatID, "provider": "glm",
		"model": "fake-model-a", "profileId": supProf.ID, "permissionMode": "default",
		"prompt": "Supervisor busy work during cycle 2",
	}, &holdStart)
	seenSup[holdStart.RunID] = true
	soakWaitRunStatus(t, ws1, &seq, supTask.ID, holdStart.RunID, string(runs.StatusRunning))
	waitForFile(t, filepath.Join(supWT, "session-init-method"))

	peer2Run := runPeerCycle(ws1, 2, "hold")

	// Wait until FollowConsumer claims the notice and durably enqueues child_event in chat_queue.
	deadline := time.Now().Add(15 * time.Second)
	for {
		items, err := inst1.db.ListChatQueue(supChatID)
		if err == nil {
			var found bool
			for _, it := range items {
				if it.Status == store.ChatQueueStatusQueued && it.Source == store.ChatQueueSourceChildEvent {
					found = true
					break
				}
			}
			if found {
				break
			}
		}
		if time.Now().After(deadline) {
			t.Fatal("timed out waiting for child_event to queue durably before restart")
		}
		time.Sleep(40 * time.Millisecond)
	}

	var preCursor int64
	if err := inst1.db.DB().QueryRow(`SELECT cursor FROM event_consumers WHERE name = ?`, runs.FollowConsumerName).Scan(&preCursor); err != nil {
		t.Fatalf("read pre-restart follow cursor: %v", err)
	}
	if preCursor <= 0 {
		t.Fatalf("pre-restart follow cursor = %d, want > 0", preCursor)
	}

	// Simulate full daemon restart: shut down Instance #1 (closing SQLite),
	// restore supervisor usage scenario, and boot Instance #2 over the same DB.
	_ = ws1.Close()
	inst1.shutdown()

	_ = os.Remove(filepath.Join(supWT, "release"))
	if err := os.WriteFile(filepath.Join(supWT, "scenario"), []byte("usage in=1200 out=600 used=1800 size=100000 cost=0.15 currency=USD"), 0o644); err != nil {
		t.Fatal(err)
	}

	inst2 := bootSoakInstance(t, dbPath, acctDBPath, homeDir, token)
	ws2 := dialWS(t, inst2.srv, token)

	// Pending [child event] for peer2Run must deliver cleanly after restart.
	_ = soakWaitRun(t, ws2, &seq, supTask.ID, seenSup, func(r soakRunView) bool {
		return strings.Contains(r.Prompt, "[child event]") && strings.Contains(r.Prompt, peer2Run)
	}, "cycle 2 post-restart parent [child event] wake")

	var postCursor int64
	if err := inst2.db.DB().QueryRow(`SELECT cursor FROM event_consumers WHERE name = ?`, runs.FollowConsumerName).Scan(&postCursor); err != nil {
		t.Fatalf("read post-restart follow cursor: %v", err)
	}
	if postCursor < preCursor {
		t.Fatalf("follow cursor regressed across restart: %d < %d", postCursor, preCursor)
	}

	// Re-running startup sweep + queue delivery must be idempotent (zero duplicate wakes).
	inst2.api.Runs.FollowConsumer().Sweep(context.Background())
	inst2.api.Runs.DeliverQueued()

	// ==================== CYCLE 3 (POST-RESTART + USAGE ATTRIBUTION) ====================
	soakMustCall(t, ws2, &seq, "automation.fire", map[string]any{"id": autoID}, nil)
	_ = soakWaitRun(t, ws2, &seq, supTask.ID, seenSup, func(r soakRunView) bool { return r.Origin == "automation" }, "cycle 3 automation run")
	peer3Run := runPeerCycle(ws2, 3, "usage in=2000 out=800 used=2800 size=100000 cost=0.25 currency=USD")
	_ = soakWaitRun(t, ws2, &seq, supTask.ID, seenSup, func(r soakRunView) bool {
		return strings.Contains(r.Prompt, "[child event]") && strings.Contains(r.Prompt, peer3Run)
	}, "cycle 3 parent [child event] wake")

	// Allow debounce window to pass so any stray duplicate wake would surface.
	time.Sleep(300 * time.Millisecond) // sleep-ok: let the 100ms notify debounce expire to confirm zero stray duplicate wakes

	// ==================== FINAL INVARIANT VERIFICATION ====================
	var allSupRuns []soakRunView
	soakMustCall(t, ws2, &seq, "run.list", map[string]any{"taskId": supTask.ID}, &allSupRuns)
	wakeByPeer := map[string]int{peer1Run: 0, peer2Run: 0, peer3Run: 0}
	totalWakes := 0
	for _, r := range allSupRuns {
		if strings.Contains(r.Prompt, "[child event]") {
			totalWakes++
			for pid := range wakeByPeer {
				if strings.Contains(r.Prompt, pid) {
					wakeByPeer[pid]++
				}
			}
		}
	}
	for pid, cnt := range wakeByPeer {
		if cnt != 1 {
			t.Errorf("peer run %s parent wake count = %d, want exactly 1", pid, cnt)
		}
	}
	if totalWakes != 3 {
		t.Fatalf("total [child event] wakes = %d, want exactly 3 (zero duplicates, zero lost)", totalWakes)
	}

	var noticeCount int
	if err := inst2.db.DB().QueryRow(`SELECT COUNT(*) FROM follow_notices`).Scan(&noticeCount); err != nil {
		t.Fatalf("count follow_notices: %v", err)
	}
	if noticeCount != 3 {
		t.Fatalf("follow_notices count = %d, want 3", noticeCount)
	}

	// Verify multi-cycle goal spend ledger rollup across supervisor + child tasks + restart.
	var goalGet struct {
		Spend struct {
			Total struct {
				ReportedUSD float64 `json:"reportedUsd"`
				Runs        int     `json:"runs"`
			} `json:"total"`
			Level string `json:"level"`
		} `json:"spend"`
	}
	soakMustCall(t, ws2, &seq, "goal.get", map[string]any{"id": goalID}, &goalGet)
	if goalGet.Spend.Total.Runs < 10 {
		t.Fatalf("goal attributed runs = %d, want >= 10 across 3 cycles", goalGet.Spend.Total.Runs)
	}
	if goalGet.Spend.Total.ReportedUSD < 0.99 || goalGet.Spend.Total.ReportedUSD > 1.01 {
		t.Fatalf("goal reportedUsd = %.4f, want 1.0000 ($0.10*3 + $0.15*3 + $0.25)", goalGet.Spend.Total.ReportedUSD)
	}
	if goalGet.Spend.Level != "under" {
		t.Fatalf("goal spend level = %q, want under", goalGet.Spend.Level)
	}

	// Verify automation audit linked every cycle firing cleanly.
	var audit struct {
		Rows []struct {
			Decision string `json:"decision"`
			RunID    string `json:"runId"`
		} `json:"rows"`
	}
	soakMustCall(t, ws2, &seq, "automation.audit", map[string]any{"id": autoID, "limit": 20}, &audit)
	if len(audit.Rows) != 3 {
		t.Fatalf("automation audit rows = %d, want 3", len(audit.Rows))
	}
	for idx, row := range audit.Rows {
		if row.Decision != store.AuditFire || row.RunID == "" {
			t.Fatalf("audit row[%d] = %+v, want decision=fire with linked runId", idx, row)
		}
	}
}
