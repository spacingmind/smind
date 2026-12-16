package wsapi

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/spacingmind/smind/internal/forge"
	"github.com/spacingmind/smind/internal/goal"
	"github.com/spacingmind/smind/internal/inbox"
	"github.com/spacingmind/smind/internal/scratch"
	"github.com/spacingmind/smind/internal/store"
)

// fakeIssueForge lists open issues and records the issues it is asked to
// open. Only Search and CreateIssue are called; the embedded Provider is nil.
type fakeIssueForge struct {
	forge.Provider
	open    []forge.Item
	created []forge.CreateIssueInput
	dirs    []string
}

func (f *fakeIssueForge) Search(_ context.Context, dir, kind, query string, _ int) (forge.SearchResult, error) {
	if kind != "issue" {
		return forge.SearchResult{}, fmt.Errorf("kind %q", kind)
	}
	f.dirs = append(f.dirs, dir)
	var out []forge.Item
	for _, it := range f.open {
		if strings.Contains(strings.ToLower(it.Title), strings.ToLower(strings.Fields(query)[0])) {
			out = append(out, it)
		}
	}
	return forge.SearchResult{Repo: "o/r", Items: out}, nil
}

func (f *fakeIssueForge) CreateIssue(_ context.Context, dir string, in forge.CreateIssueInput) (forge.IssueRef, error) {
	f.dirs = append(f.dirs, dir)
	f.created = append(f.created, in)
	n := 100 + len(f.created)
	return forge.IssueRef{Number: n, URL: fmt.Sprintf("https://github.com/o/r/issues/%d", n)}, nil
}

// applyEnv is a planEnv with a plan applier over a fake forge.
type applyEnv struct {
	*planEnv
	forge *fakeIssueForge
	p     *planApplier
}

func newApplyEnv(t *testing.T) *applyEnv {
	t.Helper()
	e := newPlanEnv(t)
	// Non-code items become no-worktree tasks, which live in a scratch dir
	// (the daemon wires one in cmd/smind).
	e.wm.SetScratchManager(scratch.New(t.TempDir()))
	f := &fakeIssueForge{}
	return &applyEnv{planEnv: e, forge: f, p: newPlanApplier(e.wm, e.db, func() forge.Provider { return f })}
}

// approved submits plan for g at L1 and answers its decision with option.
func (e *applyEnv) answered(t *testing.T, g goal.Goal, plan any, option string) store.GoalPlan {
	t.Helper()
	out, err := e.submit(t, e.planner, g.ID, plan)
	if err != nil || out.Decision == nil {
		t.Fatalf("submit: %+v, %v", out, err)
	}
	if _, err := e.act(t, goalDecisionHuman(), inbox.GoalDecisionKey(out.Decision.ID), option); err != nil {
		t.Fatalf("%s: %v", option, err)
	}
	return out.Plan
}

func codeItems(titles ...string) map[string]any {
	items := make([]map[string]any, len(titles))
	for i, title := range titles {
		items[i] = map[string]any{"title": title, "function": "engineering", "scope": "The signup form", "effect": "signups +5/week", "size": "S"}
	}
	return map[string]any{"summary": "Fix the funnel", "items": items}
}

// Approved code items become issues labelled with the goal in the goal's
// workspace repo, with the goal in the body; a second pass opens nothing new.
func TestPlanApply_CreatesLabelledIssues(t *testing.T) {
	e := newApplyEnv(t)
	g := e.seated(t, "Reach 100 signups", goal.AutonomyL1)
	plan := e.answered(t, g, codeItems("Add a pricing page", "Shorten the signup form"), "approve")
	if n := e.p.applyAll(context.Background()); n != 2 {
		t.Fatalf("applied %d items, want 2", n)
	}
	ws, err := e.wm.GetWorkspace(e.task.WorkspaceID)
	if err != nil {
		t.Fatal(err)
	}
	if len(e.forge.created) != 2 {
		t.Fatalf("created = %+v, want 2 issues", e.forge.created)
	}
	for i, in := range e.forge.created {
		if len(in.Labels) != 1 || in.Labels[0] != goalLabel(g.ID) || !strings.Contains(in.Body, fmt.Sprintf("smind goal %d", g.ID)) || !strings.Contains(in.Body, "The signup form") {
			t.Fatalf("issue %d = %+v, want the goal label and a link to the goal", i, in)
		}
	}
	for _, d := range e.forge.dirs {
		if d != ws.Path {
			t.Fatalf("forge called in %q, want the goal's workspace %q", d, ws.Path)
		}
	}
	recs, err := e.db.ListPlanItemRecords(plan.ID)
	if err != nil || len(recs) != 2 || recs[0].Kind != store.PlanItemIssue || recs[0].IssueNumber == nil || *recs[0].IssueNumber != 101 || recs[1].Linked {
		t.Fatalf("records = %+v, %v; want two opened issues", recs, err)
	}
	if n := e.p.applyAll(context.Background()); n != 0 || len(e.forge.created) != 2 {
		t.Fatalf("second pass applied %d and created %d, want nothing new", n, len(e.forge.created))
	}
}

