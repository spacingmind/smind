package wsapi

import (
	"context"
	"strings"
	"testing"

	"github.com/spacingmind/smind/internal/runs"
	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/taskrunner"
)

func TestRunStart_TrainsOnDataRefusedOutsideOpenSource(t *testing.T) {
	t.Parallel()
	t.Run("composer_run_start", func(t *testing.T) {
		t.Parallel()
		e := newAttachEnv(t, "short-claude", false)
		var prof struct {
			ID int64 `json:"ID"`
		}
		e.mustCall(t, "profile.create", map[string]any{"name": "oc-free", "provider": "glm", "trainsOnData": true}, &prof)
		env := e.start(t, map[string]any{"profileId": prof.ID})
		if env.Error == nil || env.Error.Code != "workspace_policy" {
			t.Fatalf("err = %+v", env.Error)
		}
		if !strings.Contains(env.Error.Message, "trains on request data") {
			t.Fatalf("message = %q", env.Error.Message)
		}
	})
	t.Run("composer_task_prompt", func(t *testing.T) {
		t.Parallel()
		e := newAttachEnv(t, "short-claude", false)
		var prof struct {
			ID int64 `json:"ID"`
		}
		e.mustCall(t, "profile.create", map[string]any{"name": "oc-free2", "provider": "glm", "trainsOnData": true}, &prof)
		_, err := e.db.SetWorkspacePolicy(e.task.WorkspaceID, store.WorkspacePolicy{
			DataClass:        store.WorkspaceDataClassPrivate,
			DefaultProfileID: &prof.ID,
		})
		if err != nil {
			t.Fatal(err)
		}
		env := e.call(t, "task.prompt", map[string]any{"taskId": e.task.ID, "provider": "glm", "prompt": "hi"})
		if env.Error == nil || env.Error.Code != "workspace_policy" {
			t.Fatalf("err = %+v", env.Error)
		}
	})
	t.Run("automation", func(t *testing.T) {
		t.Parallel()
		e := newAttachEnv(t, "short-claude", false)
		var prof struct {
			ID int64 `json:"ID"`
		}
		e.mustCall(t, "profile.create", map[string]any{"name": "oc-free3", "provider": "glm", "trainsOnData": true}, &prof)
		_, err := e.api.Runs.Start(context.Background(), e.api.wm, e.api.runner, e.task.ID, 0, taskrunner.ProviderGLM, "hi", taskrunner.PermissionSettings{}, "", runs.WithProfile(prof.ID))
		if err == nil || !strings.Contains(err.Error(), "workspace_policy") && !strings.Contains(err.Error(), "trains on request data") {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("validator_seat", func(t *testing.T) {
		t.Parallel()
		e := newAttachEnv(t, "short-claude", false)
		var prof struct {
			ID int64 `json:"ID"`
		}
		e.mustCall(t, "profile.create", map[string]any{"name": "oc-free4", "provider": "glm", "trainsOnData": true}, &prof)
		_, err := e.api.Runs.Start(context.Background(), e.api.wm, e.api.runner, e.task.ID, 0, taskrunner.ProviderGLM, "hi", taskrunner.PermissionSettings{}, "", runs.WithProfile(prof.ID))
		if err == nil || !strings.Contains(err.Error(), "workspace_policy") && !strings.Contains(err.Error(), "trains on request data") {
			t.Fatalf("err = %v", err)
		}
	})
}

func TestRunStart_AllowListCannotOverrideFloor(t *testing.T) {
	t.Parallel()
	e := newAttachEnv(t, "short-claude", false)
	var prof struct {
		ID int64 `json:"ID"`
	}
	e.mustCall(t, "profile.create", map[string]any{"name": "oc-free3", "provider": "glm", "trainsOnData": true}, &prof)
	_, err := e.db.SetWorkspacePolicy(e.task.WorkspaceID, store.WorkspacePolicy{
		DataClass:      store.WorkspaceDataClassPrivate,
		AllowProfiles:  []int64{prof.ID},
		AllowProviders: []string{"glm"},
	})
	if err != nil {
		t.Fatal(err)
	}
	env := e.start(t, map[string]any{"profileId": prof.ID})
	if env.Error == nil || env.Error.Code != "workspace_policy" {
		t.Fatalf("err = %+v", env.Error)
	}
	if !strings.Contains(env.Error.Message, "trains on request data") {
		t.Fatalf("message = %q", env.Error.Message)
	}
}

func TestRunStart_DenyProviderRefused_Typed(t *testing.T) {
	t.Parallel()
	e := newAttachEnv(t, "short-claude", false)
	_, err := e.db.SetWorkspacePolicy(e.task.WorkspaceID, store.WorkspacePolicy{
		DataClass:     store.WorkspaceDataClassOpenSource,
		DenyProviders: []string{"glm"},
	})
	if err != nil {
		t.Fatal(err)
	}
	env := e.start(t, map[string]any{"provider": "glm"})
	if env.Error == nil || env.Error.Code != "workspace_policy" {
		t.Fatalf("err = %+v", env.Error)
	}
	if !strings.Contains(env.Error.Message, "denies provider") {
		t.Fatalf("message = %q", env.Error.Message)
	}
}

func TestRunStart_DefaultProfileAndModelApplied(t *testing.T) {
	t.Parallel()
	e := newAttachEnv(t, "short-claude", false)
	var prof struct {
		ID int64 `json:"ID"`
	}
	e.mustCall(t, "profile.create", map[string]any{"name": "defp", "provider": "glm", "model": "m1"}, &prof)
	_, err := e.db.SetWorkspacePolicy(e.task.WorkspaceID, store.WorkspacePolicy{
		DataClass:        store.WorkspaceDataClassOpenSource,
		DefaultProfileID: &prof.ID,
		DefaultModel:     "m1",
	})
	if err != nil {
		t.Fatal(err)
	}
	runID := e.startOK(t, map[string]any{})
	e.waitRunDone(t, runID)
	row, err := e.db.GetRun(runID)
	if err != nil {
		t.Fatal(err)
	}
	if row.ProfileID != prof.ID {
		t.Fatalf("profile = %d, want %d", row.ProfileID, prof.ID)
	}
	if row.Model != "m1" {
		t.Fatalf("model = %q, want m1", row.Model)
	}
}

func TestWorkspacePolicySet_HumanOnly_AgentRefused(t *testing.T) {
	t.Parallel()
	e := newAttachEnv(t, "short-claude", false)
	// simulate run-scoped caller through handler: direct call with runScoped rc
	rc := &requestContext{runScoped: true, local: true, channel: ChannelLoopback, strictLocal: true}
	_, err := e.api.hs["workspace.policy.set"](context.Background(), rc, mustJSON(t, map[string]any{"workspaceId": e.task.WorkspaceID, "policy": store.DefaultWorkspacePolicy()}))
	if err == nil {
		t.Fatal("expected refusal")
	}
	if !strings.Contains(err.Error(), "not available to agents") {
		t.Fatalf("err = %v", err)
	}
}
