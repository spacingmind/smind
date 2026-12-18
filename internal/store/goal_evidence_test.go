package store

import (
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/goal"
)

// The first-pass rate counts each of the goal's tasks once, by its first
// reviewed delivery; drafts count by the Human's answer; reverts stay
// unmeasured; another goal's work never counts.
func TestGoalEvidence_FirstPassDraftsAndOtherGoals(t *testing.T) {
	t.Parallel()
	e := newGoalSpendEnv(t)
	g := activeGoal(t, e.s, "Ship the site")
	other := e.goal(t, nil, "Other", nil)
	ev, err := e.s.GoalEvidence(g.ID)
	if err != nil {
		t.Fatal(err)
	}
	if ev.ReviewedTasks != 0 || ev.FirstPassPct != nil || ev.RevertsMeasured {
		t.Fatalf("empty evidence = %+v", ev)
	}

	a, b, c, d := e.task(t, nil), e.task(t, nil), e.task(t, nil), e.task(t, nil)
	for _, tk := range []Task{a, b, c} {
		if _, err := e.s.LinkGoalTask(g.ID, tk.ID, "local"); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := e.s.LinkGoalTask(other.ID, d.ID, "local"); err != nil {
		t.Fatal(err)
	}
	at := time.Now().UTC()
	handoff := func(run string, task Task, outcome, review string, n int) {
		t.Helper()
		e.run(t, run, task.ID, "m", nil, nil, false)
		if err := e.s.UpsertRunHandoff(RunHandoff{RunID: run, TaskID: task.ID, Outcome: outcome, Summary: "s", ResidualRisk: "none", Ownership: "lead", SubmittedAt: at.Add(time.Duration(n) * time.Minute)}); err != nil {
			t.Fatal(err)
		}
		if review != "" {
			if err := e.s.SetRunHandoffReview(run, review, "r", at); err != nil {
				t.Fatal(err)
			}
		}
	}
	// a: accepted first. b: rejected, then accepted. c: only an unreviewed
	// delivery. d: another goal's accepted delivery.
	handoff("a1", a, HandoffDelivered, HandoffReviewAccepted, 1)
	handoff("b1", b, HandoffDelivered, HandoffReviewRejected, 2)
	handoff("b2", b, HandoffDelivered, HandoffReviewAccepted, 3)
	handoff("c1", c, HandoffDelivered, "", 4)
	handoff("d1", d, HandoffDelivered, HandoffReviewAccepted, 5)

	reply := goal.NewDraft{Channel: goal.DraftIssueReply, Target: "acme/site#4", Subject: "Login", Body: "Try the reset link."}
	for _, option := range []string{"approve", "approve", "reject"} {
		out, err := e.s.SubmitGoalDraft(g.ID, reply, "", "support")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := e.s.AnswerGoalDecision(out.Decision.ID, option, "local"); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := e.s.SubmitGoalDraft(g.ID, reply, "", "support"); err != nil { // still waiting
		t.Fatal(err)
	}

	ev, err = e.s.GoalEvidence(g.ID)
	if err != nil {
		t.Fatal(err)
	}
	if ev.ReviewedTasks != 2 || ev.FirstPassTasks != 1 || ev.FirstPassPct == nil || *ev.FirstPassPct != 50 {
		t.Fatalf("first pass = %+v", ev)
	}
	if ev.DraftsApproved != 2 || ev.DraftsRejected != 1 || ev.RevertsMeasured {
		t.Fatalf("drafts = %+v", ev)
	}
}
