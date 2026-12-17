package store

import (
	"errors"
	"testing"

	"github.com/spacingmind/smind/internal/goal"
)

func activeGoal(t *testing.T, s *Store, title string) goal.Goal {
	t.Helper()
	g, err := s.CreateGoal(nil, goal.Fields{Title: title, Pack: "support", Autonomy: goal.AutonomyL1})
	if err != nil {
		t.Fatal(err)
	}
	if g, _, err = s.SetGoalState(g.ID, goal.StateActive); err != nil {
		t.Fatal(err)
	}
	return g
}

// A draft waits on its own draft_approval decision, and the Human's answer
// approves or rejects that draft only.
func TestGoalDraft_WaitsOnTheHumansAnswer(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	g := activeGoal(t, s, "Answer support")
	reply := goal.NewDraft{Channel: goal.DraftIssueReply, Target: "acme/site#4", Subject: "Login fails", Body: "Try the reset link on the sign-in page."}
	a, err := s.SubmitGoalDraft(g.ID, reply, "r1", "support run r1")
	if err != nil {
		t.Fatal(err)
	}
	if a.Draft.State != goal.DraftWaiting || a.Decision.Kind != goal.DecisionDraftApproval || a.Draft.DecisionID == nil || *a.Draft.DecisionID != a.Decision.ID {
		t.Fatalf("submitted = %+v", a)
	}
	page := goal.NewDraft{Channel: goal.DraftDocsPage, Target: "docs/faq/login.md", Subject: "Logging in", Body: "# Logging in"}
	b, err := s.SubmitGoalDraft(g.ID, page, "r1", "support run r1")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.AnswerGoalDecision(a.Decision.ID, "approve", "local"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AnswerGoalDecision(b.Decision.ID, "reject", "local"); err != nil {
		t.Fatal(err)
	}
	drafts, err := s.ListGoalDrafts(g.ID, 0)
	if err != nil || len(drafts) != 2 {
		t.Fatalf("ListGoalDrafts = %+v, %v", drafts, err)
	}
	if drafts[0].ID != b.Draft.ID || drafts[0].State != goal.DraftRejected || drafts[1].State != goal.DraftApproved || drafts[1].DecidedBy != "local" || drafts[1].DecidedAt == nil {
		t.Fatalf("drafts after answers = %+v", drafts)
	}
}

func TestGoalDraft_RefusesBadDraftsAndInactiveGoals(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	g := activeGoal(t, s, "Answer support")
	if _, err := s.SubmitGoalDraft(g.ID, goal.NewDraft{Channel: "email", Target: "a@b.c", Subject: "s", Body: "b"}, "", ""); !errors.Is(err, goal.ErrInvalid) {
		t.Fatalf("an email draft: %v, want ErrInvalid", err)
	}
	draft, err := s.CreateGoal(nil, goal.Fields{Title: "Not started", Autonomy: goal.AutonomyL1})
	if err != nil {
		t.Fatal(err)
	}
	ok := goal.NewDraft{Channel: goal.DraftDiscussionReply, Target: "acme/site#9", Subject: "s", Body: "b"}
	if _, err := s.SubmitGoalDraft(draft.ID, ok, "", ""); !errors.Is(err, goal.ErrInvalid) {
		t.Fatalf("a draft goal: %v, want ErrInvalid", err)
	}
	for i := 0; i < goalDraftsMax; i++ {
		if _, err := s.SubmitGoalDraft(g.ID, ok, "", ""); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.SubmitGoalDraft(g.ID, ok, "", ""); !errors.Is(err, goal.ErrInvalid) {
		t.Fatalf("draft %d: %v, want ErrInvalid", goalDraftsMax+1, err)
	}
}
