package wsapi

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/workspace"
)

// handoff_test.go -- the wsapi half of the structured handoff and the
// brief's write-scope warning (#1068): field requirements per outcome, the
// worktree git checks on the candidate, the review record's visibility,
// and the advisory overlap warning between two live runs in one tree.

// handoffEnv is one wired daemon for the handoff tests.
type handoffEnv struct {
	wm  *workspace.Manager
	db  *store.Store
	ws  *websocket.Conn
	srv testServerURL
}

type testServerURL struct{ url string }

// newHandoffEnv wires a daemon with one workspace and returns it plus a
// dialed connection.
func newHandoffEnv(t *testing.T) *handoffEnv {
	t.Helper()
	wm, db := newTestWorkspaceManager(t)
	srv := newTestWSServer(t, wm, newTestRunner(wm), db, "tok")
	return &handoffEnv{wm: wm, db: db, ws: dialWS(t, srv, "tok"), srv: testServerURL{url: srv.URL}}
}

// call posts one request and returns the decoded result or the error text.
func (e *handoffEnv) call(t *testing.T, id, method string, params any, out any) string {
	t.Helper()
	sendRequest(t, e.ws, id, method, params)
	resp := readEnvelopeFor(t, e.ws, id, 15*time.Second)
	if resp.Error != nil {
		return resp.Error.Message
	}
	if out != nil {
		if err := json.Unmarshal(resp.Result, out); err != nil {
			t.Fatalf("decode %s result %s: %v", method, resp.Result, err)
		}
	}
	return ""
}

// startRun starts a hang run on task (its scenario file must say "hang")
// and returns the run id.
func (e *handoffEnv) startRun(t *testing.T, task store.Task) string {
	t.Helper()
	var started runStartResult
	if err := e.call(t, "start", "run.start", map[string]any{"taskId": task.ID, "provider": "glm", "prompt": "hi"}, &started); err != "" {
		t.Fatalf("run.start: %s", err)
	}
	if started.RunID == "" {
		t.Fatal("run.start returned no run id")
	}
	return started.RunID
}

// newHandoffTask creates a task whose worktree carries the scenario and
// returns it. The worktree is a real git checkout, so handoff candidates
// can be checked against it.
func newHandoffTask(t *testing.T, wm *workspace.Manager, scenario string) store.Task {
	t.Helper()
	task := newTestTask(t, wm, scenario)
	if err := os.WriteFile(filepath.Join(*task.WorktreePath, "scenario"), []byte(scenario), 0o644); err != nil {
		t.Fatalf("write scenario: %v", err)
	}
	return task
}

// handoffParams is a full, valid handoff.submit body for outcome; callers
// mutate one field at a time to prove the requirement.
func handoffParams(runID, outcome string) map[string]any {
	p := map[string]any{
		"runId": runID, "outcome": outcome,
		"summary": "did the thing", "residualRisk": "none", "ownership": "gives up the write scope",
	}
	if outcome == "delivered" {
		p["candidate"] = map[string]any{"commit": "", "base": "", "changedPaths": []string{}}
		p["verification"] = map[string]any{"verified": []string{"task test: pass"}, "untested": []string{}, "failed": []string{}, "unknown": []string{}}
	} else {
		p["evidence"] = "the failing check"
		p["consequence"] = "the work cannot land"
		p["decisionNeeded"] = "reopen or drop the item"
	}
	return p
}

