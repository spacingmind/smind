package wsapi

import (
	"encoding/json"
	"path/filepath"
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/workspace"
)

func getTaskView(t *testing.T, api *API, id int64) taskView {
	t.Helper()
	raw, err := budgetCall(t, api, &requestContext{}, "task.get", map[string]any{"id": id})
	if err != nil {
		t.Fatalf("task.get(%d): %v", id, err)
	}
	var v taskView
	if err := json.Unmarshal(raw, &v); err != nil {
		t.Fatalf("unmarshal task.get(%d): %v", id, err)
	}
	return v
}

func findRelation(rels []TaskRelation, typ TaskRelationType, targetID int64) (TaskRelation, bool) {
	for _, r := range rels {
		if r.Type == typ && r.TaskID == targetID {
			return r, true
		}
	}
	return TaskRelation{}, false
}

func TestTaskRelations_HandoffBothEnds(t *testing.T) {
	t.Parallel()
	dbPath := filepath.Join(t.TempDir(), "smind.db")
	db, err := store.Open(dbPath)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	ws, err := db.CreateWorkspace(store.Workspace{Path: t.TempDir(), Title: "smind"})
	if err != nil {
		t.Fatal(err)
	}
	parent, err := db.CreateTask(store.Task{WorkspaceID: ws.ID, Title: "Lead task", Status: "active"})
	if err != nil {
		t.Fatal(err)
	}
	child, err := db.CreateTask(store.Task{WorkspaceID: ws.ID, ParentTaskID: &parent.ID, Title: "Peer task", Status: "active"})
	if err != nil {
		t.Fatal(err)
	}
	chat, err := db.CreateChat(child.ID, "default")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	if _, err := db.CreateRun(store.Run{
		ID: "run-handoff-1", TaskID: child.ID, ChatID: chat.ID,
		Provider: "glm", Prompt: "implement", Status: "done", StartedAt: now,
	}); err != nil {
		t.Fatal(err)
	}
	if err := db.UpsertRunHandoff(store.RunHandoff{
		RunID:        "run-handoff-1",
		TaskID:       child.ID,
		Outcome:      store.HandoffDelivered,
		Summary:      "Implemented feature",
		Candidate:    store.HandoffCandidate{Commit: "1111111111111111111111111111111111111111", Base: "0000000000000000000000000000000000000000"},
		Verify:       store.HandoffVerification{Verified: []string{"go test: pass"}},
		ResidualRisk: "none",
		Ownership:    "given up",
		SubmittedAt:  now,
	}); err != nil {
		t.Fatal(err)
	}
	if err := db.SetRunHandoffReview("run-handoff-1", store.HandoffReviewAccepted, "looks good", now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}

	// Simulate daemon restart by reopening the same SQLite database.
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	db2, err := store.Open(dbPath)
	if err != nil {
		t.Fatalf("reopen store: %v", err)
	}
	t.Cleanup(func() { _ = db2.Close() })

	wm := workspace.New(db2)
	api, _ := newGitTestAPI(t, wm, db2, nil)

	childView := getTaskView(t, api, child.ID)
	parentView := getTaskView(t, api, parent.ID)

	outRel, ok := findRelation(childView.Relations, RelationHandoff, parent.ID)
	if !ok {
		t.Fatalf("child relations = %+v, want outgoing handoff to parent %d", childView.Relations, parent.ID)
	}
	if outRel.Direction != "outgoing" || outRel.State != "accepted" || outRel.RunID != "run-handoff-1" {
		t.Fatalf("child handoff relation = %+v, want outgoing/accepted/run-handoff-1", outRel)
	}
	if outRel.ChatID == nil || *outRel.ChatID != chat.ID {
		t.Fatalf("child handoff chatId = %v, want %d", outRel.ChatID, chat.ID)
	}

	inRel, ok := findRelation(parentView.Relations, RelationHandoff, child.ID)
	if !ok {
		t.Fatalf("parent relations = %+v, want incoming handoff from child %d", parentView.Relations, child.ID)
	}
	if inRel.Direction != "incoming" || inRel.State != "accepted" || inRel.RunID != "run-handoff-1" {
		t.Fatalf("parent handoff relation = %+v, want incoming/accepted/run-handoff-1", inRel)
	}

	// task.tree also exposes the handoff edges for the Agents tab.
	treeRaw, err := budgetCall(t, api, &requestContext{}, "task.tree", map[string]any{"taskId": parent.ID})
	if err != nil {
		t.Fatalf("task.tree: %v", err)
	}
	var tree taskTreeResult
	if err := json.Unmarshal(treeRaw, &tree); err != nil {
		t.Fatalf("unmarshal task.tree: %v", err)
	}
	var foundEdge bool
	for _, e := range tree.Relations {
		if e.Type == RelationHandoff && e.FromTaskID == parent.ID && e.ToTaskID == child.ID && e.State == "accepted" {
			foundEdge = true
		}
	}
	if !foundEdge {
		t.Fatalf("task.tree relations = %+v, want handoff edge %d -> %d", tree.Relations, parent.ID, child.ID)
	}
}

