package wsapi

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/spacingmind/smind/internal/runs"
	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/taskrunner"
)

func Test_run_start_refused_for_a_busy_folder_answers_folder_busy(t *testing.T) {
	wm, st := newTestWorkspaceManager(t)
	ws, err := st.CreateWorkspaceWithVcs(t.TempDir(), "Folder", "hard", store.VcsNone)
	if err != nil {
		t.Fatal(err)
	}
	makeTask := func(title string) store.Task {
		t.Helper()
		task, err := st.CreateTask(store.Task{WorkspaceID: ws.ID, Title: title, Status: "created", InPlace: true, WorktreePath: &ws.Path})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := st.CreateChat(task.ID, "Chat"); err != nil {
			t.Fatal(err)
		}
		return task
	}
	holder, waiting := makeTask("Fix login"), makeTask("Waiting")
	if err := os.WriteFile(filepath.Join(ws.Path, "scenario"), []byte("hang"), 0600); err != nil {
		t.Fatal(err)
	}
	reg, err := runs.New(st)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(reg.CloseAll)
	runner := newTestRunner(wm)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if _, err := reg.Start(ctx, wm, runner, holder.ID, 0, taskrunner.ProviderGLM, "hello", taskrunner.PermissionSettings{}, ""); err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(map[string]any{"taskId": waiting.ID, "provider": "glm", "prompt": "hello", "whenBusy": "reject"})
	if err != nil {
		t.Fatal(err)
	}
	_, err = handleRunStart(wm, runner, reg, nil, nil, nil)(ctx, nil, raw)
	if err == nil {
		t.Fatal("second start succeeded in a busy folder")
	}
	for name, refusal := range map[string]error{"direct": err, "wrapped": fmt.Errorf("request: %w", err)} {
		t.Run(name, func(t *testing.T) {
			wire := codedError(refusal)
			if wire.Code != "folder_busy" {
				t.Fatalf("code = %q, error = %v", wire.Code, refusal)
			}
			data, err := json.Marshal(wire.Data)
			if err != nil {
				t.Fatal(err)
			}
			want := fmt.Sprintf(`{"taskId":%d,"title":%q}`, holder.ID, holder.Title)
			if string(data) != want {
				t.Fatalf("data = %s, want %s", data, want)
			}
		})
	}
}
