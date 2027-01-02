package wsapi

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/store"
)

// Tests for ADR 0009's eight lifecycle topics: each mutation path emits
// exactly one event with the documented full-entity (or id+scope, for
// deletes) payload, and a second client subscribed to the same topic
// receives it independently -- the actual gap (cross-client staleness,
// gap-matrix.md item 8) this is fixing.

func TestEvents_WorkspaceDeletedIsRootOnlyCascade(t *testing.T) {
	t.Parallel()
	wm, db := newTestWorkspaceManager(t)
	runner := newTestRunner(wm)
	srv := newTestWSServer(t, wm, runner, db, "tok")
	ec := newEventConn(t, dialWS(t, srv, "tok"))
	ec.subscribe("sub", TopicWorkspaceDeleted, TopicSpaceDeleted, TopicTaskDeleted)

	task := newTestTask(t, wm, "")
	sp, err := wm.CreateSpace(task.WorkspaceID, "S", "")
	if err != nil {
		t.Fatalf("CreateSpace() error = %v", err)
	}
	if _, err := wm.CreateTask(task.WorkspaceID, &sp.ID, "Task2"); err != nil {
		t.Fatalf("CreateTask() error = %v", err)
	}

	sendRequest(t, ec.ws, "del", "workspace.delete", map[string]any{"id": task.WorkspaceID})
	if resp := ec.nextResponse("del", 5*time.Second); resp.Error != nil {
		t.Fatalf("workspace.delete error = %v", resp.Error.Message)
	}

	ev := ec.nextEvent(5 * time.Second)
	if ev.Topic != TopicWorkspaceDeleted {
		t.Fatalf("event topic = %q, want %q (cascaded space/task deletes must not publish their own events)", ev.Topic, TopicWorkspaceDeleted)
	}
	var p workspaceDeletedPayload
	decodePayload(t, ev, &p)
	if p.ID != task.WorkspaceID {
		t.Fatalf("workspace.deleted payload id = %d, want %d", p.ID, task.WorkspaceID)
	}
	// Only the one root event: no space.deleted/task.deleted followed it.
	ec.expectNoEvent(300 * time.Millisecond)
}

func TestEvents_SpaceDeletedCascadesWithoutPerTaskEvents(t *testing.T) {
	t.Parallel()
	wm, db := newTestWorkspaceManager(t)
	runner := newTestRunner(wm)
	srv := newTestWSServer(t, wm, runner, db, "tok")
	ec := newEventConn(t, dialWS(t, srv, "tok"))
	ec.subscribe("sub", TopicSpaceDeleted, TopicTaskDeleted)

	task := newTestTask(t, wm, "")
	sp, err := wm.CreateSpace(task.WorkspaceID, "S", "")
	if err != nil {
		t.Fatalf("CreateSpace() error = %v", err)
	}
	if _, err := wm.CreateTask(task.WorkspaceID, &sp.ID, "Task2"); err != nil {
		t.Fatalf("CreateTask() error = %v", err)
	}

	sendRequest(t, ec.ws, "del", "space.delete", map[string]any{"id": sp.ID})
	if resp := ec.nextResponse("del", 5*time.Second); resp.Error != nil {
		t.Fatalf("space.delete error = %v", resp.Error.Message)
	}

	ev := ec.nextEvent(5 * time.Second)
	if ev.Topic != TopicSpaceDeleted {
		t.Fatalf("event topic = %q, want %q (cascaded task delete must not publish its own event)", ev.Topic, TopicSpaceDeleted)
	}
	var p spaceDeletedPayload
	decodePayload(t, ev, &p)
	if p.ID != sp.ID || p.WorkspaceID != task.WorkspaceID {
		t.Fatalf("space.deleted payload = %+v, want id %d workspaceId %d", p, sp.ID, task.WorkspaceID)
	}
	ec.expectNoEvent(300 * time.Millisecond)
}

