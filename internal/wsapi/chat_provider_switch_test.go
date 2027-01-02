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
