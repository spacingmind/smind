package store

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"time"
)

// RunHandoff is one run's structured handoff (ADR-0027 R6, #1068): the
// reporting tool every contract run may call near its end, validated by the
// daemon (the candidate must exist in the task worktree's git) and stored
// one row per run. A second submit for the same run replaces the row and
// clears any earlier review. ReviewOutcome is "" until a Lead records
// handoff_review ("accepted" | "rejected"), which is a report on the work
// with no permission effect.
type RunHandoff struct {
	RunID     string
	TaskID    int64
	Outcome   string // delivered | reopen_request | dependency_request | blocked
	Summary   string
	Candidate HandoffCandidate
	Verify    HandoffVerification
	// ResidualRisk and Ownership are required free text (say "none" when
	// there is no residual risk); Evidence/Consequence/DecisionNeeded are
	// required for the three signal outcomes and "" for delivered.
	ResidualRisk   string
	Ownership      string
	Evidence       string
	Consequence    string
	DecisionNeeded string
	// OpenQuestions (#1281) are what a blocked peer asks its lead; stored as JSON.
	OpenQuestions []string
	SubmittedAt   time.Time
	// Review: the Lead's record (handoff_review), never a permission.
	ReviewOutcome string // "" | accepted | rejected
	ReviewReason  string
	ReviewedAt    *time.Time
}

// HandoffCandidate is the handoff's candidate commits: the head commit, the
// base it is to be read against, and the paths it changes (checked against
// git diff --name-only base..commit as a set).
type HandoffCandidate struct {
	Commit       string   `json:"commit"`
	Base         string   `json:"base"`
	ChangedPaths []string `json:"changedPaths,omitempty"`
}

// HandoffVerification separates what was actually verified from what was
// not (the Peer handoff's "keep verified, untested, failed and unknown
// separate"): command/result strings for the first two, plain strings for
// the rest.
type HandoffVerification struct {
	Verified []string `json:"verified,omitempty"`
	Untested []string `json:"untested,omitempty"`
	Failed   []string `json:"failed,omitempty"`
	Unknown  []string `json:"unknown,omitempty"`
}

// Handoff outcomes (RunHandoff.Outcome).
const (
	HandoffDelivered         = "delivered"
	HandoffReopenRequest     = "reopen_request"
	HandoffDependencyRequest = "dependency_request"
	HandoffBlocked           = "blocked"
)

// Handoff review decisions (RunHandoff.ReviewOutcome).
const (
	HandoffReviewAccepted = "accepted"
	HandoffReviewRejected = "rejected"
)

// UpsertRunHandoff stores h (one row per run: a second submit replaces the
// row and clears the review). Candidate and verification are JSON columns.
func (s *Store) UpsertRunHandoff(h RunHandoff) error {
	cand, err := json.Marshal(h.Candidate)
	if err != nil {
		return fmt.Errorf("encode handoff candidate: %w", err)
	}
	verify, err := json.Marshal(h.Verify)
	if err != nil {
		return fmt.Errorf("encode handoff verification: %w", err)
	}
	questions, err := encodeOpenQuestions(h.OpenQuestions)
	if err != nil {
		return err
	}
	_, err = s.db.Exec(
		`INSERT INTO run_handoffs (run_id, task_id, outcome, summary, candidate, verification, residual_risk, ownership, evidence, consequence, decision_needed, open_questions, submitted_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		 ON CONFLICT(run_id) DO UPDATE SET
		   outcome = excluded.outcome, summary = excluded.summary, candidate = excluded.candidate,
		   verification = excluded.verification, residual_risk = excluded.residual_risk, ownership = excluded.ownership,
		   evidence = excluded.evidence, consequence = excluded.consequence, decision_needed = excluded.decision_needed, open_questions = excluded.open_questions,
		   submitted_at = excluded.submitted_at, review_outcome = '', review_reason = '', reviewed_at = NULL`,
		h.RunID, h.TaskID, h.Outcome, h.Summary, string(cand), string(verify),
		h.ResidualRisk, h.Ownership, h.Evidence, h.Consequence, h.DecisionNeeded, questions, h.SubmittedAt,
	)
	if err != nil {
		return fmt.Errorf("upsert run handoff %s: %w", h.RunID, err)
	}
	return nil
}

// SetRunHandoffReview records a Lead's accept/reject plus its reason on the
// run's handoff row. Refused when no handoff was ever submitted.
func (s *Store) SetRunHandoffReview(runID, outcome, reason string, at time.Time) error {
	res, err := s.db.Exec(
		`UPDATE run_handoffs SET review_outcome = ?, review_reason = ?, reviewed_at = ? WHERE run_id = ?`,
		outcome, reason, at, runID,
	)
	if err != nil {
		return fmt.Errorf("review run handoff %s: %w", runID, err)
	}
	if n, err := res.RowsAffected(); err == nil && n == 0 {
		return fmt.Errorf("review run handoff %s: no handoff was submitted for that run", runID)
	}
	return nil
}

// GetRunHandoff returns the run's handoff row, or sql.ErrNoRows.
func (s *Store) GetRunHandoff(runID string) (RunHandoff, error) {
	return scanRunHandoff(s.db.QueryRow(
		`SELECT run_id, task_id, outcome, summary, candidate, verification, residual_risk, ownership, evidence, consequence, decision_needed, open_questions, submitted_at, review_outcome, review_reason, reviewed_at
		 FROM run_handoffs WHERE run_id = ?`, runID,
	))
}

