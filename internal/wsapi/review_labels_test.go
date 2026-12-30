package wsapi

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/store"
)

// TestReviewLabels_ExportedForEval pins #1284's dataset: an agent cannot read
// the Human's labels, and review.labels.export returns the Human's handoff
// labels for the eval harness, filtered by kind on request.
func TestReviewLabels_ExportedForEval(t *testing.T) {
	t.Parallel()
	e := newIdentEnv(t, "hang")
	human := &requestContext{local: true}
	agent := &requestContext{runScoped: true, ident: runIdentity{runID: e.runID, taskID: e.seatTask.ID}}

	_, err := budgetCall(t, e.api, agent, "review.labels.export", map[string]any{})
	wantErrCode(t, err, codeForbidden)

	if _, err := e.db.RecordReviewLabel(store.ReviewLabel{Kind: store.ReviewLabelKindHandoff, Subject: "run-x", TaskID: e.seatTask.ID,
		Judged: store.HandoffDelivered, Label: store.HandoffReviewRejected, Reason: "the named test was never run"}, time.Now()); err != nil {
		t.Fatal(err)
	}
	for _, kind := range []string{"", store.ReviewLabelKindHandoff} {
		res, err := budgetCall(t, e.api, human, "review.labels.export", map[string]any{"kind": kind})
		if err != nil {
			t.Fatal(err)
		}
		var out reviewLabelsResult
		if err := json.Unmarshal(res, &out); err != nil {
			t.Fatal(err)
		}
		if len(out.Labels) != 1 || out.Labels[0].Subject != "run-x" || out.Labels[0].Label != store.HandoffReviewRejected {
			t.Fatalf("export(%q) = %+v, want the handoff label", kind, out.Labels)
		}
	}
	_, err = budgetCall(t, e.api, human, "review.labels.export", map[string]any{"kind": "chat"})
	wantErrCode(t, err, codeInvalid)
}
