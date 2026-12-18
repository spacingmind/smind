package wsapi

// handoff.go -- the wsapi half of the structured handoff (ADR-0027 R6,
// #1068): handoff.submit (a run reports its own outcome, candidate and
// verification; the daemon checks the candidate against the task
// worktree's git before storing anything) and handoff.review (the Lead's
// accepted/rejected record, a report on the work with NO permission
// effect -- it must never resolve a permission request, and the tool names
// match none of approve/deny/respond, ADR-0017 #1).

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/spacingmind/smind/internal/gitstate"
	"github.com/spacingmind/smind/internal/profiles"
	"github.com/spacingmind/smind/internal/runs"
	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/workspace"
)

// handoffOutcomeTexts caps the free-text fields of a handoff (#1068): a
// summary or a signal field is evidence for a human, not a place to paste
// a transcript.
const handoffOutcomeTextBytes = 4000

// commitSHA is the only revision checkHandoffCandidate will pass to git.
// A candidate is a full SHA, so a value that starts with "-" never becomes
// a git option.
var commitSHA = regexp.MustCompile(`^[0-9a-fA-F]{40}$`)

// handleHandoffSubmit stores a run's structured handoff (#1068). A
// run-scoped caller submits its OWN run (the only one it may speak for);
// an unscoped (human/CLI) caller may submit for any run.
func handleHandoffSubmit(wm *workspace.Manager, reg *runs.Registry, gate *builderGate) handlerFunc {
	return func(ctx context.Context, rc *requestContext, raw json.RawMessage) (any, error) {
		var p struct {
			RunID string `json:"runId"`
			// Outcome: delivered | reopen_request | dependency_request | blocked.
			Outcome string `json:"outcome"`
			Summary string `json:"summary"`
			// Candidate: the head commit, the base it is read against, and
			// the paths it changes. Required for delivered; validated
			// against the task worktree's git whenever a commit is named.
			Candidate struct {
				Commit       string   `json:"commit"`
				Base         string   `json:"base"`
				ChangedPaths []string `json:"changedPaths"`
			} `json:"candidate"`
			// Verification keeps verified/untested/failed/unknown separate.
			Verification struct {
				Verified []string `json:"verified"`
				Untested []string `json:"untested"`
				Failed   []string `json:"failed"`
				Unknown  []string `json:"unknown"`
			} `json:"verification"`
			ResidualRisk string `json:"residualRisk"`
			Ownership    string `json:"ownership"`
			// The three signal outcomes carry their decision material.
			Evidence       string `json:"evidence"`
			Consequence    string `json:"consequence"`
			DecisionNeeded string `json:"decisionNeeded"`
			// OpenQuestions (#1281): what a blocked peer asks its lead. The
			// snake_case spelling is the one the peer's fenced json block uses.
			OpenQuestions      []string `json:"openQuestions"`
			OpenQuestionsSnake []string `json:"open_questions"`
		}
		if err := json.Unmarshal(raw, &p); err != nil {
			return nil, fmt.Errorf("handoff.submit: invalid params: %w", err)
		}
		if rc != nil && rc.runScoped {
			if p.RunID != "" && p.RunID != rc.ident.runID {
				return nil, fmt.Errorf("handoff.submit: a run-scoped caller submits its own run only")
			}
			p.RunID = rc.ident.runID
		}
		if p.RunID == "" {
			return nil, fmt.Errorf("handoff.submit: runId is required")
		}
		st, err := reg.State(p.RunID)
		if err != nil {
			return nil, fmt.Errorf("handoff.submit: %w", err)
		}

		switch p.Outcome {
		case store.HandoffDelivered, store.HandoffReopenRequest, store.HandoffDependencyRequest, store.HandoffBlocked:
		default:
			return nil, fmt.Errorf("handoff.submit: outcome must be delivered, reopen_request, dependency_request or blocked, got %q", p.Outcome)
		}
		if err := handoffText("summary", p.Summary, true); err != nil {
			return nil, fmt.Errorf("handoff.submit: %w", err)
		}
		if err := handoffText("residualRisk", p.ResidualRisk, true); err != nil {
			return nil, fmt.Errorf("handoff.submit: %w", err)
		}
		if err := handoffText("ownership", p.Ownership, true); err != nil {
			return nil, fmt.Errorf("handoff.submit: %w", err)
		}
		signal := p.Outcome != store.HandoffDelivered
		if signal {
			for _, f := range []struct{ name, text string }{
				{"evidence", p.Evidence}, {"consequence", p.Consequence}, {"decisionNeeded", p.DecisionNeeded},
			} {
				if err := handoffText(f.name, f.text, true); err != nil {
					return nil, fmt.Errorf("handoff.submit: outcome %q requires %w", p.Outcome, err)
				}
			}
		}
		questions, err := checkOpenQuestions(p.Outcome, append(p.OpenQuestions, p.OpenQuestionsSnake...))
		if err != nil {
			return nil, fmt.Errorf("handoff.submit: %w", err)
		}
		h := store.RunHandoff{
			RunID: p.RunID, TaskID: st.TaskID, Outcome: p.Outcome, Summary: p.Summary,
			Candidate:    store.HandoffCandidate{Commit: p.Candidate.Commit, Base: p.Candidate.Base, ChangedPaths: p.Candidate.ChangedPaths},
			Verify:       store.HandoffVerification(p.Verification),
			ResidualRisk: p.ResidualRisk, Ownership: p.Ownership,
			Evidence: p.Evidence, Consequence: p.Consequence, DecisionNeeded: p.DecisionNeeded,
			OpenQuestions: questions,
		}

		if p.Outcome == store.HandoffDelivered && p.Candidate.Commit == "" {
			return nil, fmt.Errorf("handoff.submit: outcome delivered requires candidate.commit")
		}
		if p.Outcome == store.HandoffDelivered {
			v := store.HandoffVerification(p.Verification)
			if len(v.Verified)+len(v.Untested)+len(v.Failed)+len(v.Unknown) == 0 {
				return nil, fmt.Errorf("handoff.submit: outcome delivered requires verification: keep what you verified, what you did not test, what failed and what is unknown separate")
			}
		}
		if p.Candidate.Commit != "" {
			if err := checkHandoffCandidate(wm, st.TaskID, h.Candidate); err != nil {
				return nil, fmt.Errorf("handoff.submit: %w", err)
			}
		}

		// #1431: the builder gate judges the candidate before it is stored.
		// A FAIL refuses the handoff; PASS and INCONCLUSIVE are attached.
		var gateRes *gateSummary
		if p.Outcome == store.HandoffDelivered && gate != nil {
			g, err := gate.check(ctx, st.TaskID, p.Candidate.Commit)
			if err != nil {
				return nil, fmt.Errorf("handoff.submit: %w", err)
			}
			if g != nil {
				attachGate(&h.Verify, *g)
				sum := summarizeGate(*g)
				gateRes = &sum
			}
		}

		h.SubmittedAt = time.Now().UTC()
		if err := reg.SubmitHandoff(h); err != nil {
			return nil, fmt.Errorf("handoff.submit: %w", err)
		}
		return handoffSubmitResult{RunID: p.RunID, Outcome: p.Outcome, Stored: true, Gate: gateRes}, nil
	}
}

