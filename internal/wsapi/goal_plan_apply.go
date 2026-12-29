package wsapi

// goal_plan_apply.go -- the daemon turns an approved goal plan into work
// (#1578). An item whose function is engineering (the goal's pack when the
// item names none) becomes a GitHub issue labelled goal:<id> in the goal's
// workspace repo, or an open issue with the same title is linked instead; any
// other item becomes an smind task in that workspace, linked to the goal.
// The daemon does this, not an agent, so no agent gets an issue-writing tool.
// Each item is recorded once (store.RecordGoalPlanItem), so a pass after a
// restart or a failed call picks up only what is left. Rejected and waiting
// plans are never applied.

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strings"
	"sync"
	"time"

	"github.com/spacingmind/smind/internal/crash"
	"github.com/spacingmind/smind/internal/forge"
	"github.com/spacingmind/smind/internal/goal"
	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/toolsets"
	"github.com/spacingmind/smind/internal/workspace"
)

// PlanApplyInterval is how often the daemon looks for approved plans with
// items left to apply (an approval also starts a pass at once).
const PlanApplyInterval = 5 * time.Minute

// planApplyTimeout bounds one pass.
const planApplyTimeout = 5 * time.Minute

// codePack is the function whose plan items become GitHub issues.
const codePack = "engineering"

// planApplier applies approved plans. place, newTask and forge are seams the
// tests replace.
type planApplier struct {
	db      *store.Store
	place   func(goalID int64) (store.Workspace, error)
	newTask func(workspaceID int64, title string) (store.Task, error)
	forge   func() forge.Provider

	mu   sync.Mutex // one pass at a time
	kick chan struct{}
}

func newPlanApplier(wm *workspace.Manager, db *store.Store, prov func() forge.Provider) *planApplier {
	return &planApplier{
		db:    db,
		place: goalWorkspace(wm, db),
		newTask: func(workspaceID int64, title string) (store.Task, error) {
			return wm.CreateTask(workspaceID, nil, title, workspace.WithWorktreeMode("none"))
		},
		forge: prov,
		kick:  make(chan struct{}, 1),
	}
}

// Kick asks for a pass soon; it never blocks.
func (p *planApplier) Kick() {
	if p == nil {
		return
	}
	select {
	case p.kick <- struct{}{}:
	default:
	}
}

// goalLabel is the label of a goal's issues.
func goalLabel(goalID int64) string { return fmt.Sprintf("goal:%d", goalID) }

// isCodeItem reports whether an item becomes a GitHub issue.
func isCodeItem(it goal.PlanItem, g goal.Goal) bool {
	fn := strings.TrimSpace(it.Function)
	if fn == "" {
		fn = g.Pack
	}
	return strings.EqualFold(fn, codePack)
}

// sameTitle compares two titles as a person would: case and runs of spaces
// do not matter.
func sameTitle(a, b string) bool {
	return strings.EqualFold(strings.Join(strings.Fields(a), " "), strings.Join(strings.Fields(b), " "))
}

// applyAll applies every approved plan that has items left. It returns how
// many items it recorded.
func (p *planApplier) applyAll(ctx context.Context) int {
	p.mu.Lock()
	defer p.mu.Unlock()
	plans, err := p.db.ListPlansToApply()
	if err != nil {
		log.Printf("goal plans: list plans to apply: %v", err)
		return 0
	}
	n := 0
	for _, plan := range plans {
		if ctx.Err() != nil {
			break
		}
		n += p.applyPlan(ctx, plan)
	}
	return n
}

// applyPlan applies one plan's unrecorded items. An item that fails is
// logged and left for the next pass.
func (p *planApplier) applyPlan(ctx context.Context, plan store.GoalPlan) int {
	g, err := p.db.GetGoal(plan.GoalID)
	if err != nil {
		log.Printf("goal plans: plan %d: %v", plan.ID, err)
		return 0
	}
	ws, err := p.place(g.ID)
	if err != nil {
		log.Printf("goal plans: plan %d: %v", plan.ID, err)
		return 0
	}
	recs, err := p.db.ListPlanItemRecords(plan.ID)
	if err != nil {
		log.Printf("goal plans: plan %d: %v", plan.ID, err)
		return 0
	}
	done := map[int]bool{}
	for _, r := range recs {
		done[r.ItemIndex] = true
	}
	n := 0
	for i, it := range plan.Plan.Items {
		if done[i] || ctx.Err() != nil {
			continue
		}
		var rec store.GoalPlanItem
		if isCodeItem(it, g) {
			rec, err = p.issueFor(ctx, ws.Path, g, plan, i, it)
		} else {
			rec, err = p.taskFor(ws.ID, g, plan, it)
		}
		if err != nil {
			log.Printf("goal plans: plan %d item %d: %v", plan.ID, i, err)
			continue
		}
		rec.PlanID, rec.ItemIndex = plan.ID, i
		if _, err := p.db.RecordGoalPlanItem(rec); err != nil && !errors.Is(err, store.ErrPlanItemRecorded) {
			log.Printf("goal plans: plan %d item %d: record: %v", plan.ID, i, err)
			continue
		}
		n++
	}
	return n
}

