package wsapi

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/goal"
	"github.com/spacingmind/smind/internal/store"
)

// seatOverlay contributes plugin-owned profiles, as enabled packs do.
type seatOverlay struct{ profiles []store.AgentProfile }

func (o seatOverlay) OwnedProfile(id int64) (store.AgentProfile, bool) {
	for _, p := range o.profiles {
		if p.ID == id {
			return p, true
		}
	}
	return store.AgentProfile{}, false
}
func (o seatOverlay) OwnedProfiles() []store.AgentProfile { return o.profiles }
func (o seatOverlay) OwnedMcp() []store.McpServer         { return nil }
func (o seatOverlay) OwnedMcpForRun() []store.McpServer   { return nil }

type supportEnv struct {
	db                *store.Store
	hs                map[string]handlerFunc
	seat, lookalike   *requestContext
	growth            *requestContext
	elsewhere         *requestContext
	goalID, otherGoal int64
	pokes             int
}

// newSupportEnv: an active goal linked to a task, with a run of the pack's
// own support:responder seat on it, a run of a user profile that only shares
// the seat's name, and a seat run on a task of another goal, which also has
// a run of the Growth pack's growth:writer seat.
func newSupportEnv(t *testing.T) *supportEnv {
	t.Helper()
	db, err := store.Open(filepath.Join(t.TempDir(), "smind.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	owner := goal.SupportPackID
	seatProfile := store.AgentProfile{ID: store.OwnedIDBase + 1, Name: goal.SupportSeat, Provider: "claude-native", Owner: &owner, ReadOnly: true}
	growthOwner := goal.GrowthPackID
	growthProfile := store.AgentProfile{ID: store.OwnedIDBase + 2, Name: goal.GrowthSeat, Provider: "claude-native", Owner: &growthOwner, ReadOnly: true}
	db.SetOverlay(seatOverlay{profiles: []store.AgentProfile{seatProfile, growthProfile}})
	lookalike, err := db.CreateAgentProfile(store.AgentProfile{Name: goal.SupportSeat, Provider: "claude-native"})
	if err != nil {
		t.Fatal(err)
	}
	ws, err := db.CreateWorkspace(store.Workspace{Title: "repo", Path: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	e := &supportEnv{db: db}
	e.hs = goalDraftHandlers(db, func() { e.pokes++ })
	activeGoal := func(title string) int64 {
		g, err := db.CreateGoal(nil, goal.Fields{Title: title, Pack: "support"})
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := db.SetGoalState(g.ID, goal.StateActive); err != nil {
			t.Fatal(err)
		}
		return g.ID
	}
	e.goalID, e.otherGoal = activeGoal("Answer support"), activeGoal("Grow signups")
	run := func(id string, profileID, goalID int64) *requestContext {
		task, err := db.CreateTask(store.Task{WorkspaceID: ws.ID, Title: "support pass " + id})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.LinkGoalTask(goalID, task.ID, "local"); err != nil {
			t.Fatal(err)
		}
		if _, err := db.CreateRun(store.Run{ID: id, TaskID: task.ID, Provider: "claude-native", Prompt: "pass", Status: "running", StartedAt: time.Now(), PermissionMode: "default", ProfileID: profileID}); err != nil {
			t.Fatal(err)
		}
		if err := db.RecordGoalRun(id, goalID, task.ID); err != nil {
			t.Fatal(err)
		}
		return &requestContext{local: true, runScoped: true, ident: runIdentity{taskID: task.ID, runID: id}}
	}
	e.seat = run("seat-run", seatProfile.ID, e.goalID)
	e.lookalike = run("user-run", lookalike.ID, e.goalID)
	e.elsewhere = run("seat-elsewhere", seatProfile.ID, e.otherGoal)
	e.growth = run("growth-run", growthProfile.ID, e.otherGoal)
	return e
}

func (e *supportEnv) call(rc *requestContext, method string, params any) (any, error) {
	raw, _ := json.Marshal(params)
	return e.hs[method](context.Background(), rc, raw)
}

// TestSupportPack_DraftsReply: the pack's seat, running for its goal, drafts
// a reply; the draft waits on a draft_approval decision in the Inbox, and the
// Human's approval marks it approved.
func TestSupportPack_DraftsReply(t *testing.T) {
	t.Parallel()
	e := newSupportEnv(t)
	res, err := e.call(e.seat, "goal.draft", map[string]any{"goalId": e.goalID, "channel": "github_issue", "target": "acme/site#42", "subject": "Cannot log in", "body": "Use the reset link on the sign-in page; see docs/login.md."})
	if err != nil {
		t.Fatal(err)
	}
	out, ok := res.(store.DraftOutcome)
	if !ok || out.Draft.State != goal.DraftWaiting || out.Decision.Kind != goal.DecisionDraftApproval || out.Draft.RunID != "seat-run" || e.pokes != 1 {
		t.Fatalf("goal.draft = %+v (pokes %d)", res, e.pokes)
	}
	if _, err := e.db.AnswerGoalDecision(out.Decision.ID, "approve", "local"); err != nil {
		t.Fatal(err)
	}
	res, err = e.call(&requestContext{local: true}, "goal.drafts", map[string]any{"id": e.goalID})
	if err != nil {
		t.Fatal(err)
	}
	drafts := res.(map[string]any)["drafts"].([]store.GoalDraft)
	if len(drafts) != 1 || drafts[0].State != goal.DraftApproved || drafts[0].Body == "" {
		t.Fatalf("goal.drafts = %+v", drafts)
	}

	for name, tc := range map[string]struct {
		rc     *requestContext
		params map[string]any
		code   string
	}{
		"a user profile named like the seat": {e.lookalike, map[string]any{"goalId": e.goalID, "channel": "github_issue", "target": "acme/site#1", "subject": "s", "body": "b"}, codeForbidden},
		"the seat for another goal":          {e.elsewhere, map[string]any{"goalId": e.goalID, "channel": "github_issue", "target": "acme/site#1", "subject": "s", "body": "b"}, codeForbidden},
		"the Human":                          {&requestContext{local: true}, map[string]any{"goalId": e.goalID, "channel": "github_issue", "target": "acme/site#1", "subject": "s", "body": "b"}, codeForbidden},
		"a mail draft":                       {e.seat, map[string]any{"goalId": e.goalID, "channel": "email", "target": "a@b.c", "subject": "s", "body": "b"}, codeInvalid},
		"a page outside docs":                {e.seat, map[string]any{"goalId": e.goalID, "channel": "docs_page", "target": "README.md", "subject": "s", "body": "b"}, codeInvalid},
	} {
		if _, err := e.call(tc.rc, "goal.draft", tc.params); goalErrCode(err) != tc.code {
			t.Errorf("%s: %v, want %s", name, err, tc.code)
		}
	}
	if open, _ := e.db.ListOpenGoalDecisions(); len(open) != 0 {
		t.Fatalf("open decisions after the refused calls = %+v, want none", open)
	}
}

// TestGrowthPack_DraftsReleaseNotes (#1586): the Growth seat drafts release
// notes, a weekly changelog and a broken-links report for its goal, each
// waiting for the Human; it cannot draft a Support reply, and the Support
// seat cannot draft release notes.
func TestGrowthPack_DraftsReleaseNotes(t *testing.T) {
	t.Parallel()
	e := newSupportEnv(t)
	notes := goal.ReleaseNotes("v1.2.0", []goal.MergedPR{{Number: 7, Title: "feat: Growth pack"}})
	for _, d := range []map[string]any{
		{"goalId": e.otherGoal, "channel": "github_release", "target": "acme/site@v1.2.0", "subject": "v1.2.0", "body": notes},
		{"goalId": e.otherGoal, "channel": "changelog", "target": "docs/changelog/2026-12-14.md", "subject": "Week of Dec 14", "body": "- Growth pack (#7)"},
		{"goalId": e.otherGoal, "channel": "docs_links", "target": "docs/setup.md", "subject": "1 broken link", "body": "- ./old-install.md is missing"},
	} {
		res, err := e.call(e.growth, "goal.draft", d)
		if err != nil {
			t.Fatalf("%v: %v", d["channel"], err)
		}
		out := res.(store.DraftOutcome)
		if out.Draft.State != goal.DraftWaiting || out.Decision.Kind != goal.DecisionDraftApproval || out.Decision.RaisedBy != "growth run growth-run" {
			t.Fatalf("%v: goal.draft = %+v", d["channel"], out)
		}
	}
	if open, _ := e.db.ListOpenGoalDecisions(); len(open) != 3 {
		t.Fatalf("open decisions = %d, want the three drafts waiting for the Human", len(open))
	}
	for name, tc := range map[string]struct {
		rc     *requestContext
		params map[string]any
	}{
		"growth drafting a support reply":    {e.growth, map[string]any{"goalId": e.otherGoal, "channel": "github_issue", "target": "acme/site#1", "subject": "s", "body": "b"}},
		"support drafting release notes":     {e.seat, map[string]any{"goalId": e.goalID, "channel": "github_release", "target": "acme/site@v1", "subject": "s", "body": "b"}},
		"growth drafting a social post":      {e.growth, map[string]any{"goalId": e.otherGoal, "channel": "social_post", "target": "x", "subject": "s", "body": "b"}},
		"release notes with an issue target": {e.growth, map[string]any{"goalId": e.otherGoal, "channel": "github_release", "target": "acme/site#3", "subject": "s", "body": "b"}},
	} {
		if _, err := e.call(tc.rc, "goal.draft", tc.params); goalErrCode(err) != codeInvalid {
			t.Errorf("%s: %v, want %s", name, err, codeInvalid)
		}
	}
	if _, err := e.call(e.growth, "goal.draft", map[string]any{"goalId": e.goalID, "channel": "changelog", "target": "docs/c.md", "subject": "s", "body": "b"}); goalErrCode(err) != codeForbidden {
		t.Errorf("growth seat on another goal: %v, want %s", err, codeForbidden)
	}
}
