package wsapi

import (
	"encoding/json"
	"strconv"
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/steward"
	"github.com/spacingmind/smind/internal/store"
)

// TestReviewLabels_ExportedForEval pins #1284's dataset: the Human's
// agree/disagree with a finished steward verdict is stored as a label
// (shown on the review, never changing it), a disagree needs a reason, an
// agent can neither label nor read the labels, and review.labels.export
// returns the Human's handoff and steward labels for the eval harness,
// filtered by kind on request.
func TestReviewLabels_ExportedForEval(t *testing.T) {
	t.Parallel()
	e := newStewardHostEnv(t, "success")
	e.setInputs(greenInputs("success"))
	e.bindSteward(t)
	r := e.reviewViaRPC(t, &requestContext{local: true})
	row := e.waitSeatStarted(t, r.ReviewID)
	if _, err := budgetCall(t, e.api, seatRC(row), "steward.verdict.submit", map[string]any{"reviewId": r.ReviewID, "token": e.seatToken(t, row.StewardTaskID), "submission": acceptedVerdict(t, e, r.ReviewID)}); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = e.api.Runs.Stop(row.RunID) }()

	human := &requestContext{local: true}
	agent := &requestContext{runScoped: true, ident: runIdentity{runID: e.runID, taskID: e.seatTask.ID}}

	// An agent can neither label a verdict nor read the labels.
	_, err := budgetCall(t, e.api, agent, "steward.label", map[string]any{"reviewId": r.ReviewID, "label": "agree"})
	wantErrCode(t, err, codeForbidden)
	_, err = budgetCall(t, e.api, agent, "review.labels.export", map[string]any{})
	wantErrCode(t, err, codeForbidden)

	// The vocabulary is closed and a disagree needs a reason.
	_, err = budgetCall(t, e.api, human, "steward.label", map[string]any{"reviewId": r.ReviewID, "label": "approve"})
	wantErrCode(t, err, codeInvalid)
	_, err = budgetCall(t, e.api, human, "steward.label", map[string]any{"reviewId": r.ReviewID, "label": "disagree", "reason": "  "})
	wantErrCode(t, err, codeInvalid)

	res, err := budgetCall(t, e.api, human, "steward.label", map[string]any{"reviewId": r.ReviewID, "label": "disagree", "reason": "the retry loop has no backoff"})
	if err != nil {
		t.Fatal(err)
	}
	var v steward.View
	if err := json.Unmarshal(res, &v); err != nil {
		t.Fatal(err)
	}
	if v.HumanLabel == nil || v.HumanLabel.Label != "disagree" || v.HumanLabel.Reason != "the retry loop has no backoff" {
		t.Fatalf("view label = %+v, want the disagree", v.HumanLabel)
	}
	// A label is not a verdict: the review is unchanged.
	if after := e.row(t, r.ReviewID); after.Verdict != steward.VerdictAccepted || after.FinishedAt == nil {
		t.Fatalf("labelled review row = %+v, want the seat's ACCEPTED untouched", after)
	}

	// A Human handoff review is the other kind of label.
	if _, err := e.db.RecordReviewLabel(store.ReviewLabel{Kind: store.ReviewLabelKindHandoff, Subject: "run-x", TaskID: e.seatTask.ID,
		Judged: store.HandoffDelivered, Label: store.HandoffReviewRejected, Reason: "the named test was never run"}, time.Now()); err != nil {
		t.Fatal(err)
	}

	export := func(kind string) []store.ReviewLabel {
		t.Helper()
		res, err := budgetCall(t, e.api, human, "review.labels.export", map[string]any{"kind": kind})
		if err != nil {
			t.Fatal(err)
		}
		var out reviewLabelsResult
		if err := json.Unmarshal(res, &out); err != nil {
			t.Fatal(err)
		}
		return out.Labels
	}
	all := export("")
	if len(all) != 2 {
		t.Fatalf("export = %+v, want the steward and the handoff label", all)
	}
	only := export(store.ReviewLabelKindSteward)
	if len(only) != 1 || only[0].Subject != strconv.FormatInt(r.ReviewID, 10) || only[0].Judged != steward.VerdictAccepted ||
		only[0].Label != store.ReviewLabelDisagree || only[0].TaskID != row.TaskID {
		t.Fatalf("steward export = %+v", only)
	}
	_, err = budgetCall(t, e.api, human, "review.labels.export", map[string]any{"kind": "chat"})
	wantErrCode(t, err, codeInvalid)
}