// An open issue with the same title (case and spacing aside) is linked
// instead of a new one being opened.
func TestPlanApply_DedupesExisting(t *testing.T) {
	e := newApplyEnv(t)
	e.forge.open = []forge.Item{{Number: 7, Title: "add  a Pricing page", State: "OPEN", URL: "https://github.com/o/r/issues/7"}}
	g := e.seated(t, "Reach 100 signups", goal.AutonomyL1)
	plan := e.answered(t, g, codeItems("Add a pricing page", "Add a pricing page FAQ"), "approve")
	if n := e.p.applyAll(context.Background()); n != 2 {
		t.Fatalf("applied %d items, want 2", n)
	}
	if len(e.forge.created) != 1 || e.forge.created[0].Title != "Add a pricing page FAQ" {
		t.Fatalf("created = %+v, want only the FAQ issue", e.forge.created)
	}
	recs, err := e.db.ListPlanItemRecords(plan.ID)
	if err != nil || len(recs) != 2 || !recs[0].Linked || *recs[0].IssueNumber != 7 || recs[1].Linked {
		t.Fatalf("records = %+v, %v; want #7 linked and one opened", recs, err)
	}
}

// A non-code item becomes an smind task in the goal's workspace, linked to
// the goal; a rejected plan makes nothing.
func TestPlanApply_NonCodeBecomesTask(t *testing.T) {
	e := newApplyEnv(t)
	g := e.seated(t, "Reach 100 signups", goal.AutonomyL1)
	rejected := e.answered(t, g, codeItems("Rewrite everything"), "reject")
	plan := e.answered(t, g, map[string]any{"items": []map[string]any{
		{"title": "Email the waitlist", "function": "growth", "scope": "The 40 people on the waitlist", "effect": "10 signups", "size": "S"},
	}}, "approve")
	if n := e.p.applyAll(context.Background()); n != 1 {
		t.Fatalf("applied %d items, want 1", n)
	}
	if len(e.forge.created) != 0 || len(e.forge.dirs) != 0 {
		t.Fatalf("forge used for a non-code item or a rejected plan: %+v %+v", e.forge.created, e.forge.dirs)
	}
	if recs, err := e.db.ListPlanItemRecords(rejected.ID); err != nil || len(recs) != 0 {
		t.Fatalf("rejected plan records = %+v, %v; want none", recs, err)
	}
	recs, err := e.db.ListPlanItemRecords(plan.ID)
	if err != nil || len(recs) != 1 || recs[0].Kind != store.PlanItemTask || recs[0].TaskID == nil {
		t.Fatalf("records = %+v, %v; want one task", recs, err)
	}
	task, err := e.wm.GetTask(*recs[0].TaskID)
	if err != nil || task.Title != "Email the waitlist" || task.WorkspaceID != e.task.WorkspaceID {
		t.Fatalf("task = %+v, %v; want the item's task in the goal's workspace", task, err)
	}
	if seat, ok, err := e.db.GoalForTask(task.ID); err != nil || !ok || seat != g.ID {
		t.Fatalf("task goal = %d, %v, %v; want goal %d", seat, ok, err, g.ID)
	}
	if _, err := e.db.RecordGoalPlanItem(store.GoalPlanItem{PlanID: rejected.ID, ItemIndex: 0, Kind: store.PlanItemTask, TaskID: &task.ID}); err == nil {
		t.Fatal("a rejected plan's item was recorded")
	}
}