func TestTaskRelations_ValidatesCommit(t *testing.T) {
	t.Parallel()
	dbPath := filepath.Join(t.TempDir(), "smind.db")
	db, err := store.Open(dbPath)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	ws, err := db.CreateWorkspace(store.Workspace{Path: t.TempDir(), Title: "smind"})
	if err != nil {
		t.Fatal(err)
	}
	lead, err := db.CreateTask(store.Task{WorkspaceID: ws.ID, Title: "Lead feature #1175", Status: "active"})
	if err != nil {
		t.Fatal(err)
	}
	valTask, err := db.CreateTask(store.Task{WorkspaceID: ws.ID, ParentTaskID: &lead.ID, Title: "Validator run", Status: "active"})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	contract, err := db.InsertValidationContract(lead.ID, "sha256-abc", `{"v":1}`, "body", now)
	if err != nil {
		t.Fatal(err)
	}
	commitSHA := "deadbeefdeadbeefdeadbeefdeadbeefdeadbeef"
	v, err := db.InsertValidation(store.Validation{
		TaskID:           lead.ID,
		ContractID:       contract.ID,
		ValidatorProfile: "validator-codex",
		CommitSHA:        commitSHA,
		CIState:          "success",
		RunID:            "run-val-1",
		ValidatorTaskID:  &valTask.ID,
	}, now)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.SetValidationVerdict(v.ID, `{"status":"pass"}`, "pass", false, now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}

	// Reopen DB to verify survival across restart.
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	db2, err := store.Open(dbPath)
	if err != nil {
		t.Fatalf("reopen store: %v", err)
	}
	t.Cleanup(func() { _ = db2.Close() })

	wm := workspace.New(db2)
	api, _ := newGitTestAPI(t, wm, db2, nil)

	valView := getTaskView(t, api, valTask.ID)
	leadView := getTaskView(t, api, lead.ID)

	outRel, ok := findRelation(valView.Relations, RelationValidates, lead.ID)
	if !ok {
		t.Fatalf("validator relations = %+v, want outgoing validates to lead %d", valView.Relations, lead.ID)
	}
	if outRel.Direction != "outgoing" || outRel.CommitSHA != commitSHA || outRel.State != "pass" || outRel.ValidationID != v.ID {
		t.Fatalf("validator relation = %+v, want outgoing/commit=%s/pass/id=%d", outRel, commitSHA, v.ID)
	}

	inRel, ok := findRelation(leadView.Relations, RelationValidates, valTask.ID)
	if !ok {
		t.Fatalf("lead relations = %+v, want incoming validates from validator %d", leadView.Relations, valTask.ID)
	}
	if inRel.Direction != "incoming" || inRel.CommitSHA != commitSHA || inRel.State != "pass" || inRel.ValidationID != v.ID {
		t.Fatalf("lead relation = %+v, want incoming/commit=%s/pass/id=%d", inRel, commitSHA, v.ID)
	}
}

