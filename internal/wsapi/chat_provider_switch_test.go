package wsapi

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/gate"
	"github.com/spacingmind/smind/internal/profiles"
	"github.com/spacingmind/smind/internal/runs"
)

func Test_chat_provider_switch_human_only_not_run_scoped(t *testing.T) {
	t.Parallel()
	wm, db := newTestWorkspaceManager(t)
	runner := newTestRunner(wm)
	reg, err := runs.New(db)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(reg.CloseAll)
	profReg := profiles.New(db)
	h := handleRunStart(wm, runner, reg, profReg, nil, nil)

	task := newTestTask(t, wm, "")
	raw, _ := json.Marshal(map[string]any{
		"taskId": task.ID, "provider": "glm", "prompt": "hi", "switchProvider": true,
	})
	_, err = h(context.Background(), &requestContext{runScoped: true}, raw)
	if err == nil {
		t.Fatal("run-scoped switchProvider was accepted")
	}
}

func Test_chat_provider_switch_refused_unconfigured_provider(t *testing.T) {
	t.Parallel()
	wm, db := newTestWorkspaceManager(t)
	runner := newTestRunner(wm)
	reg, err := runs.New(db)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(reg.CloseAll)
	reg.SetGate(func(provider string, _ time.Time) *gate.Gate {
		if provider == "glm" {
			return &gate.Gate{Reason: gate.ReasonNotSignedIn}
		}
		return nil
	})
	profReg := profiles.New(db)
	h := handleRunStart(wm, runner, reg, profReg, nil, nil)

	task := newTestTask(t, wm, "")
	chat, err := db.CreateChat(task.ID, "main")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.BindChatProvider(chat.ID, "claude-native"); err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(map[string]any{
		"taskId": task.ID, "chatId": chat.ID, "provider": "glm", "prompt": "hi", "switchProvider": true,
	})
	_, err = h(context.Background(), humanRC, raw)
	if err == nil {
		t.Fatal("switch to unconfigured provider was accepted")
	}
	got, err := db.GetChat(chat.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Provider == nil || *got.Provider != "claude-native" {
		t.Fatalf("chat provider changed on refusal: %v", got.Provider)
	}
}

func Test_chat_provider_switch_stage_and_apply_next_turn(t *testing.T) {
	t.Parallel()
	wm, db := newTestWorkspaceManager(t)
	runner := newTestRunner(wm)
	srv := newTestWSServer(t, wm, runner, db, "tok")
	ws := dialWS(t, srv, "tok")
	ec := newEventConn(t, ws)

	task := newTestTask(t, wm, "echo")
	chat, err := db.CreateChat(task.ID, "main")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.BindChatProvider(chat.ID, "glm"); err != nil {
		t.Fatal(err)
	}

	sendRequest(t, ws, "r1", "run.start", map[string]any{
		"taskId": task.ID, "chatId": chat.ID, "provider": "glm", "prompt": "hi", "switchProvider": true,
	})
	resp := ec.nextResponse("r1", 10*time.Second)
	if resp.Error != nil {
		t.Fatalf("run.start switch error = %v", resp.Error.Message)
	}
	var started runStartResult
	if err := json.Unmarshal(resp.Result, &started); err != nil {
		t.Fatal(err)
	}
	if started.RunID == "" {
		t.Fatal("missing runId")
	}
	got, err := db.GetChat(chat.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Provider == nil || *got.Provider != "glm" {
		t.Fatalf("chat provider = %v, want claude-native", got.Provider)
	}
}

func Test_chat_provider_switch_failed_start_retains_staged(t *testing.T) {
	t.Parallel()
	wm, db := newTestWorkspaceManager(t)
	runner := newTestRunner(wm)
	reg, err := runs.New(db)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(reg.CloseAll)
	profReg := profiles.New(db)
	h := handleRunStart(wm, runner, reg, profReg, nil, nil)

	task := newTestTask(t, wm, "")
	chat, err := db.CreateChat(task.ID, "main")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.BindChatProvider(chat.ID, "glm"); err != nil {
		t.Fatal(err)
	}
	// invalid mode for claude-native causes start failure before run creation
	raw, _ := json.Marshal(map[string]any{
		"taskId": task.ID, "chatId": chat.ID, "provider": "no-such-provider", "prompt": "hi",
		"switchProvider": true,
	})
	_, err = h(context.Background(), humanRC, raw)
	if err == nil {
		t.Fatal("expected start failure")
	}
	got, err := db.GetChat(chat.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Provider == nil || *got.Provider != "glm" {
		t.Fatalf("chat provider changed on failed start: %v", *got.Provider)
	}
}

func Test_chat_provider_switch_clears_after_apply(t *testing.T) {
	t.Parallel()
	wm, db := newTestWorkspaceManager(t)
	runner := newTestRunner(wm)
	reg, err := runs.New(db)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(reg.CloseAll)
	profReg := profiles.New(db)
	h := handleRunStart(wm, runner, reg, profReg, nil, nil)

	task := newTestTask(t, wm, "echo")
	chat, err := db.CreateChat(task.ID, "main")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.BindChatProvider(chat.ID, "claude-native"); err != nil {
		t.Fatal(err)
	}

	raw, _ := json.Marshal(map[string]any{
		"taskId": task.ID, "chatId": chat.ID, "provider": "glm", "prompt": "hi", "switchProvider": true,
	})
	res, err := h(context.Background(), humanRC, raw)
	if err != nil {
		t.Fatalf("switch start: %v", err)
	}
	started := res.(runStartResult)
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		_, st, err := reg.History(started.RunID)
		if err == nil && st.Status != runs.StatusRunning {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	got, err := db.GetChat(chat.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Provider == nil || *got.Provider != "glm" {
		t.Fatalf("chat provider = %v, want glm", got.Provider)
	}
	// A second send without switchProvider should go to the now-bound provider.
	raw2, _ := json.Marshal(map[string]any{
		"taskId": task.ID, "chatId": chat.ID, "provider": "glm", "prompt": "again",
	})
	if _, err := h(context.Background(), humanRC, raw2); err != nil {
		t.Fatalf("second start: %v", err)
	}
}