// RunHandoffExists reports whether the run has a handoff row (the
// disposition's "reported" fact).
func (s *Store) RunHandoffExists(runID string) (bool, error) {
	var one int
	err := s.db.QueryRow(`SELECT 1 FROM run_handoffs WHERE run_id = ?`, runID).Scan(&one)
	if err == sql.ErrNoRows {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("read run handoff %s: %w", runID, err)
	}
	return true, nil
}

func scanRunHandoff(row rowScanner) (RunHandoff, error) {
	var h RunHandoff
	var cand, verify, questions string
	var reviewedAt sql.NullTime
	if err := row.Scan(&h.RunID, &h.TaskID, &h.Outcome, &h.Summary, &cand, &verify,
		&h.ResidualRisk, &h.Ownership, &h.Evidence, &h.Consequence, &h.DecisionNeeded, &questions,
		&h.SubmittedAt, &h.ReviewOutcome, &h.ReviewReason, &reviewedAt); err != nil {
		return RunHandoff{}, err
	}
	if cand != "" {
		if err := json.Unmarshal([]byte(cand), &h.Candidate); err != nil {
			return RunHandoff{}, fmt.Errorf("decode handoff candidate for %s: %w", h.RunID, err)
		}
	}
	if verify != "" {
		if err := json.Unmarshal([]byte(verify), &h.Verify); err != nil {
			return RunHandoff{}, fmt.Errorf("decode handoff verification for %s: %w", h.RunID, err)
		}
	}
	oq, err := decodeOpenQuestions(h.RunID, questions)
	if err != nil {
		return RunHandoff{}, err
	}
	h.OpenQuestions = oq
	h.ReviewedAt = nullToTimePtr(reviewedAt)
	return h, nil
}

func encodeOpenQuestions(q []string) (string, error) {
	if len(q) == 0 {
		return "", nil
	}
	b, err := json.Marshal(q)
	if err != nil {
		return "", fmt.Errorf("encode handoff open questions: %w", err)
	}
	return string(b), nil
}

func decodeOpenQuestions(runID, text string) ([]string, error) {
	if text == "" {
		return nil, nil
	}
	var q []string
	if err := json.Unmarshal([]byte(text), &q); err != nil {
		return nil, fmt.Errorf("decode handoff open questions for %s: %w", runID, err)
	}
	return q, nil
}

// RunHandoffWithChat pairs a stored handoff with the chat id of its run (when
// the run row still exists), used to derive task handoff relations (#1175).
type RunHandoffWithChat struct {
	RunHandoff
	ChatID *int64
}

// ListRunHandoffsByWorkspace returns every run_handoffs row for tasks in
// workspaceID, newest submitted first, joined with runs.chat_id.
func (s *Store) ListRunHandoffsByWorkspace(workspaceID int64) ([]RunHandoffWithChat, error) {
	rows, err := s.db.Query(
		`SELECT h.run_id, h.task_id, h.outcome, h.summary, h.candidate, h.verification,
		        h.residual_risk, h.ownership, h.evidence, h.consequence, h.decision_needed, h.open_questions,
		        h.submitted_at, h.review_outcome, h.review_reason, h.reviewed_at, r.chat_id
		 FROM run_handoffs h
		 JOIN tasks t ON t.id = h.task_id
		 LEFT JOIN runs r ON r.id = h.run_id
		 WHERE t.workspace_id = ?
		 ORDER BY h.submitted_at DESC, h.run_id DESC`, workspaceID,
	)
	if err != nil {
		return nil, fmt.Errorf("list run handoffs for workspace %d: %w", workspaceID, err)
	}
	defer rows.Close()
	var out []RunHandoffWithChat
	for rows.Next() {
		var item RunHandoffWithChat
		var cand, verify, questions string
		var reviewedAt sql.NullTime
		var chatID sql.NullInt64
		if err := rows.Scan(&item.RunID, &item.TaskID, &item.Outcome, &item.Summary, &cand, &verify,
			&item.ResidualRisk, &item.Ownership, &item.Evidence, &item.Consequence, &item.DecisionNeeded, &questions,
			&item.SubmittedAt, &item.ReviewOutcome, &item.ReviewReason, &reviewedAt, &chatID); err != nil {
			return nil, fmt.Errorf("scan run handoff for workspace %d: %w", workspaceID, err)
		}
		if cand != "" {
			if err := json.Unmarshal([]byte(cand), &item.Candidate); err != nil {
				return nil, fmt.Errorf("decode handoff candidate for %s: %w", item.RunID, err)
			}
		}
		if verify != "" {
			if err := json.Unmarshal([]byte(verify), &item.Verify); err != nil {
				return nil, fmt.Errorf("decode handoff verification for %s: %w", item.RunID, err)
			}
		}
		oq, err := decodeOpenQuestions(item.RunID, questions)
		if err != nil {
			return nil, err
		}
		item.OpenQuestions = oq
		item.ReviewedAt = nullToTimePtr(reviewedAt)
		if chatID.Valid {
			v := chatID.Int64
			item.ChatID = &v
		}
		out = append(out, item)
	}
	return out, rows.Err()
}