func TestTaskRelations_SameIssueFromPRLinks(t *testing.T) {
	t.Parallel()
	wm, db := newTestWorkspaceManager(t)
	ws, err := db.CreateWorkspace(store.Workspace{Path: t.TempDir(), Title: "smind"})
	if err != nil {
		t.Fatal(err)
	}

	// Task A has no issue in title/branch, only in its PR snapshot title/body.
	branchA := "feat/relations-backend"
	taskA, err := db.CreateTask(store.Task{WorkspaceID: ws.ID, Title: "Backend relations", Branch: &branchA, Status: "active"})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.SetTaskPR(taskA.ID, "github", "spacingmind/smind", 420, "https://github.com/spacingmind/smind/pull/420", branchA); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveTaskPRState(store.TaskPRState{
		TaskID:    taskA.ID,
		Snapshot:  `{"number":420,"repo":"spacingmind/smind","url":"https://github.com/spacingmind/smind/pull/420","title":"feat: relations (Fixes #1175)","state":"open","headRef":"feat/relations-backend"}`,
		FetchedAt: time.Now().UTC(),
	}); err != nil {
		t.Fatal(err)
	}

	// Task B links to the same issue #1175 via its title & branch, with a different PR #421.
	branchB := "smind/task-lead-1175-ui"
	taskB, err := db.CreateTask(store.Task{WorkspaceID: ws.ID, Title: "Issue #1175 UI view", Branch: &branchB, Status: "active"})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.SetTaskPR(taskB.ID, "github", "spacingmind/smind", 421, "https://github.com/spacingmind/smind/pull/421", branchB); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveTaskPRState(store.TaskPRState{
		TaskID:    taskB.ID,
		Snapshot:  `{"number":421,"repo":"spacingmind/smind","url":"https://github.com/spacingmind/smind/pull/421","title":"feat(ui): issue view","body":"Part of #1175","state":"open","headRef":"smind/task-lead-1175-ui"}`,
		FetchedAt: time.Now().UTC(),
	}); err != nil {
		t.Fatal(err)
	}

	// Task C shares PR #420 with Task A (same-pr), and Task D is unrelated.
	taskC, err := db.CreateTask(store.Task{WorkspaceID: ws.ID, Title: "Review PR 420", Status: "active"})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.SetTaskPR(taskC.ID, "github", "spacingmind/smind", 420, "https://github.com/spacingmind/smind/pull/420", branchA); err != nil {
		t.Fatal(err)
	}
	taskD, err := db.CreateTask(store.Task{WorkspaceID: ws.ID, Title: "Unrelated chore #9999", Status: "active"})
	if err != nil {
		t.Fatal(err)
	}

	api, _ := newGitTestAPI(t, wm, db, nil)

	viewA := getTaskView(t, api, taskA.ID)
	viewB := getTaskView(t, api, taskB.ID)

	relAB, ok := findRelation(viewA.Relations, RelationSameIssue, taskB.ID)
	if !ok || relAB.IssueNumber != 1175 {
		t.Fatalf("taskA relations = %+v, want same-issue #1175 to taskB %d", viewA.Relations, taskB.ID)
	}
	relBA, ok := findRelation(viewB.Relations, RelationSameIssue, taskA.ID)
	if !ok || relBA.IssueNumber != 1175 {
		t.Fatalf("taskB relations = %+v, want same-issue #1175 to taskA %d", viewB.Relations, taskA.ID)
	}
	relAC, ok := findRelation(viewA.Relations, RelationSamePR, taskC.ID)
	if !ok || relAC.PRNumber != 420 {
		t.Fatalf("taskA relations = %+v, want same-pr #420 to taskC %d", viewA.Relations, taskC.ID)
	}

	// task.list with issueNumber=1175 returns Task A and Task B (with PR summaries), never Task D.
	listRaw, err := budgetCall(t, api, &requestContext{}, "task.list", map[string]any{
		"workspaceId": ws.ID,
		"issueNumber": 1175,
	})
	if err != nil {
		t.Fatalf("task.list issueNumber=1175: %v", err)
	}
	var listed []taskView
	if err := json.Unmarshal(listRaw, &listed); err != nil {
		t.Fatalf("unmarshal task.list: %v", err)
	}
	ids := map[int64]bool{}
	for _, item := range listed {
		ids[item.ID] = true
		if item.PRSummary == nil || item.PRSummary.Number == 0 {
			t.Fatalf("issue view task %d missing PRSummary: %+v", item.ID, item)
		}
	}
	if !ids[taskA.ID] || !ids[taskB.ID] || ids[taskD.ID] {
		t.Fatalf("issueNumber=1175 returned task ids %v, want {%d, %d} and not %d", ids, taskA.ID, taskB.ID, taskD.ID)
	}

	// Recomputed on read: updating Task A's PR snapshot to drop #1175 removes the derived same-issue link.
	if err := db.SaveTaskPRState(store.TaskPRState{
		TaskID:    taskA.ID,
		Snapshot:  `{"number":420,"repo":"spacingmind/smind","url":"https://github.com/spacingmind/smind/pull/420","title":"feat: relations","state":"open","headRef":"feat/relations-backend"}`,
		FetchedAt: time.Now().UTC(),
	}); err != nil {
		t.Fatal(err)
	}
	viewAAfter := getTaskView(t, api, taskA.ID)
	if _, still := findRelation(viewAAfter.Relations, RelationSameIssue, taskB.ID); still {
		t.Fatalf("taskA still has stale same-issue relation after PR snapshot changed: %+v", viewAAfter.Relations)
	}
}
