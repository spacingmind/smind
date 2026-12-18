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
	if _, err := s.RecordReviewLabel(ReviewLabel{Kind: ReviewLabelKindSteward, Subject: "9", TaskID: 4, Judged: "ACCEPTED", Label: ReviewLabelDisagree, Reason: "missed a race"}, t0.Add(2*time.Minute)); err != nil {
		t.Fatal(err)
	}

	// The vocabulary is per kind: agree is not a handoff label, accepted is
	// not a steward label, and an unknown kind takes nothing.
	for _, bad := range []ReviewLabel{
		{Kind: ReviewLabelKindHandoff, Subject: "run-2", Label: ReviewLabelAgree},
		{Kind: ReviewLabelKindSteward, Subject: "10", Label: HandoffReviewAccepted},
		{Kind: "chat", Subject: "x", Label: ReviewLabelAgree},
		{Kind: ReviewLabelKindSteward, Subject: "", Label: ReviewLabelAgree},
	} {
		if _, err := s.RecordReviewLabel(bad, t0); err == nil {
			t.Fatalf("RecordReviewLabel(%+v) = nil, want a refusal", bad)
		}
	}

	all, err := s.ListReviewLabels("")
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 2 || all[0].Kind != ReviewLabelKindHandoff || all[1].Kind != ReviewLabelKindSteward {
		t.Fatalf("ListReviewLabels(\"\") = %+v, want the handoff then the steward label", all)
	}
	steward, err := s.ListReviewLabels(ReviewLabelKindSteward)
	if err != nil {
		t.Fatal(err)
	}
	if len(steward) != 1 || steward[0].Subject != "9" || steward[0].Label != ReviewLabelDisagree {
		t.Fatalf("ListReviewLabels(steward) = %+v", steward)
	}
}
