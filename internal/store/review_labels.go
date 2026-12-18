package store

import (
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// Review labels (#1284): the Human's judgement of an agent's call, kept as a
// labelled dataset the eval harness (#1153) can read. A handoff label is the
// Human's accepted/rejected of a run's handoff; a steward label is the
// Human's agree/disagree with a finished steward verdict. Only the Human
// writes labels (the wsapi handlers refuse agents), and a label has no
// permission effect: it changes nothing about the run, task or review.

const (
	ReviewLabelKindHandoff = "handoff"
	ReviewLabelKindSteward = "steward"

	ReviewLabelAgree    = "agree"
	ReviewLabelDisagree = "disagree"
)

// reviewLabelReasonMax bounds a stored reason (bytes).
const reviewLabelReasonMax = 4000

// ReviewLabel is one stored label.
type ReviewLabel struct {
	ID        int64     `json:"id"`
	Kind      string    `json:"kind"`
	Subject   string    `json:"subject"`
	TaskID    int64     `json:"taskId"`
	Judged    string    `json:"judged,omitempty"`
	Label     string    `json:"label"`
	Reason    string    `json:"reason,omitempty"`
	CreatedAt time.Time `json:"createdAt"`
}

// validReviewLabel reports whether label belongs to kind's vocabulary.
func validReviewLabel(kind, label string) bool {
	switch kind {
	case ReviewLabelKindHandoff:
		return label == HandoffReviewAccepted || label == HandoffReviewRejected
	case ReviewLabelKindSteward:
		return label == ReviewLabelAgree || label == ReviewLabelDisagree
	}
	return false
}

const reviewLabelColumns = `id, kind, subject, task_id, judged, label, reason, created_at`

func scanReviewLabel(r rowScanner) (ReviewLabel, error) {
	var l ReviewLabel
	if err := r.Scan(&l.ID, &l.Kind, &l.Subject, &l.TaskID, &l.Judged, &l.Label, &l.Reason, &l.CreatedAt); err != nil {
		return ReviewLabel{}, err
	}
	return l, nil
}

// RecordReviewLabel stores l, replacing an earlier label for the same
// (kind, subject), and returns the stored row.
func (s *Store) RecordReviewLabel(l ReviewLabel, now time.Time) (ReviewLabel, error) {
	if l.Subject == "" {
		return ReviewLabel{}, fmt.Errorf("review label: subject is required")
	}
	if !validReviewLabel(l.Kind, l.Label) {
		return ReviewLabel{}, fmt.Errorf("review label: %q is not a %s label", l.Label, l.Kind)
	}
	if len(l.Reason) > reviewLabelReasonMax {
		return ReviewLabel{}, fmt.Errorf("review label: reason is %d bytes, over the %d byte cap", len(l.Reason), reviewLabelReasonMax)
	}
	_, err := s.db.Exec(`INSERT INTO review_labels (kind, subject, task_id, judged, label, reason, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (kind, subject) DO UPDATE SET task_id = excluded.task_id, judged = excluded.judged,
			label = excluded.label, reason = excluded.reason, created_at = excluded.created_at`,
		l.Kind, l.Subject, l.TaskID, l.Judged, l.Label, l.Reason, now.UTC())
	if err != nil {
		return ReviewLabel{}, fmt.Errorf("record review label %s/%s: %w", l.Kind, l.Subject, err)
	}
	return s.GetReviewLabel(l.Kind, l.Subject)
}

// GetReviewLabel returns the label for (kind, subject), or sql.ErrNoRows.
func (s *Store) GetReviewLabel(kind, subject string) (ReviewLabel, error) {
	l, err := scanReviewLabel(s.db.QueryRow(`SELECT `+reviewLabelColumns+` FROM review_labels WHERE kind = ? AND subject = ?`, kind, subject))
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return ReviewLabel{}, fmt.Errorf("read review label %s/%s: %w", kind, subject, err)
	}
	return l, err
}

// ListReviewLabels returns the labels oldest first; kind "" lists every kind.
func (s *Store) ListReviewLabels(kind string) ([]ReviewLabel, error) {
	q := `SELECT ` + reviewLabelColumns + ` FROM review_labels`
	var args []any
	if kind != "" {
		q += ` WHERE kind = ?`
		args = append(args, kind)
	}
	rows, err := s.db.Query(q+` ORDER BY created_at, id`, args...)
	if err != nil {
		return nil, fmt.Errorf("list review labels: %w", err)
	}
	defer rows.Close()
	out := []ReviewLabel{}
	for rows.Next() {
		l, err := scanReviewLabel(rows)
		if err != nil {
			return nil, fmt.Errorf("scan review label: %w", err)
		}
		out = append(out, l)
	}
	return out, rows.Err()
}
