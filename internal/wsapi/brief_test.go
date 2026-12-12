package wsapi

import (
	"strings"
	"testing"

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