func TestEvents_TaskCreatedSubscribeAndReceive(t *testing.T) {
	t.Parallel()
	wm, db := newTestWorkspaceManager(t)
	runner := newTestRunner(wm)
	srv := newTestWSServer(t, wm, runner, db, "tok")
	ec := newEventConn(t, dialWS(t, srv, "tok"))
	ec.subscribe("sub", TopicTaskCreated)

	repo := newTestRepo(t)
	ws, err := wm.CreateWorkspace(repo, "W", "hard", nil)
	if err != nil {
		t.Fatalf("CreateWorkspace() error = %v", err)
	}

	sendRequest(t, ec.ws, "create", "task.create", map[string]any{
		"workspaceId": ws.ID, "title": "Task",
	})
	resp := ec.nextResponse("create", 5*time.Second)
	if resp.Error != nil {
		t.Fatalf("task.create error = %v", resp.Error.Message)
	}
	var created store.Task
	if err := json.Unmarshal(resp.Result, &created); err != nil {
		t.Fatalf("decode task.create result: %v", err)
	}

	ev := ec.nextEvent(5 * time.Second)
	if ev.Topic != TopicTaskCreated {
		t.Fatalf("event topic = %q, want %q", ev.Topic, TopicTaskCreated)
	}
	var p taskCreatedPayload
	decodePayload(t, ev, &p)
	if p.Task.ID != created.ID || p.Task.WorkspaceID != ws.ID || p.Task.Status != "created" {
		t.Fatalf("task.created payload = %+v, want the created task %+v", p.Task, created)
	}
	ec.expectNoEvent(300 * time.Millisecond)
}

func TestEvents_TaskArchivedSubscribeAndReceive(t *testing.T) {
	t.Parallel()
	wm, db := newTestWorkspaceManager(t)
	runner := newTestRunner(wm)
	srv := newTestWSServer(t, wm, runner, db, "tok")
	ec := newEventConn(t, dialWS(t, srv, "tok"))

	task := newTestTask(t, wm, "")
	ec.subscribe("sub", TopicTaskArchived)

	sendRequest(t, ec.ws, "arch", "task.archive", map[string]any{"id": task.ID})
	if resp := ec.nextResponse("arch", 5*time.Second); resp.Error != nil {
		t.Fatalf("task.archive error = %v", resp.Error.Message)
	}

	ev := ec.nextEvent(5 * time.Second)
	if ev.Topic != TopicTaskArchived {
		t.Fatalf("event topic = %q, want %q", ev.Topic, TopicTaskArchived)
	}
	var p taskArchivedPayload
	decodePayload(t, ev, &p)
	if p.Task.ID != task.ID || p.Task.Status != "archived" || p.Task.ArchivedAt == nil {
		t.Fatalf("task.archived payload = %+v, want task %d archived with ArchivedAt set", p.Task, task.ID)
	}
	ec.expectNoEvent(300 * time.Millisecond)
}

// TestEvents_TaskArchivedPrecedesTaskStatus pins ADR 0009's ordering
// clause: a client subscribed to both a lifecycle topic and task.status
// sees the lifecycle event first, so the row already exists in the tree
// by the time the status update arrives.
func TestEvents_TaskArchivedPrecedesTaskStatus(t *testing.T) {
	t.Parallel()
	wm, db := newTestWorkspaceManager(t)
	runner := newTestRunner(wm)
	srv := newTestWSServer(t, wm, runner, db, "tok")
	ec := newEventConn(t, dialWS(t, srv, "tok"))

	task := newTestTask(t, wm, "")
	ec.subscribe("sub", TopicTaskArchived, TopicTaskStatus)

	sendRequest(t, ec.ws, "arch", "task.archive", map[string]any{"id": task.ID})
	if resp := ec.nextResponse("arch", 5*time.Second); resp.Error != nil {
		t.Fatalf("task.archive error = %v", resp.Error.Message)
	}

	first := ec.nextEvent(5 * time.Second)
	second := ec.nextEvent(5 * time.Second)
	if first.Topic != TopicTaskArchived || second.Topic != TopicTaskStatus {
		t.Fatalf("event order = [%s, %s], want [%s, %s]", first.Topic, second.Topic, TopicTaskArchived, TopicTaskStatus)
	}
}

// TestEvents_TaskUpdatedOnRunTask exercises RunTask's task.updated event
// by calling Manager.RunTask directly rather than through a wsapi RPC:
// RunTask has no wsapi method wired to it (task.prompt/run.start never
// call it -- see ADR 0009's consequences), so there is no request to drive
// this over the wire yet, but the Notifier contract is still exercised
// end to end through the real event bus a wsapi client is subscribed to.
func TestEvents_TaskUpdatedOnRunTask(t *testing.T) {
	t.Parallel()
	wm, db := newTestWorkspaceManager(t)
	runner := newTestRunner(wm)
	srv := newTestWSServer(t, wm, runner, db, "tok")
	ec := newEventConn(t, dialWS(t, srv, "tok"))
	ec.subscribe("sub", TopicTaskUpdated)

	task := newTestTask(t, wm, "")
	updated, err := wm.RunTask(task.ID)
	if err != nil {
		t.Fatalf("RunTask() error = %v", err)
	}

	ev := ec.nextEvent(5 * time.Second)
	if ev.Topic != TopicTaskUpdated {
		t.Fatalf("event topic = %q, want %q", ev.Topic, TopicTaskUpdated)
	}
	var p taskUpdatedPayload
	decodePayload(t, ev, &p)
	if p.Task.ID != updated.ID || p.Task.Status != "running" {
		t.Fatalf("task.updated payload = %+v, want task %d status running", p.Task, task.ID)
	}
	ec.expectNoEvent(300 * time.Millisecond)
}

