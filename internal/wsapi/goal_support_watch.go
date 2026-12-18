package wsapi

// goal_support_watch.go -- the goal runner starts a goal's Support seat when
// new GitHub issues or Discussions arrive (#1585). The Human decided it: the
// seat runs only for new items, and at most one run at a time, since every
// run costs model money.
//
// A goal has a Support seat when one of its linked tasks last ran as the
// Support pack's own seat profile (support:responder): the Human starts the
// seat once, by hand, on a task linked to the goal. After that each runner
// pass (at most once per supportWatchEvery for a goal) looks in the task's
// repository for issues and Discussions created after the goal's watermark.
// When there are any and the task is idle, it sends the seat one pass prompt
// as an automation run of the same profile, so the goal's budget and
// connection grants apply, and moves the watermark. A busy task starts
// nothing and keeps the watermark, so the next look tries again. The first
// look only sets the watermark: items from before it are not new.

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/spacingmind/smind/internal/forge"
	"github.com/spacingmind/smind/internal/goal"
	"github.com/spacingmind/smind/internal/runs"
	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/taskrunner"
	"github.com/spacingmind/smind/internal/workspace"
)

// supportWatchEvery is the shortest gap between two looks for one goal.
const supportWatchEvery = 10 * time.Minute

// supportWatchLimit caps the items one look reads of each kind.
const supportWatchLimit = 20

// supportSeatTask is the task a goal's Support seat runs on.
type supportSeatTask struct {
	TaskID    int64
	ProfileID int64
	Dir       string // the task's workspace repository
}

// supportWatch looks for new items for goals with a Support seat. seat,
// forge, start and now are seams the tests replace.
type supportWatch struct {
	db    *store.Store
	forge func() forge.Provider
	// seat finds the goal's Support seat task; ok is false when it has none.
	seat func(goalID int64) (supportSeatTask, bool, error)
	// start sends prompt to the seat task as a run of its profile. started
	// is false when the task was busy and nothing started.
	start func(t supportSeatTask, prompt string) (started bool, err error)
	now   func() time.Time
	every time.Duration

	mu       sync.Mutex
	lastLook map[int64]time.Time
}

func newSupportWatch(db *store.Store, prov func() forge.Provider, wm *workspace.Manager, reg *runs.Registry, runner *taskrunner.Runner) *supportWatch {
	return &supportWatch{
		db:       db,
		forge:    prov,
		seat:     supportSeatFor(db),
		start:    startSupportSeat(db, wm, reg, runner),
		now:      time.Now,
		every:    supportWatchEvery,
		lastLook: map[int64]time.Time{},
	}
}

// look checks goal g once and returns the work it woke ("" when none).
func (w *supportWatch) look(ctx context.Context, g goal.Goal) (string, error) {
	if w == nil {
		return "", nil
	}
	now := w.now()
	w.mu.Lock()
	if last, ok := w.lastLook[g.ID]; ok && now.Sub(last) < w.every {
		w.mu.Unlock()
		return "", nil
	}
	w.lastLook[g.ID] = now
	w.mu.Unlock()

	seat, ok, err := w.seat(g.ID)
	if err != nil || !ok {
		return "", err
	}
	since, seen, err := w.db.GoalSupportSeenAt(g.ID)
	if err != nil {
		return "", err
	}
	if !seen {
		return "", w.db.SetGoalSupportSeenAt(g.ID, now)
	}
	var fp forge.Provider
	if w.forge != nil {
		fp = w.forge()
	}
	if fp == nil || strings.TrimSpace(seat.Dir) == "" {
		return "", nil
	}
	issues, discussions, err := newSupportItems(ctx, fp, seat.Dir, since)
	if err != nil {
		return "", err
	}
	if len(issues) == 0 && len(discussions) == 0 {
		return "", nil
	}
	started, err := w.start(seat, supportPassPrompt(since, issues, discussions))
	if err != nil || !started {
		return "", err
	}
	if err := w.db.SetGoalSupportSeenAt(g.ID, now); err != nil {
		return "", err
	}
	return fmt.Sprintf("Start the Support seat for %s.", supportItemCount(len(issues), len(discussions))), nil
}

// newSupportItems lists the issue and Discussion numbers of dir's repo
// created after since. Discussions are read when the provider can.
func newSupportItems(ctx context.Context, fp forge.Provider, dir string, since time.Time) (issues, discussions []int, err error) {
	q := "is:issue created:>" + since.UTC().Format(time.RFC3339) + " sort:created-asc"
	res, ierr := fp.Search(ctx, dir, "issue", q, supportWatchLimit)
	if ierr == nil {
		for _, it := range res.Items {
			if it.Number > 0 {
				issues = append(issues, it.Number)
			}
		}
	}
	var derr error
	if dl, ok := fp.(forge.DiscussionLister); ok {
		var items []forge.Item
		items, derr = dl.NewDiscussions(ctx, dir, since, supportWatchLimit)
		for _, it := range items {
			if it.Number > 0 {
				discussions = append(discussions, it.Number)
			}
		}
	}
	if ierr != nil && (derr != nil || len(discussions) == 0) {
		return nil, nil, errors.Join(ierr, derr)
	}
	return issues, discussions, nil
}

