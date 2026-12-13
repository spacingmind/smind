package wsapi

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spacingmind/smind/internal/profiles"
	"github.com/spacingmind/smind/internal/runs"
	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/workspace"
)

// brief_test.go -- the Lead-to-Peer brief check and the blocked peer's open questions (#1281).

const fullTestBrief = `Goal: fix the bug
Constraints: no push
Files: a.go
Commands: go test ./a
Out of scope: docs
Stop condition: the test is green`

// briefEnv is a daemon with a parent task, a child task and a brief-required profile.
type briefEnv struct {
	*handoffEnv
	parent, child store.Task
	parentChat    store.Chat
	profileID     int64
}

func newBriefEnv(t *testing.T) *briefEnv {
	t.Helper()
	e := &briefEnv{handoffEnv: newHandoffEnv(t)}
	e.parent = newHandoffTask(t, e.wm, "hang")
	child, err := e.wm.CreateTask(e.parent.WorkspaceID, nil, "Child", workspace.WithParentTask(e.parent.ID))
	if err != nil {
		t.Fatalf("CreateTask(child) error = %v", err)
	}
	e.child = child
	e.parentChat, err = e.wm.DefaultChat(e.parent.ID)
	if err != nil {
		t.Fatalf("DefaultChat() error = %v", err)
	}
	var prof store.AgentProfile
	if msg := e.call(t, "prof", "profile.create", map[string]any{"name": "Briefed peer", "provider": "glm", "brief": "required"}, &prof); msg != "" {
		t.Fatalf("profile.create: %s", msg)
	}
	if prof.Brief != "required" {
		t.Fatalf("created profile Brief = %q, want required", prof.Brief)
	}
	e.profileID = prof.ID
	return e
}

// send is an agent-sourced run.start from the parent to the child on the brief profile.
func (e *briefEnv) send(t *testing.T, id, prompt string, out any) string {
	t.Helper()
	return e.call(t, id, "run.start", map[string]any{
		"taskId": e.child.ID, "provider": "glm", "prompt": prompt, "profileId": e.profileID,
		"source": "agent", "fromTaskId": e.parent.ID, "fromChatId": e.parentChat.ID,
	}, out)
}

// TestBrief_MissingField_RefusedWithName: a brief lacking a required section is refused
// and the refusal names the section; a complete brief starts the run.
func TestBrief_MissingField_RefusedWithName(t *testing.T) {
	t.Parallel()
	e := newBriefEnv(t)
	for _, field := range []string{"goal", "constraints", "files", "commands", "out of scope"} {
		var kept []string
		for _, line := range strings.Split(fullTestBrief, "\n") {
			if !strings.HasPrefix(strings.ToLower(line), field) {
				kept = append(kept, line)
			}
		}
		msg := e.send(t, "m-"+field, strings.Join(kept, "\n"), nil)
		if msg == "" || !strings.Contains(msg, "missing "+field) {
			t.Errorf("brief without %q: error = %q, want it to name %q", field, msg, field)
		}
	}
	if msg := e.send(t, "free", "please fix the bug", nil); !strings.Contains(msg, "missing goal") {
		t.Errorf("free-text brief: error = %q, want the missing sections named", msg)
	}
	var res runStartResult
	if msg := e.send(t, "ok", fullTestBrief, &res); msg != "" || res.RunID == "" {
		t.Fatalf("a complete brief: error = %q, run = %q, want it started", msg, res.RunID)
	}
	// A human's message is not a brief: free text still starts a run on the same seat.
	var human runStartResult
	if msg := e.call(t, "human", "run.start", map[string]any{"taskId": e.parent.ID, "provider": "glm", "prompt": "hi", "profileId": e.profileID}, &human); msg != "" {
		t.Fatalf("human send to a brief seat: %s", msg)
	}
}

// TestBrief_NoStopCondition_Warns: a brief with every other section but no stop
// condition starts the run and the result carries a warning naming it.
func TestBrief_NoStopCondition_Warns(t *testing.T) {
	t.Parallel()
	e := newBriefEnv(t)
	noStop := strings.TrimSuffix(fullTestBrief, "\nStop condition: the test is green")
	var res runStartResult
	if msg := e.send(t, "nostop", noStop, &res); msg != "" {
		t.Fatalf("brief without stop condition: %s (must warn, not refuse)", msg)
	}
	if len(res.Warnings) != 1 || !strings.Contains(res.Warnings[0], "stop condition") {
		t.Fatalf("Warnings = %v, want one naming the stop condition", res.Warnings)
	}
	second, err := e.wm.CreateTask(e.parent.WorkspaceID, nil, "Second child", workspace.WithParentTask(e.parent.ID))
	if err != nil {
		t.Fatalf("CreateTask(second) error = %v", err)
	}
	e.child = second
	var full runStartResult
	if msg := e.send(t, "full", fullTestBrief, &full); msg != "" {
		t.Fatalf("full brief: %s", msg)
	}
	for _, w := range full.Warnings {
		if strings.Contains(w, "stop condition") {
			t.Fatalf("a brief with a stop condition drew %q", w)
		}
	}
}