// TestEvents_TaskDeletedOnManagerDeleteTask is DeleteTask's counterpart to
// TestEvents_TaskUpdatedOnRunTask: task.delete has no wsapi RPC either
// (only the cascading workspace.delete/space.delete paths are wired), so
// this drives Manager.DeleteTask directly and asserts the event still
// reaches a subscribed connection through the real bus.
func TestEvents_TaskDeletedOnManagerDeleteTask(t *testing.T) {
	t.Parallel()
	wm, db := newTestWorkspaceManager(t)
	runner := newTestRunner(wm)
	srv := newTestWSServer(t, wm, runner, db, "tok")
	ec := newEventConn(t, dialWS(t, srv, "tok"))
	ec.subscribe("sub", TopicTaskDeleted)

	task := newTestTask(t, wm, "")
	if _, err := wm.DeleteTask(task.ID); err != nil {
		t.Fatalf("DeleteTask() error = %v", err)
	}

	ev := ec.nextEvent(5 * time.Second)
	if ev.Topic != TopicTaskDeleted {
		t.Fatalf("event topic = %q, want %q", ev.Topic, TopicTaskDeleted)
	}
	var p taskDeletedPayload
	decodePayload(t, ev, &p)
	if p.ID != task.ID || p.WorkspaceID != task.WorkspaceID || p.SpaceID != nil {
		t.Fatalf("task.deleted payload = %+v, want id %d workspaceId %d spaceId nil", p, task.ID, task.WorkspaceID)
	}
	ec.expectNoEvent(300 * time.Millisecond)
}

// TestEvents_TaskDeletedSpaceIDIsNullNotOmitted pins the delete payload's
// wire shape for an ungrouped task: ADR 0009 documents
// {"id", "workspaceId", "spaceId": 2 | null}, and store.Task.SpaceID
// (carried by task.created/task.archived for the same row) marshals as an
// explicit null. If task.deleted omits the key instead, a client comparing
// the event's spaceId against a task it already holds compares undefined
// against null and never prunes an ungrouped task. Asserted against the raw
// payload map rather than decodePayload, which cannot tell null from absent.
func TestEvents_TaskDeletedSpaceIDIsNullNotOmitted(t *testing.T) {
	t.Parallel()
	wm, db := newTestWorkspaceManager(t)
	runner := newTestRunner(wm)
	srv := newTestWSServer(t, wm, runner, db, "tok")
	ec := newEventConn(t, dialWS(t, srv, "tok"))
	ec.subscribe("sub", TopicTaskDeleted)

	task := newTestTask(t, wm, "")
	if _, err := wm.DeleteTask(task.ID); err != nil {
		t.Fatalf("DeleteTask() error = %v", err)
	}

	ev := ec.nextEvent(5 * time.Second)
	raw, ok := ev.Payload.(map[string]any)
	if !ok {
		t.Fatalf("task.deleted payload = %T, want a JSON object", ev.Payload)
	}
	got, present := raw["spaceId"]
	if !present {
		t.Fatalf("task.deleted payload = %v, want an explicit \"spaceId\" key (null for an ungrouped task)", raw)
	}
	if got != nil {
		t.Fatalf("task.deleted spaceId = %v, want null for an ungrouped task", got)
	}
}