// issueFor links an open issue with the item's title, or opens one labelled
// with the goal.
func (p *planApplier) issueFor(ctx context.Context, dir string, g goal.Goal, plan store.GoalPlan, i int, it goal.PlanItem) (store.GoalPlanItem, error) {
	var prov forge.Provider
	if p.forge != nil {
		prov = p.forge()
	}
	creator, ok := prov.(forge.IssueCreator)
	if prov == nil || !ok {
		return store.GoalPlanItem{}, errors.New("no forge client can open issues on this daemon")
	}
	res, err := prov.Search(ctx, dir, "issue", it.Title, 30)
	if err != nil {
		return store.GoalPlanItem{}, fmt.Errorf("look for an open issue with the same title: %w", err)
	}
	for _, open := range res.Items {
		if open.Number > 0 && sameTitle(open.Title, it.Title) && (open.State == "" || strings.EqualFold(open.State, "open")) {
			num := open.Number
			return store.GoalPlanItem{Kind: store.PlanItemIssue, IssueNumber: &num, IssueURL: open.URL, Linked: true}, nil
		}
	}
	ref, err := creator.CreateIssue(ctx, dir, forge.CreateIssueInput{Title: it.Title, Body: planIssueBody(g, plan, i, it), Labels: []string{goalLabel(g.ID)}})
	if err != nil {
		return store.GoalPlanItem{}, fmt.Errorf("open issue: %w", err)
	}
	num := ref.Number
	return store.GoalPlanItem{Kind: store.PlanItemIssue, IssueNumber: &num, IssueURL: ref.URL}, nil
}

// taskFor makes an smind task for the item and links it to the goal.
func (p *planApplier) taskFor(workspaceID int64, g goal.Goal, plan store.GoalPlan, it goal.PlanItem) (store.GoalPlanItem, error) {
	t, err := p.newTask(workspaceID, it.Title)
	if err != nil {
		return store.GoalPlanItem{}, fmt.Errorf("create task: %w", err)
	}
	if _, err := p.db.LinkGoalTask(g.ID, t.ID, fmt.Sprintf("plan %d", plan.ID)); err != nil {
		return store.GoalPlanItem{}, fmt.Errorf("link task %d to goal %d: %w", t.ID, g.ID, err)
	}
	id := t.ID
	return store.GoalPlanItem{Kind: store.PlanItemTask, TaskID: &id}, nil
}

// planIssueBody is the body of an issue opened for a plan item: the item's
// scope and expected effect, and a link back to the goal.
func planIssueBody(g goal.Goal, plan store.GoalPlan, i int, it goal.PlanItem) string {
	var b strings.Builder
	fmt.Fprintf(&b, "### Scope\n%s\n\n### Expected effect\n%s\n\n", it.Scope, it.Effect)
	fmt.Fprintf(&b, "Size: %s\n\n", it.Size)
	fmt.Fprintf(&b, "Part of smind goal %d (%s), item %d of plan %d.\n", g.ID, g.Title, i+1, plan.ID)
	return b.String()
}

// StartGoalPlans applies approved plans every interval, and soon after each
// approval, until StopGoalPlans (API.Close calls it). Safe to call once.
func (a *API) StartGoalPlans(interval time.Duration) {
	if a.plans == nil || interval <= 0 {
		return
	}
	a.plansMu.Lock()
	defer a.plansMu.Unlock()
	if a.plansStop != nil {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	a.plansStop = func() { cancel(); <-done }
	p := a.plans
	crash.Go("wsapi.goalPlanApply", func() {
		defer close(done)
		tick := time.NewTicker(interval)
		defer tick.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
				if !a.Runs.ToolOn(toolsets.Goals) {
					continue
				}
			case <-p.kick: // a Human approved a plan: apply it, on or off
			}
			pass, stop := context.WithTimeout(ctx, planApplyTimeout)
			p.applyAll(pass)
			stop()
		}
	})
}

// StopGoalPlans stops applying plans.
func (a *API) StopGoalPlans() {
	a.plansMu.Lock()
	stop := a.plansStop
	a.plansStop = nil
	a.plansMu.Unlock()
	if stop != nil {
		stop()
	}
}