// handoffSubmitResult is handoff.submit's result.
type handoffSubmitResult struct {
	RunID   string `json:"runId"`
	Outcome string `json:"outcome"`
	Stored  bool   `json:"stored"`
	// Gate is the builder gate result (#1431); nil when none is configured.
	Gate *gateSummary `json:"gate,omitempty"`
}

// Open-question limits (#1281): a question is a line for the lead, not a report.
const (
	maxOpenQuestions     = 10
	openQuestionMaxBytes = 500
)

// checkOpenQuestions validates a blocked peer's open questions: only the blocked
// outcome carries them, each is non-empty text within the cap, at most maxOpenQuestions.
func checkOpenQuestions(outcome string, qs []string) ([]string, error) {
	if len(qs) == 0 {
		return nil, nil
	}
	if outcome != store.HandoffBlocked {
		return nil, fmt.Errorf("openQuestions belong to outcome %q, got %q", store.HandoffBlocked, outcome)
	}
	if len(qs) > maxOpenQuestions {
		return nil, fmt.Errorf("openQuestions has %d entries, over the %d cap", len(qs), maxOpenQuestions)
	}
	out := make([]string, 0, len(qs))
	for i, q := range qs {
		q = strings.TrimSpace(q)
		if q == "" {
			return nil, fmt.Errorf("openQuestions[%d] is empty", i)
		}
		if len(q) > openQuestionMaxBytes {
			return nil, fmt.Errorf("openQuestions[%d] is %d bytes, over the %d byte cap", i, len(q), openQuestionMaxBytes)
		}
		out = append(out, q)
	}
	return out, nil
}

