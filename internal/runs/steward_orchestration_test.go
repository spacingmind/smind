package runs

import (
	"fmt"
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/permpolicy"
	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/taskrunner"
)

func TestSupervisorOrchestrationOwnership(t *testing.T) {
	reg, r, _ := startedRun(t, taskrunner.PermissionSettings{})
	own, err := reg.st.GetTask(r.taskID)
	if err != nil {
		t.Fatal(err)
	}
	profile, err := reg.st.CreateAgentProfile(store.AgentProfile{Name: "supervisor-test", Provider: "codex-native"})
	if err != nil {
		t.Fatal(err)
	}
	r.profileID = profile.ID
	d := runPermissionDecider{reg: reg, r: r}
	req := d.policyRequest("ownership", "run Bash", bashDetail("smind task runs 1"))
	if req.OrchestrationScope == nil {
		t.Fatal("Supervisor request has no trusted ownership resolver")
	}
	otherWS, err := reg.st.CreateWorkspace(store.Workspace{Path: t.TempDir(), Title: "other"})
	if err != nil {
		t.Fatal(err)
	}
	newTask := func(ws int64, parent *int64) store.Task {
		t.Helper()
		task, err := reg.st.CreateTask(store.Task{WorkspaceID: ws, ParentTaskID: parent, Title: "scope", Status: "active"})
		if err != nil {
			t.Fatal(err)
		}
		return task
	}
	child := newTask(own.WorkspaceID, &own.ID)
	grandchild := newTask(own.WorkspaceID, &child.ID)
	sibling := newTask(own.WorkspaceID, nil)
	foreign := newTask(otherWS.ID, nil)
	for _, tc := range []struct {
		task store.Task
		want bool
	}{{own, true}, {child, true}, {grandchild, true}, {sibling, false}, {foreign, false}} {
		t.Run(fmt.Sprint(tc.task.ID), func(t *testing.T) {
			chat, err := reg.st.CreateChat(tc.task.ID, "scope")
			if err != nil {
				t.Fatal(err)
			}
			run, err := reg.st.CreateRun(store.Run{ID: fmt.Sprintf("scope-%d", tc.task.ID), TaskID: tc.task.ID, ChatID: chat.ID, Provider: "codex-native", Status: "done", StartedAt: time.Now()})
			if err != nil {
				t.Fatal(err)
			}
			contract, err := reg.st.InsertValidationContract(tc.task.ID, "sha", "{}", "scope", time.Now())
			if err != nil {
				t.Fatal(err)
			}
			validation, err := reg.st.InsertValidation(store.Validation{TaskID: tc.task.ID, ContractID: contract.ID, RunID: run.ID}, time.Now())
			if err != nil {
				t.Fatal(err)
			}
			for kind, id := range map[string]string{"task": fmt.Sprint(tc.task.ID), "chat": fmt.Sprint(chat.ID), "run": run.ID, "validation": fmt.Sprint(validation.ID)} {
				if got := req.OrchestrationScope(kind, id); got != tc.want {
					t.Errorf("%s %s ownership = %v, want %v", kind, id, got, tc.want)
				}
				cmd := map[string]string{"task": "smind task runs ", "chat": "smind task queue ls --chat ", "run": "smind task logs ", "validation": "smind validation show "}[kind] + id
				req.Command = cmd
				if got, why := permpolicy.StewardScope(req); got != tc.want {
					t.Errorf("%q scope = %v (%s), want %v", cmd, got, why, tc.want)
				}
			}
		})
	}
	for _, kind := range []string{"task", "chat", "run", "validation", "unknown"} {
		if req.OrchestrationScope(kind, "999999") || req.OrchestrationScope(kind, "invalid") {
			t.Errorf("%s accepted missing ownership", kind)
		}
	}
	r.profileID = 0
	if d.policyRequest("no-seat", "run Bash", nil).OrchestrationScope != nil {
		t.Fatal("unnamed seat received ownership resolver")
	}
}