func supportItemCount(issues, discussions int) string {
	var parts []string
	if issues > 0 {
		parts = append(parts, plural(issues, "new issue", "new issues"))
	}
	if discussions > 0 {
		parts = append(parts, plural(discussions, "new Discussion", "new Discussions"))
	}
	return strings.Join(parts, " and ")
}

func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return strconv.Itoa(n) + " " + many
}

func joinNumbers(ns []int) string {
	s := make([]string, len(ns))
	for i, n := range ns {
		s[i] = "#" + strconv.Itoa(n)
	}
	return strings.Join(s, ", ")
}

// supportPassPrompt is the seat's prompt for one look. It names the items by
// number only: their text is read by the seat, as data.
func supportPassPrompt(since time.Time, issues, discussions []int) string {
	var b strings.Builder
	b.WriteString("New items arrived for my goal since ")
	b.WriteString(since.UTC().Format(time.RFC3339))
	b.WriteString(":")
	if len(issues) > 0 {
		b.WriteString(" GitHub issues " + joinNumbers(issues) + ".")
	}
	if len(discussions) > 0 {
		b.WriteString(" GitHub Discussions " + joinNumbers(discussions) + ".")
	}
	b.WriteString(" Read my goal with goal_read and its earlier drafts with goal_draft_list, then read these items, read only. For each one, classify it with the support-classify skill and submit one drafted first reply with goal_draft, or a docs page draft with the support-docs-page skill when the same question already has two or more earlier drafts. Send nothing yourself: every draft waits in the Inbox for me.")
	return b.String()
}

// supportSeatFor finds a goal's Support seat task: a linked, unarchived task
// whose newest run was the Support pack's own seat profile.
func supportSeatFor(db *store.Store) func(goalID int64) (supportSeatTask, bool, error) {
	return func(goalID int64) (supportSeatTask, bool, error) {
		links, err := db.ListGoalTaskLinks(goalID)
		if err != nil {
			return supportSeatTask{}, false, err
		}
		for _, l := range links {
			t, err := db.GetTask(l.TaskID)
			if err != nil || t.ArchivedAt != nil || t.Kind == store.TaskKindSystem {
				continue
			}
			rs, err := db.ListRunsByTask(t.ID, 1)
			if err != nil || len(rs) == 0 || rs[0].ProfileID == 0 {
				continue
			}
			prof, err := db.GetAgentProfile(rs[0].ProfileID)
			if err != nil || !goal.IsSupportSeat(prof.Name, prof.Owner) {
				continue
			}
			ws, err := db.GetWorkspace(t.WorkspaceID)
			if err != nil {
				continue
			}
			return supportSeatTask{TaskID: t.ID, ProfileID: prof.ID, Dir: ws.Path}, true, nil
		}
		return supportSeatTask{}, false, nil
	}
}

// startSupportSeat starts the seat run on the task's default chat as an
// automation run of the seat profile. A busy chat starts nothing.
func startSupportSeat(db *store.Store, wm *workspace.Manager, reg *runs.Registry, runner *taskrunner.Runner) func(supportSeatTask, string) (bool, error) {
	return func(t supportSeatTask, prompt string) (bool, error) {
		if wm == nil || reg == nil || runner == nil {
			return false, nil
		}
		prof, err := db.GetAgentProfile(t.ProfileID)
		if err != nil {
			return false, err
		}
		chat, err := wm.DefaultChat(t.TaskID)
		if err != nil {
			return false, err
		}
		opts := []runs.StartOption{runs.WithProfile(prof.ID)}
		if prof.Model != "" {
			opts = append(opts, runs.WithModel(prof.Model))
		}
		// AutoAccept is never on: the seat's catalogue and the goal's grants
		// decide what it may do.
		_, err = reg.StartWhenBusy(context.Background(), wm, runner, t.TaskID, chat.ID, taskrunner.Provider(prof.Provider), prompt,
			taskrunner.PermissionSettings{Mode: prof.PermissionMode}, taskrunner.ThinkingLevel(prof.ThinkingLevel),
			runs.WhenBusyReject, store.ChatQueueSourceAutomation, 0, 0, opts...)
		var busy *runs.ChatBusyError
		var folder *runs.FolderBusyError
		var setup *runs.SetupBusyError
		if errors.As(err, &busy) || errors.As(err, &folder) || errors.As(err, &setup) {
			return false, nil
		}
		return err == nil, err
	}
}