// handoffText validates one free-text field: required per the caller's ask,
// and capped so a handoff stays a report rather than a transcript.
func handoffText(name, text string, required bool) error {
	if strings.TrimSpace(text) == "" {
		if required {
			return fmt.Errorf("%s is required", name)
		}
		return nil
	}
	if len(text) > handoffOutcomeTextBytes {
		return fmt.Errorf("%s is %d bytes, over the %d byte cap", name, len(text), handoffOutcomeTextBytes)
	}
	return nil
}

// checkHandoffCandidate validates a handoff's candidate against the task
// worktree's git (#1068): the commit must exist there, and changedPaths
// must equal `git diff --name-only base..commit` as a set. Both refusals
// are model-readable so the submitting agent can fix its candidate.
func checkHandoffCandidate(wm *workspace.Manager, taskID int64, cand store.HandoffCandidate) error {
	task, err := wm.GetTask(taskID)
	if err != nil {
		return fmt.Errorf("task %d: %w", taskID, err)
	}
	if task.WorktreePath == nil || *task.WorktreePath == "" {
		return fmt.Errorf("task %d has no worktree to check the candidate against", taskID)
	}
	dir := *task.WorktreePath
	if !commitSHA.MatchString(cand.Commit) {
		return fmt.Errorf("candidate commit %q must be a 40-character SHA", cand.Commit)
	}
	if cand.Base != "" && !commitSHA.MatchString(cand.Base) {
		return fmt.Errorf("candidate base %q must be a 40-character SHA", cand.Base)
	}
	if cand.Base == "" && len(cand.ChangedPaths) > 0 {
		return fmt.Errorf("changedPaths require candidate.base, a 40-character SHA")
	}
	_, err = gitstate.DefaultRunner(context.Background(), dir, "cat-file", "-e", cand.Commit+"^{commit}")
	if err != nil {
		return fmt.Errorf("candidate commit %s does not exist in task %d's worktree: %v", cand.Commit, taskID, err)
	}
	if cand.Base == "" {
		return nil // no paths were claimed, so there is no diff to match
	}
	if _, err := gitstate.DefaultRunner(context.Background(), dir, "cat-file", "-e", cand.Base+"^{commit}"); err != nil {
		return fmt.Errorf("candidate base %s does not exist in task %d's worktree", cand.Base, taskID)
	}
	diff, err := gitstate.DefaultRunner(context.Background(), dir, "diff", "--name-only", cand.Base, cand.Commit)
	if err != nil {
		return fmt.Errorf("cannot diff %s..%s in task %d's worktree: %s", cand.Base, cand.Commit, taskID, strings.TrimSpace(diff))
	}
	changed := map[string]bool{}
	for _, line := range strings.Split(strings.TrimSpace(diff), "\n") {
		if line != "" {
			changed[line] = true
		}
	}
	claimed := map[string]bool{}
	for _, p := range cand.ChangedPaths {
		claimed[p] = true
	}
	var missing, extra []string
	for p := range claimed {
		if !changed[p] {
			missing = append(missing, p)
		}
	}
	for p := range changed {
		if !claimed[p] {
			extra = append(extra, p)
		}
	}
	if len(missing) > 0 || len(extra) > 0 {
		sort.Strings(missing)
		sort.Strings(extra)
		return fmt.Errorf("changedPaths do not match git diff %s..%s: not changed %v; missing from the list %v", cand.Base, cand.Commit, missing, extra)
	}
	return nil
}