// TestBrief_OpenQuestions_StoredAndDelivered: a blocked handoff stores its open
// questions, other outcomes refuse them, and the child event a follower receives
// carries them.
func TestBrief_OpenQuestions_StoredAndDelivered(t *testing.T) {
	t.Parallel()
	e := newHandoffEnv(t)
	task := newHandoffTask(t, e.wm, "hang")
	runID := e.startRun(t, task)

	p := handoffParams(runID, "blocked")
	p["openQuestions"] = []string{"Which of the two APIs?", "  ", "x"}
	if msg := e.call(t, "empty", "handoff.submit", p, nil); !strings.Contains(msg, "openQuestions[1] is empty") {
		t.Fatalf("blank question: error = %q, want it refused by index", msg)
	}
	p["openQuestions"] = []string{"Which of the two APIs?", "Is 30 days right?"}
	if msg := e.call(t, "ok", "handoff.submit", p, nil); msg != "" {
		t.Fatalf("blocked with open questions: %s", msg)
	}
	h, err := e.db.GetRunHandoff(runID)
	if err != nil {
		t.Fatalf("GetRunHandoff() error = %v", err)
	}
	if len(h.OpenQuestions) != 2 || h.OpenQuestions[0] != "Which of the two APIs?" {
		t.Fatalf("stored OpenQuestions = %v, want the two questions", h.OpenQuestions)
	}

	// The snake_case spelling of the peer's json block is accepted too.
	q := handoffParams(runID, "blocked")
	q["open_questions"] = []string{"snake?"}
	if msg := e.call(t, "snake", "handoff.submit", q, nil); msg != "" {
		t.Fatalf("open_questions spelling: %s", msg)
	}
	if h, _ := e.db.GetRunHandoff(runID); len(h.OpenQuestions) != 1 || h.OpenQuestions[0] != "snake?" {
		t.Fatalf("after resubmit OpenQuestions = %v, want [snake?]", h.OpenQuestions)
	}

	// Only a blocked peer asks questions.
	d := handoffParams(runID, "reopen_request")
	d["openQuestions"] = []string{"why?"}
	if msg := e.call(t, "reopen", "handoff.submit", d, nil); !strings.Contains(msg, "openQuestions") {
		t.Fatalf("reopen_request with questions: error = %q, want it refused", msg)
	}

}

// TestBrief_NamedProfileSend_StillChecked: task_send rides a named profile as source=human
// with the sender ids; the check must follow the sender ids, not the claimed source.
func TestBrief_NamedProfileSend_StillChecked(t *testing.T) {
	t.Parallel()
	e := newBriefEnv(t)
	msg := e.call(t, "named", "run.start", map[string]any{
		"taskId": e.child.ID, "provider": "glm", "prompt": "please fix the bug", "profileId": e.profileID,
		"source": "human", "fromTaskId": e.parent.ID, "fromChatId": e.parentChat.ID,
	}, nil)
	if !strings.Contains(msg, "missing goal") {
		t.Fatalf("source=human with sender ids: error = %q, want the brief refused", msg)
	}
}

// TestBrief_FollowUpWithoutChatID_NotChecked: a follow-up that omits chatId targets the
// task's default chat; once that chat ran it is free text.
func TestBrief_FollowUpWithoutChatID_NotChecked(t *testing.T) {
	t.Parallel()
	e := newBriefEnv(t)
	var res runStartResult
	if msg := e.send(t, "first", fullTestBrief, &res); msg != "" {
		t.Fatalf("first brief: %s", msg)
	}
	// The default chat has a running run, so the follow-up queues; it must not be refused.
	msg := e.call(t, "follow", "run.start", map[string]any{
		"taskId": e.child.ID, "provider": "glm", "prompt": "also check the docs", "profileId": e.profileID,
		"source": "agent", "fromTaskId": e.parent.ID, "fromChatId": e.parentChat.ID, "whenBusy": "queue",
	}, nil)
	if strings.Contains(msg, "missing") {
		t.Fatalf("follow-up without chatId: error = %q, want it free text", msg)
	}
}