// TestHandoff_RequiredFieldsPerOutcome pins the field requirements per
// outcome (#1068): summary/residualRisk/ownership always; delivered also
// needs candidate.commit and verification; the three signal outcomes also
// need evidence, consequence and decisionNeeded.
func TestHandoff_RequiredFieldsPerOutcome(t *testing.T) {
	t.Parallel()
	e := newHandoffEnv(t)
	task := newHandoffTask(t, e.wm, "hang")
	runID := e.startRun(t, task)

	cases := []struct {
		outcome string
		mutate  func(p map[string]any)
		wantErr string
	}{
		{"delivered", func(p map[string]any) { delete(p, "summary") }, "summary"},
		{"delivered", func(p map[string]any) { delete(p, "residualRisk") }, "residualRisk"},
		{"delivered", func(p map[string]any) { delete(p, "ownership") }, "ownership"},
		{"delivered", func(p map[string]any) { delete(p, "verification") }, "verification"},
		{"reopen_request", func(p map[string]any) { delete(p, "evidence") }, "evidence"},
		{"reopen_request", func(p map[string]any) { delete(p, "consequence") }, "consequence"},
		{"reopen_request", func(p map[string]any) { delete(p, "decisionNeeded") }, "decisionNeeded"},
		{"dependency_request", func(p map[string]any) { p["evidence"] = "" }, "evidence"},
		{"blocked", func(p map[string]any) { delete(p, "consequence") }, "consequence"},
		{"blocked", func(p map[string]any) { delete(p, "summary") }, "summary"},
	}
	for i, c := range cases {
		p := handoffParams(runID, c.outcome)
		if c.outcome == "delivered" {
			// A delivered candidate needs a real commit; the git checks
			// have their own tests, so satisfy them here.
			base, head, paths := commitInWorktree(t, task, "req"+strings.Repeat("x", i))
			p["candidate"] = map[string]any{"commit": head, "base": base, "changedPaths": paths}
		}
		c.mutate(p)
		errText := e.call(t, "sub", "handoff.submit", p, nil)
		if errText == "" || !strings.Contains(errText, c.wantErr) {
			t.Errorf("%s with %s removed: error = %q, want it to name %q", c.outcome, c.wantErr, errText, c.wantErr)
		}
	}

	// Each outcome submits cleanly when every required field is present.
	for i, outcome := range []string{"reopen_request", "dependency_request", "blocked"} {
		var out handoffSubmitResultView
		if errText := e.call(t, "ok", "handoff.submit", handoffParams(runID, outcome), &out); errText != "" {
			t.Fatalf("a complete %s handoff: %s", outcome, errText)
		}
		if out.RunID != runID || out.Outcome != outcome || !out.Stored {
			t.Fatalf("%d: result = %+v, want the stored handoff", i, out)
		}
	}

	// An unknown outcome is refused with the vocabulary.
	if errText := e.call(t, "bad", "handoff.submit", handoffParams(runID, "done"), nil); errText == "" || !strings.Contains(errText, "outcome") {
		t.Fatalf("outcome \"done\": error = %q, want the outcome vocabulary", errText)
	}
}

// handoffSubmitResultView is handoff.submit's result as the test reads it.
type handoffSubmitResultView struct {
	RunID   string `json:"runId"`
	Outcome string `json:"outcome"`
	Stored  bool   `json:"stored"`
}

