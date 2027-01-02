package store

import (
	"database/sql"
	"errors"
	"testing"
	"time"
)

// TestReviewLabels_RecordReplaceAndList pins the review label store (#1284):
// a label per (kind, subject), a second label replacing the first, the
// per-kind vocabulary, and listing oldest first by kind.
func TestReviewLabels_RecordReplaceAndList(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	t0 := time.Date(2026, 12, 18, 9, 0, 0, 0, time.UTC)

	if _, err := s.GetReviewLabel(ReviewLabelKindHandoff, "run-1"); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("GetReviewLabel() before any label = %v, want sql.ErrNoRows", err)
	}
	if _, err := s.RecordReviewLabel(ReviewLabel{Kind: ReviewLabelKindHandoff, Subject: "run-1", TaskID: 3, Judged: HandoffDelivered, Label: HandoffReviewAccepted, Reason: "ok"}, t0); err != nil {
		t.Fatal(err)
	}
	got, err := s.RecordReviewLabel(ReviewLabel{Kind: ReviewLabelKindHandoff, Subject: "run-1", TaskID: 3, Judged: HandoffDelivered, Label: HandoffReviewRejected, Reason: "tests never ran"}, t0.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if got.Label != HandoffReviewRejected || got.Reason != "tests never ran" || got.TaskID != 3 || got.Judged != HandoffDelivered {
		t.Fatalf("replaced label = %+v", got)
	}
	if _, err := s.RecordReviewLabel(ReviewLabel{Kind: ReviewLabelKindHandoff, Subject: "run-0", TaskID: 4, Label: HandoffReviewAccepted}, t0.Add(2*time.Minute)); err != nil {
		t.Fatal(err)
	}

	// The vocabulary is closed, a subject is required, and an unknown kind
	// takes nothing.
	for _, bad := range []ReviewLabel{
		{Kind: ReviewLabelKindHandoff, Subject: "run-2", Label: "agree"},
		{Kind: "chat", Subject: "x", Label: HandoffReviewAccepted},
		{Kind: ReviewLabelKindHandoff, Subject: "", Label: HandoffReviewAccepted},
	} {
		if _, err := s.RecordReviewLabel(bad, t0); err == nil {
			t.Fatalf("RecordReviewLabel(%+v) = nil, want a refusal", bad)
		}
	}

	all, err := s.ListReviewLabels("")
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 2 || all[0].Subject != "run-1" || all[1].Subject != "run-0" {
		t.Fatalf("ListReviewLabels(\"\") = %+v, want both labels, oldest first", all)
	}
	if handoffs, err := s.ListReviewLabels(ReviewLabelKindHandoff); err != nil || len(handoffs) != 2 {
		t.Fatalf("ListReviewLabels(handoff) = %+v, %v, want both", handoffs, err)
	}
}