// TestBrief_WorkspaceDefaultProfile_StillChecked: an agent send that names no profile runs
// with the workspace's default profile; when that seat requires a brief, it is checked.
func TestBrief_WorkspaceDefaultProfile_StillChecked(t *testing.T) {
	t.Parallel()
	e := newBriefEnv(t)
	pol, err := e.db.GetWorkspacePolicy(e.parent.WorkspaceID)
	if err != nil {
		t.Fatalf("GetWorkspacePolicy() error = %v", err)
	}
	pol.DefaultProfileID = &e.profileID
	if _, err := e.db.SetWorkspacePolicy(e.parent.WorkspaceID, pol); err != nil {
		t.Fatalf("SetWorkspacePolicy() error = %v", err)
	}
	msg := e.call(t, "dflt", "run.start", map[string]any{
		"taskId": e.child.ID, "provider": "glm", "prompt": "please fix the bug",
		"source": "agent", "fromTaskId": e.parent.ID, "fromChatId": e.parentChat.ID,
	}, nil)
	if !strings.Contains(msg, "missing goal") {
		t.Fatalf("no profileId, workspace default requires a brief: error = %q, want it refused", msg)
	}
}

// setDefaultProfile makes the brief-required profile the workspace default.
func (e *briefEnv) setDefaultProfile(t *testing.T) {
	t.Helper()
	pol, err := e.db.GetWorkspacePolicy(e.parent.WorkspaceID)
	if err != nil {
		t.Fatalf("GetWorkspacePolicy() error = %v", err)
	}
	pol.DefaultProfileID = &e.profileID
	if _, err := e.db.SetWorkspacePolicy(e.parent.WorkspaceID, pol); err != nil {
		t.Fatalf("SetWorkspacePolicy() error = %v", err)
	}
}

// TestBrief_RemoteHostFirstPrompt_Checked: a paired host's first prompt to a seat that
// requires a brief is refused with the missing section, like a local agent's.
func TestBrief_RemoteHostFirstPrompt_Checked(t *testing.T) {
	t.Parallel()
	e := newBriefEnv(t)
	e.setDefaultProfile(t)
	reg, err := runs.New(e.db)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(reg.CloseAll)
	b := &fleetBackend{a: &API{wm: e.wm, Runs: reg, runner: newTestRunner(e.wm)}, db: e.db}
	_, _, err = b.StartRun(e.child.ID, "glm", "", "please fix the bug", "host-a")
	if err == nil || !strings.Contains(err.Error(), "missing goal") {
		t.Fatalf("remote first prompt: error = %v, want the brief refused", err)
	}
}

// TestBrief_NewChatOnSameTask_Checked: a fresh chat on a task whose other chat already
// ran has no run of its own, so its first agent prompt is a brief.
func TestBrief_NewChatOnSameTask_Checked(t *testing.T) {
	t.Parallel()
	e := newBriefEnv(t)
	var res runStartResult
	if msg := e.send(t, "first", fullTestBrief, &res); msg != "" {
		t.Fatalf("first brief: %s", msg)
	}
	chat, err := e.wm.CreateChat(e.child.ID, "second")
	if err != nil {
		t.Fatalf("CreateChat() error = %v", err)
	}
	msg := e.call(t, "second", "run.start", map[string]any{
		"taskId": e.child.ID, "chatId": chat.ID, "provider": "glm", "prompt": "please fix the bug", "profileId": e.profileID,
		"source": "agent", "fromTaskId": e.parent.ID, "fromChatId": e.parentChat.ID,
	}, nil)
	if !strings.Contains(msg, "missing goal") {
		t.Fatalf("first prompt on a new chat: error = %q, want the brief refused", msg)
	}
}

// TestBrief_InterruptAndSteerFollowUp_NotChecked: a steer or interrupt lands on a chat
// that already ran, so it is free text.
func TestBrief_InterruptAndSteerFollowUp_NotChecked(t *testing.T) {
	t.Parallel()
	e := newBriefEnv(t)
	var res runStartResult
	if msg := e.send(t, "first", fullTestBrief, &res); msg != "" {
		t.Fatalf("first brief: %s", msg)
	}
	for _, mode := range []string{"interrupt", "steer"} {
		msg := e.call(t, mode, "run.start", map[string]any{
			"taskId": e.child.ID, "provider": "glm", "prompt": "change of plan", "profileId": e.profileID,
			"source": "agent", "fromTaskId": e.parent.ID, "fromChatId": e.parentChat.ID, "whenBusy": mode,
		}, nil)
		if strings.Contains(msg, "missing") {
			t.Fatalf("whenBusy=%s follow-up: error = %q, want it free text", mode, msg)
		}
	}
}

// TestBrief_QueuedFirstBrief_FollowUpNotChecked: while the first brief still waits in the
// chat's queue (no run yet), a second message is a follow-up, not another brief.
func TestBrief_QueuedFirstBrief_FollowUpNotChecked(t *testing.T) {
	t.Parallel()
	e := newBriefEnv(t)
	reg, err := runs.New(e.db)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(reg.CloseAll)
	chat, err := e.wm.DefaultChat(e.child.ID)
	if err != nil {
		t.Fatalf("DefaultChat() error = %v", err)
	}
	if _, err := e.db.EnqueueChatPrompt(chat.ID, fullTestBrief, "", store.ChatQueueSourceAgent, 0, e.parent.ID, e.parentChat.ID); err != nil {
		t.Fatalf("EnqueueChatPrompt() error = %v", err)
	}
	pid := e.profileID
	if _, err := checkSendBrief(e.wm, reg, profiles.New(e.db), true, e.child.ID, &pid, chat.ID, "also check the docs"); err != nil {
		t.Fatalf("follow-up behind a queued brief: error = %v, want it free text", err)
	}
}