// commitInWorktree makes one commit in task's worktree (changing one new
// file) and returns the base SHA, the new head SHA and the changed paths.
func commitInWorktree(t *testing.T, task store.Task, name string) (base, head string, paths []string) {
	t.Helper()
	dir := *task.WorktreePath
	git := func(args ...string) string {
		t.Helper()
		out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	base = git("rev-parse", "HEAD")
	file := name + ".txt"
	if err := os.WriteFile(filepath.Join(dir, file), []byte(name+"\n"), 0o644); err != nil {
		t.Fatalf("write %s: %v", file, err)
	}
	git("add", file)
	git("commit", "-m", "commit "+name)
	head = git("rev-parse", "HEAD")
	return base, head, []string{file}
}

// TestHandoff_CommitMustExistInWorktree pins the first git check (#1068):
// a candidate whose commit does not exist in the run's task worktree is
// refused and nothing is stored; a real commit is accepted.
func TestHandoff_CommitMustExistInWorktree(t *testing.T) {
	t.Parallel()
	e := newHandoffEnv(t)
	task := newHandoffTask(t, e.wm, "hang")
	runID := e.startRun(t, task)
	base, head, paths := commitInWorktree(t, task, "candidate")

	// A commit that is not in the worktree: refused.
	p := handoffParams(runID, "delivered")
	p["candidate"] = map[string]any{"commit": strings.Repeat("d", 40), "base": base, "changedPaths": paths}
	errText := e.call(t, "bad", "handoff.submit", p, nil)
	if errText == "" || !strings.Contains(errText, "does not exist") {
		t.Fatalf("bogus commit: error = %q, want it to say the commit does not exist", errText)
	}
	if ok, err := e.db.RunHandoffExists(runID); err != nil || ok {
		t.Fatalf("after a refused submit, RunHandoffExists = (%v, %v), want (false, nil)", ok, err)
	}

	// A revision that is not a SHA is refused before git sees it, so a
	// leading "-" cannot become a git option.
	p = handoffParams(runID, "delivered")
	p["candidate"] = map[string]any{"commit": "--output=/tmp/smind-handoff-not-a-sha", "base": base, "changedPaths": paths}
	errText = e.call(t, "opt", "handoff.submit", p, nil)
	if errText == "" || !strings.Contains(errText, "40-character SHA") {
		t.Fatalf("option-shaped commit: error = %q, want a 40-character SHA refusal", errText)
	}

	// A real commit: stored.
	p = handoffParams(runID, "delivered")
	p["candidate"] = map[string]any{"commit": head, "base": base, "changedPaths": paths}
	if errText := e.call(t, "ok", "handoff.submit", p, nil); errText != "" {
		t.Fatalf("a real candidate: %s", errText)
	}
	h, err := e.db.GetRunHandoff(runID)
	if err != nil || h.Candidate.Commit != head {
		t.Fatalf("stored handoff = %+v (%v), want the real commit %s", h, err, head)
	}
}

// TestHandoff_ChangedPathsCheckedAgainstGit pins the second git check
// (#1068): changedPaths must equal `git diff --name-only base..commit` as
// a set. A mismatched list is refused naming the difference; the exact
// list is stored.
func TestHandoff_ChangedPathsCheckedAgainstGit(t *testing.T) {
	t.Parallel()
	e := newHandoffEnv(t)
	task := newHandoffTask(t, e.wm, "hang")
	runID := e.startRun(t, task)
	base, head, paths := commitInWorktree(t, task, "changed")
	_, head2, paths2 := commitInWorktree(t, task, "changed2")

	submit := func(commit, baseSHA string, changed []string) string {
		p := handoffParams(runID, "delivered")
		p["candidate"] = map[string]any{"commit": commit, "base": baseSHA, "changedPaths": changed}
		return e.call(t, "sub", "handoff.submit", p, nil)
	}

	// The exact set: accepted.
	if errText := submit(head, base, paths); errText != "" {
		t.Fatalf("an exact changedPaths list: %s", errText)
	}

	// A path git does not see (a second commit's file): refused, naming it.
	if errText := submit(head, base, append(append([]string(nil), paths...), paths2[0])); errText == "" ||
		!strings.Contains(errText, "do not match") || !strings.Contains(errText, paths2[0]) {
		t.Fatalf("an inflated changedPaths list: error = %q, want the mismatch naming %q", errText, paths2[0])
	}

	// A missing path (the real change left out): refused, naming it.
	if errText := submit(head2, base, []string{"not-a-real-change.txt"}); errText == "" ||
		!strings.Contains(errText, "do not match") || !strings.Contains(errText, paths[0]) {
		t.Fatalf("a wrong changedPaths list: error = %q, want the mismatch naming the real change %q", errText, paths[0])
	}
}

// TestHandoffReview_RecordedAndVisible pins the review half (#1068): an
// accepted/rejected decision plus its reason is stored on the run's
// handoff row and visible on the run payload; a review without a handoff
// is refused; a review is a report, so the decision vocabulary is the only
// one accepted.
func TestHandoffReview_RecordedAndVisible(t *testing.T) {
	t.Parallel()
	e := newHandoffEnv(t)
	task := newHandoffTask(t, e.wm, "hang")
	runID := e.startRun(t, task)
	base, head, paths := commitInWorktree(t, task, "reviewed")

	// Reviewing a run with no handoff: refused.
	if errText := e.call(t, "early", "handoff.review", map[string]any{"runId": runID, "decision": "accepted", "reason": "looks good"}, nil); errText == "" {
		t.Fatal("a review before any handoff was accepted; want a refusal")
	}

	// Submit, then review.
	p := handoffParams(runID, "delivered")
	p["candidate"] = map[string]any{"commit": head, "base": base, "changedPaths": paths}
	if errText := e.call(t, "sub", "handoff.submit", p, nil); errText != "" {
		t.Fatalf("handoff.submit: %s", errText)
	}
	if errText := e.call(t, "rev", "handoff.review", map[string]any{"runId": runID, "decision": "rejected", "reason": "the named test was never run"}, nil); errText != "" {
		t.Fatalf("handoff.review: %s", errText)
	}

	// The row carries the review.
	h, err := e.db.GetRunHandoff(runID)
	if err != nil {
		t.Fatalf("GetRunHandoff() error = %v", err)
	}
	if h.ReviewOutcome != store.HandoffReviewRejected || h.ReviewReason != "the named test was never run" {
		t.Fatalf("review on the row = {%q, %q}, want {rejected, the reason}", h.ReviewOutcome, h.ReviewReason)
	}
	// The Human's review is also an eval label (#1284).
	if l, err := e.db.GetReviewLabel(store.ReviewLabelKindHandoff, runID); err != nil ||
		l.Label != store.HandoffReviewRejected || l.Judged != store.HandoffDelivered || l.TaskID != task.ID {
		t.Fatalf("handoff label = %+v, %v; want the rejected review of a delivered handoff", l, err)
	}

	// And it is visible on the run payload.
	var rows []struct {
		Handoff *struct {
			Outcome string `json:"outcome"`
			Review  *struct {
				Outcome string `json:"outcome"`
				Reason  string `json:"reason"`
			} `json:"review"`
		} `json:"handoff"`
	}
	if errText := e.call(t, "list", "run.list", map[string]any{"taskId": task.ID}, &rows); errText != "" {
		t.Fatalf("run.list: %s", errText)
	}
	if len(rows) != 1 || rows[0].Handoff == nil || rows[0].Handoff.Review == nil {
		t.Fatalf("run.list row = %+v, want the handoff with its review", rows)
	}
	if rows[0].Handoff.Review.Outcome != "rejected" || rows[0].Handoff.Review.Reason != "the named test was never run" {
		t.Fatalf("visible review = %+v, want the rejected record", rows[0].Handoff.Review)
	}

	// The decision vocabulary is closed: a review is accepted or
	// rejected, never anything that could be read as a permission.
	if errText := e.call(t, "vocab", "handoff.review", map[string]any{"runId": runID, "decision": "approved", "reason": "x"}, nil); errText == "" ||
		!strings.Contains(errText, "accepted or rejected") {
		t.Fatalf("decision \"approved\": error = %q, want the closed vocabulary", errText)
	}
	// A reason is required: an accept with no reason is refused.
	if errText := e.call(t, "noreason", "handoff.review", map[string]any{"runId": runID, "decision": "accepted", "reason": ""}, nil); errText == "" ||
		!strings.Contains(errText, "reason") {
		t.Fatalf("an empty reason: error = %q, want it required", errText)
	}
}

// TestBrief_OverlappingWriteScopeWarns pins R8 (#1068): a run.start with a
// write scope is admitted and recorded; a second live run in the same tree
// with an overlapping scope gets an advisory warning in the start result;
// non-overlapping scopes produce no warning; and the warning is never a
// rejection -- the run starts either way.
func TestBrief_OverlappingWriteScopeWarns(t *testing.T) {
	t.Parallel()
	wm, db := newTestWorkspaceManager(t)
	srv := newTestWSServer(t, wm, newTestRunner(wm), db, "tok")
	ws := dialWS(t, srv, "tok")

	// One tree: a root with three hanging children.
	repo := newTestRepo(t)
	wsRow, err := wm.CreateWorkspace(repo, "W", "hard", nil)
	if err != nil {
		t.Fatalf("CreateWorkspace() error = %v", err)
	}
	root, err := wm.CreateTask(wsRow.ID, nil, "root")
	if err != nil {
		t.Fatalf("CreateTask(root) error = %v", err)
	}
	if err := os.WriteFile(filepath.Join(*root.WorktreePath, "scenario"), []byte("hang"), 0o644); err != nil {
		t.Fatalf("write scenario: %v", err)
	}
	children := make([]store.Task, 3)
	for i := range children {
		task, err := wm.CreateTask(wsRow.ID, nil, "child", workspace.WithParentTask(root.ID))
		if err != nil {
			t.Fatalf("CreateTask(child) error = %v", err)
		}
		if err := os.WriteFile(filepath.Join(*task.WorktreePath, "scenario"), []byte("hang"), 0o644); err != nil {
			t.Fatalf("write scenario: %v", err)
		}
		children[i] = task
	}

	start := func(i int, scope []string) runStartResult {
		t.Helper()
		params := map[string]any{"taskId": children[i].ID, "provider": "glm", "prompt": "hi"}
		if scope != nil {
			params["writeScope"] = scope
		}
		sendRequest(t, ws, "start", "run.start", params)
		resp := readEnvelopeFor(t, ws, "start", 15*time.Second)
		if resp.Error != nil {
			t.Fatalf("run.start: %v", resp.Error.Message)
		}
		var started runStartResult
		if err := json.Unmarshal(resp.Result, &started); err != nil {
			t.Fatalf("decode run.start result: %v", err)
		}
		if started.RunID == "" {
			t.Fatal("run.start returned no run id")
		}
		return started
	}

	// The first scoped run in the tree: no warning (nothing to overlap).
	first := start(0, []string{"internal/store"})
	if len(first.Warnings) != 0 {
		t.Fatalf("first scoped run warnings = %v, want none", first.Warnings)
	}

	// An overlapping scope (a file inside the first run's directory):
	// warned, but still started.
	over := start(1, []string{"internal/store/agent_profiles.go", "internal/runs"})
	if len(over.Warnings) == 0 {
		t.Fatal("an overlapping write scope produced no warning; want the advisory warning")
	}
	if !strings.Contains(strings.Join(over.Warnings, " "), "overlaps") {
		t.Fatalf("warnings = %v, want the overlap wording", over.Warnings)
	}

	// A non-overlapping scope: no warning.
	disjoint := start(2, []string{"internal/wsapi", "web/packages/ui"})
	if len(disjoint.Warnings) != 0 {
		t.Fatalf("a non-overlapping scope warned: %v, want none", disjoint.Warnings)
	}

	// A run with no declared scope at all is unchanged (and does not warn
	// either way). A fresh chat: this child's default chat still hangs.
	bareChat, err := wm.CreateChat(children[0].ID, "bare")
	if err != nil {
		t.Fatalf("CreateChat() error = %v", err)
	}
	sendRequest(t, ws, "bare", "run.start", map[string]any{"taskId": children[0].ID, "chatId": bareChat.ID, "provider": "glm", "prompt": "hi"})
	resp := readEnvelopeFor(t, ws, "bare", 15*time.Second)
	if resp.Error != nil {
		t.Fatalf("run.start: %v", resp.Error.Message)
	}
	var bare runStartResult
	if err := json.Unmarshal(resp.Result, &bare); err != nil {
		t.Fatal(err)
	}
	if len(bare.Warnings) != 0 {
		t.Fatalf("an unscoped run warned: %v, want none", bare.Warnings)
	}

	// A scope outside the tree's tasks (a second tree) does not warn
	// against the first tree's run.
	lone := newTestTask(t, wm, "hang")
	sendRequest(t, ws, "lone", "run.start", map[string]any{"taskId": lone.ID, "provider": "glm", "prompt": "hi", "writeScope": []string{"internal/store"}})
	loneResp := readEnvelopeFor(t, ws, "lone", 15*time.Second)
	if loneResp.Error != nil {
		t.Fatalf("run.start in another tree: %v", loneResp.Error.Message)
	}
	var loneRes runStartResult
	if err := json.Unmarshal(loneResp.Result, &loneRes); err != nil {
		t.Fatal(err)
	}
	if len(loneRes.Warnings) != 0 {
		t.Fatalf("a run in another tree warned: %v, want none", loneRes.Warnings)
	}
}