// handleHandoffReview records the Lead's accepted/rejected plus its reason
// on a run's handoff row (#1068). It reviews work; it has no permission
// effect. A run-scoped reviewer must target a strict descendant of its own
// task (a Lead reviews its children); a human reviews anything. A human's
// review is also kept as a review label (#1284), the eval harness's dataset.
func handleHandoffReview(reg *runs.Registry, admit *seatAdmission, db *store.Store) handlerFunc {
	return func(ctx context.Context, rc *requestContext, raw json.RawMessage) (any, error) {
		var p struct {
			RunID    string `json:"runId"`
			Decision string `json:"decision"`
			Reason   string `json:"reason"`
		}
		if err := json.Unmarshal(raw, &p); err != nil {
			return nil, fmt.Errorf("handoff.review: invalid params: %w", err)
		}
		if p.RunID == "" {
			return nil, fmt.Errorf("handoff.review: runId is required")
		}
		switch p.Decision {
		case store.HandoffReviewAccepted, store.HandoffReviewRejected:
		default:
			return nil, fmt.Errorf("handoff.review: decision must be accepted or rejected, got %q", p.Decision)
		}
		if strings.TrimSpace(p.Reason) == "" {
			return nil, fmt.Errorf("handoff.review: reason is required")
		}
		if len(p.Reason) > handoffOutcomeTextBytes {
			return nil, fmt.Errorf("handoff.review: reason is %d bytes, over the %d byte cap", len(p.Reason), handoffOutcomeTextBytes)
		}
		st, err := reg.State(p.RunID)
		if err != nil {
			return nil, fmt.Errorf("handoff.review: %w", err)
		}
		if rc != nil && rc.runScoped && (admit == nil || !admit.isInSubtree(rc.ident.taskID, st.TaskID)) {
			return nil, fmt.Errorf("handoff.review: task %d is not one of your child tasks", st.TaskID)
		}
		if err := reg.ReviewHandoff(p.RunID, p.Decision, p.Reason, time.Now().UTC()); err != nil {
			return nil, fmt.Errorf("handoff.review: %w", err)
		}
		if rc != nil && !rc.runScoped && db != nil {
			judged := ""
			if h, err := db.GetRunHandoff(p.RunID); err == nil {
				judged = h.Outcome
			}
			if _, err := db.RecordReviewLabel(store.ReviewLabel{Kind: store.ReviewLabelKindHandoff, Subject: p.RunID,
				TaskID: st.TaskID, Judged: judged, Label: p.Decision, Reason: p.Reason}, time.Now()); err != nil {
				return nil, fmt.Errorf("handoff.review: the review is stored but its label is not: %w", err)
			}
		}
		return handoffReviewResult{RunID: p.RunID, Decision: p.Decision, Reason: p.Reason}, nil
	}
}

// handoffReviewResult is handoff.review's result.
type handoffReviewResult struct {
	RunID    string `json:"runId"`
	Decision string `json:"decision"`
	Reason   string `json:"reason"`
}

// validateWriteScope checks a run's declared write scope (#1068, R8):
// relative slash paths with no ".." segment, no glob characters and no
// empties. Advisory data, but still daemon-stored, so it is kept boring.
func validateWriteScope(paths []string) error {
	for _, p := range paths {
		if p == "" {
			return fmt.Errorf("writeScope contains an empty path")
		}
		q := strings.ReplaceAll(p, "\\", "/")
		if strings.HasPrefix(q, "/") || strings.Contains(q, "..") || strings.ContainsAny(q, "*?[]{}") {
			return fmt.Errorf("writeScope %q must be a relative path without .. or glob characters", p)
		}
	}
	return nil
}

// callerSeatLimits resolves a run-scoped caller's per-profile subtree cap
// (#1068, ADR-0027 R5): the profile the caller's run was launched with, and
// its maxConcurrentRuns. ok is false for no profile, a missing profile, or
// no cap set -- all of which add no check.
func callerSeatLimits(reg *runs.Registry, profs *profiles.Registry, rc *requestContext) (int, bool) {
	if reg == nil || profs == nil || rc == nil {
		return 0, false
	}
	st, err := reg.State(rc.ident.runID)
	if err != nil || st.ProfileID == 0 {
		return 0, false
	}
	p, err := profs.Get(st.ProfileID)
	if err != nil {
		return 0, false
	}
	if p.MaxConcurrentRuns == nil || *p.MaxConcurrentRuns < 1 {
		return 0, false
	}
	return int(*p.MaxConcurrentRuns), true
}

// handleHandoffShow reads the task's current stored note for the human CLI.
func handleHandoffShow(db *store.Store) handlerFunc {
	return func(_ context.Context, rc *requestContext, raw json.RawMessage) (any, error) {
		if err := refuseAgent("handoff.show", rc); err != nil {
			return nil, err
		}
		var p struct {
			TaskID int64 `json:"taskId"`
		}
		if err := json.Unmarshal(raw, &p); err != nil {
			return nil, fmt.Errorf("handoff.show: %w", err)
		}
		if _, err := db.GetTask(p.TaskID); err != nil {
			return nil, err
		}
		h, err := db.CurrentTaskHandoff(p.TaskID)
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return h, err
	}
}