// TestEvents_TaskDeletedCarriesSpaceIDForGroupedTask is the other half of
// the delete payload's scope contract: a task inside a space must report
// that space, since that -- not the workspace -- is the subtree the sidebar
// prunes the row from.
func TestEvents_TaskDeletedCarriesSpaceIDForGroupedTask(t *testing.T) {
	t.Parallel()
	wm, db := newTestWorkspaceManager(t)
	runner := newTestRunner(wm)
	srv := newTestWSServer(t, wm, runner, db, "tok")
	ec := newEventConn(t, dialWS(t, srv, "tok"))

	task := newTestTask(t, wm, "")
	sp, err := wm.CreateSpace(task.WorkspaceID, "S", "")
	if err != nil {
		t.Fatalf("CreateSpace() error = %v", err)
	}
	grouped, err := wm.CreateTask(task.WorkspaceID, &sp.ID, "Grouped")
	if err != nil {
		t.Fatalf("CreateTask() error = %v", err)
	}
	ec.subscribe("sub", TopicTaskDeleted)

	if _, err := wm.DeleteTask(grouped.ID); err != nil {
		t.Fatalf("DeleteTask() error = %v", err)
	}

	ev := ec.nextEvent(5 * time.Second)
	var p taskDeletedPayload
	decodePayload(t, ev, &p)
	if p.ID != grouped.ID || p.WorkspaceID != task.WorkspaceID || p.SpaceID == nil || *p.SpaceID != sp.ID {
		t.Fatalf("task.deleted payload = %+v (spaceId %v), want id %d workspaceId %d spaceId %d",
			p, p.SpaceID, grouped.ID, task.WorkspaceID, sp.ID)
	}
	ec.expectNoEvent(300 * time.Millisecond)
}

// Tests for ADR 0014's three profile.* lifecycle topics: same shape as the
// workspace/space/task coverage above, since internal/profiles.Registry's
// Notifier is wired through the same shared bus.

func TestEvents_ProfileUpdatedSubscribeAndReceive(t *testing.T) {
	t.Parallel()
	wm, db := newTestWorkspaceManager(t)
	runner := newTestRunner(wm)
	srv := newTestWSServer(t, wm, runner, db, "tok")
	t.Cleanup(srv.Close)
	ec := newEventConn(t, dialWS(t, srv, "tok"))

	sendRequest(t, ec.ws, "create", "profile.create", map[string]any{
		"name": "old", "provider": "claude-native",
	})
	var created store.AgentProfile
	if err := json.Unmarshal(ec.nextResponse("create", 5*time.Second).Result, &created); err != nil {
		t.Fatalf("decode profile.create result: %v", err)
	}

	ec.subscribe("sub", TopicProfileUpdated)
	sendRequest(t, ec.ws, "update", "profile.update", map[string]any{
		"id": created.ID, "name": "new", "provider": "glm",
	})
	if resp := ec.nextResponse("update", 5*time.Second); resp.Error != nil {
		t.Fatalf("profile.update error = %v", resp.Error.Message)
	}

	ev := ec.nextEvent(5 * time.Second)
	if ev.Topic != TopicProfileUpdated {
		t.Fatalf("event topic = %q, want %q", ev.Topic, TopicProfileUpdated)
	}
	var p profileUpdatedPayload
	decodePayload(t, ev, &p)
	if p.Profile.Name != "new" || p.Profile.Provider != "glm" {
		t.Fatalf("profile.updated payload = %+v, want updated fields", p.Profile)
	}
}

func TestEvents_ProfileDeletedSubscribeAndReceive(t *testing.T) {
	t.Parallel()
	wm, db := newTestWorkspaceManager(t)
	runner := newTestRunner(wm)
	srv := newTestWSServer(t, wm, runner, db, "tok")
	t.Cleanup(srv.Close)
	ec := newEventConn(t, dialWS(t, srv, "tok"))

	sendRequest(t, ec.ws, "create", "profile.create", map[string]any{
		"name": "throwaway", "provider": "claude-native",
	})
	var created store.AgentProfile
	if err := json.Unmarshal(ec.nextResponse("create", 5*time.Second).Result, &created); err != nil {
		t.Fatalf("decode profile.create result: %v", err)
	}

	ec.subscribe("sub", TopicProfileDeleted)
	sendRequest(t, ec.ws, "delete", "profile.delete", map[string]any{"id": created.ID})
	if resp := ec.nextResponse("delete", 5*time.Second); resp.Error != nil {
		t.Fatalf("profile.delete error = %v", resp.Error.Message)
	}

	ev := ec.nextEvent(5 * time.Second)
	if ev.Topic != TopicProfileDeleted {
		t.Fatalf("event topic = %q, want %q", ev.Topic, TopicProfileDeleted)
	}
	var p profileDeletedPayload
	decodePayload(t, ev, &p)
	if p.ID != created.ID {
		t.Fatalf("profile.deleted payload id = %d, want %d", p.ID, created.ID)
	}
}
