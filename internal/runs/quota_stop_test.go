package runs

import (
	"strings"
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/providers"
	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/taskrunner"
)

const agyQuotaText = "⚠ Individual quota reached. Please upgrade your subscription to increase your limits. Resets in 75h54m55s."

// finishAgy finishes a hand-built antigravity run that ended normally (nil
// error) with text as its only message, the way run 79f4a910 ended.
func finishAgy(t *testing.T, id, text string) (*store.Store, RunStatus) {
	t.Helper()
	wm, st := newTestWorkspaceManager(t)
	task := newTestTask(t, wm, "")
	reg := newTestRegistry(t, st)
	if _, err := st.CreateRun(store.Run{ID: id, TaskID: task.ID, Provider: providers.IDAntigravity, Prompt: "p", Status: "running", StartedAt: time.Now().UTC()}); err != nil {
		t.Fatalf("CreateRun: %v", err)
	}
	r := registerTestRun(reg, id)
	r.taskID, r.provider, r.prompt = task.ID, taskrunner.Provider(providers.IDAntigravity), "p"
	reg.record(r, Event{Type: taskrunner.EventTypeText, Text: text})
	reg.finish(r, nil)
	_, status, err := reg.History(id)
	if err != nil {
		t.Fatalf("History: %v", err)
	}
	return st, status
}

// AC: the AGY "Individual quota reached ... Resets in 75h54m55s" output gives
// plan_window_exhausted with resetAt about now+75h55m, instead of done.
func TestAgyQuotaText_ClassifiedWithReset(t *testing.T) {
	t.Parallel()
	before := time.Now()
	st, got := finishAgy(t, "agy-quota", agyQuotaText)
	if got.Status != StatusError || got.FailureKind != "plan_window_exhausted" {
		t.Fatalf("status/kind = %q/%q, want error/plan_window_exhausted", got.Status, got.FailureKind)
	}
	want := before.Add(75*time.Hour + 54*time.Minute + 55*time.Second)
	if got.FailureResetAt == nil || got.FailureResetAt.Sub(want).Abs() > time.Minute {
		t.Fatalf("FailureResetAt = %v, want about %v", got.FailureResetAt, want)
	}
	row, err := st.GetRun("agy-quota")
	if err != nil || row.FailureKind != "plan_window_exhausted" || row.FailureResetAt == nil {
		t.Fatalf("stored failure = %q %v (err %v)", row.FailureKind, row.FailureResetAt, err)
	}
}

// An ordinary antigravity answer, and one that only mentions quota, stays done.
func TestAgyQuotaText_OrdinaryRunStaysDone(t *testing.T) {
	t.Parallel()
	for i, text := range []string{"All done, tests pass.", "I added a quota reached banner to the settings page."} {
		_, got := finishAgy(t, "agy-ok-"+string(rune('a'+i)), text)
		if got.Status != StatusDone || got.FailureKind != "" {
			t.Fatalf("%q: status/kind = %q/%q, want done/none", text, got.Status, got.FailureKind)
		}
	}
}

// AC: a CLI-sent (human) run in a child task that fails with a limit kind tells
// the parent's live chat exactly once, with the kind and the reset.
func TestChildFailure_NotifiesParent_WhenHumanSent(t *testing.T) {
	e := newNotifyEnv(t)
	writeScenario(t, e.child, "quota-error")
	out, err := e.reg.StartWhenBusy(t.Context(), e.wm, e.runner, e.child.ID, 0, taskrunner.ProviderGLM, "work", taskrunner.PermissionSettings{}, "", WhenBusyReject, store.ChatQueueSourceHuman, 0, 0)
	if err != nil {
		t.Fatalf("StartWhenBusy() error = %v", err)
	}
	waitForStatus(t, e.reg, out.RunID, StatusError, 10*time.Second)
	waitForSettled(t, e.st, out.RunID)
	evalFollows(t, e.reg, e.child.ID)
	evalFollows(t, e.reg, e.child.ID) // a second pass must not notify again

	items := e.events(t, e.parentChat.ID)
	if len(items) != 1 {
		t.Fatalf("child_event items = %d, want exactly 1: %+v", len(items), items)
	}
	p := items[0].Prompt
	if !strings.Contains(p, "run "+out.RunID) || !strings.Contains(p, "plan_window_exhausted") || !strings.Contains(p, "resets") {
		t.Fatalf("notice = %q, want the run, the failure kind and the reset", p)
	}
}

// AC: onRateLimit: wait with a reset beyond the threshold does not hold a retry:
// the run stays failed and its follower is notified.
func TestRateLimitWait_LongReset_FailsAndNotifies(t *testing.T) {
	e := newNotifyEnv(t)
	pid := profileWith(t, e.st, "wait")
	r := e.failedRun(t, "long-wait", failedOpts{taskID: e.child.ID, profileID: pid})
	e.finishRateLimited(r, time.Now().Add(75*time.Hour))
	evalFollows(t, e.reg, e.child.ID)

	if items := retryItems(t, e.st, r.chatID); len(items) != 0 {
		t.Fatalf("retry items = %d, want none for a reset 75h away: %+v", len(items), items)
	}
	row, err := e.st.GetRun("long-wait")
	if err != nil || row.Status != string(StatusError) || row.FailureKind != "plan_window_exhausted" {
		t.Fatalf("run = %q/%q (err %v), want error/plan_window_exhausted", row.Status, row.FailureKind, err)
	}
	items := e.events(t, e.parentChat.ID)
	if len(items) != 1 || !strings.Contains(items[0].Prompt, "plan_window_exhausted") {
		t.Fatalf("parent notices = %+v, want one naming plan_window_exhausted", items)
	}
}

// A reset inside the threshold is still waited on (the existing behaviour).
func TestRateLimitWait_ShortReset_StillRequeues(t *testing.T) {
	t.Parallel()
	e := newQueuedTestEnv(t, "")
	pid := profileWith(t, e.st, "wait")
	r := e.failedRun(t, "short-wait", failedOpts{profileID: pid})
	e.finishRateLimited(r, time.Now().Add(2*time.Hour))
	if items := retryItems(t, e.st, r.chatID); len(items) != 1 {
		t.Fatalf("retry items = %d, want 1 for a reset 2h away", len(items))
	}
}