// TestBrief_QueuedResult_CarriesBriefWarning: a queued first brief without a stop condition
// returns the warning on the queued result, not only on a started run.
func TestBrief_QueuedResult_CarriesBriefWarning(t *testing.T) {
	t.Parallel()
	brief := profiles.CheckBrief(strings.TrimSuffix(fullTestBrief, "\nStop condition: the test is green"))
	warnings := mergeStartWarnings([]string{"dispatch"}, nil, brief.Warnings)
	res, ok := startBusyResultWithHeadroom(runs.StartOutcome{Queued: true, QueueItemID: 7}, "", warnings)
	if !ok {
		t.Fatal("queued outcome not mapped to a busy result")
	}
	q, isQueued := res.(runQueuedResult)
	if !isQueued || len(q.Warnings) != 2 || !strings.Contains(q.Warnings[1], "stop condition") {
		t.Fatalf("queued result = %#v, want dispatch plus stop-condition warnings", res)
	}
}

// TestBrief_QueuedFirstBrief_WarningOnWire: through run.start, a first brief with no stop
// condition that queues behind another task in the same folder returns the warning on the
// queued wire result.
func TestBrief_QueuedFirstBrief_WarningOnWire(t *testing.T) {
	t.Parallel()
	e := newBriefEnv(t)
	ws, err := e.db.CreateWorkspaceWithVcs(t.TempDir(), "Folder", "hard", store.VcsNone)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ws.Path, "scenario"), []byte("hang"), 0o600); err != nil {
		t.Fatal(err)
	}
	mk := func(title string) store.Task {
		t.Helper()
		task, err := e.db.CreateTask(store.Task{WorkspaceID: ws.ID, Title: title, Status: "created", InPlace: true, WorktreePath: &ws.Path})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := e.db.CreateChat(task.ID, "Chat"); err != nil {
			t.Fatal(err)
		}
		return task
	}
	writer, waiting := mk("Writer"), mk("Waiting")
	if msg := e.call(t, "writer", "run.start", map[string]any{"taskId": writer.ID, "provider": "glm", "prompt": "hi"}, nil); msg != "" {
		t.Fatalf("writer run.start: %s", msg)
	}
	noStop := strings.TrimSuffix(fullTestBrief, "\nStop condition: the test is green")
	var res struct {
		Queued   bool     `json:"queued"`
		Warnings []string `json:"warnings"`
	}
	if msg := e.call(t, "queued", "run.start", map[string]any{
		"taskId": waiting.ID, "provider": "glm", "prompt": noStop, "profileId": e.profileID,
		"source": "agent", "fromTaskId": e.parent.ID, "fromChatId": e.parentChat.ID, "whenBusy": "queue",
	}, &res); msg != "" {
		t.Fatalf("queued first brief: %s", msg)
	}
	if !res.Queued {
		t.Fatalf("result = %+v, want a queued result (folder busy)", res)
	}
	if len(res.Warnings) != 1 || !strings.Contains(res.Warnings[0], "stop condition") {
		t.Fatalf("queued Warnings = %v, want the stop-condition warning", res.Warnings)
	}
}

// TestBrief_RemoteFirstPromptMissingOnlyStopCondition_Warns: a paired host's first prompt
// that misses only the stop condition starts the run and returns the STOP-WARN warning.
func TestBrief_RemoteFirstPromptMissingOnlyStopCondition_Warns(t *testing.T) {
	t.Parallel()
	e := newBriefEnv(t)
	e.setDefaultProfile(t)
	reg, err := runs.New(e.db)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(reg.CloseAll)
	b := &fleetBackend{a: &API{wm: e.wm, Runs: reg, runner: newTestRunner(e.wm)}, db: e.db}
	noStop := strings.TrimSuffix(fullTestBrief, "\nStop condition: the test is green")
	runID, warnings, err := b.StartRun(e.child.ID, "glm", "", noStop, "host-a")
	if err != nil {
		t.Fatalf("StartRun() error = %v, want the run started", err)
	}
	if runID == "" {
		t.Fatal("StartRun() returned no run id")
	}
	if len(warnings) != 1 || !strings.Contains(warnings[0], "stop condition") {
		t.Fatalf("warnings = %v, want one naming the stop condition", warnings)
	}
}
