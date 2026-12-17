package wsapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"

	"github.com/spacingmind/smind/internal/forge"
	"github.com/spacingmind/smind/internal/goal"
	"github.com/spacingmind/smind/internal/inbox"
	"github.com/spacingmind/smind/internal/mergegate"
	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/validation"
)

// The merge_ready inbox row and its enqueue action (#1405). The daemon derives
// the row from a validation that passed at the PR's current head with green CI;
// inbox.act re-reads the PR and enqueues that head into the merge queue with
// expectedHeadOid. Nothing here merges directly. The daemon's own enqueuer
// (auto_enqueue.go, #1420) enqueues the same heads when the workspace has
// auto-enqueue on; with it off the click is the Human's.

// mergeReadySource derives merge_ready rows. latest is the newest validation
// view per live task; pr is the task's cached forge snapshot. A row needs all
// of: the validation is a current pass at the branch head (View.MergeReady
// already checks that the contract is latest and the head matches), the PR is
// open and undrafted at exactly that head, and its CI rollup is green. A
// release PR, and a PR whose known base is not the workspace's known
// integration branch (base, when set), never gets a row (#1420).
func mergeReadySource(latest func() ([]validation.View, error), pr func(taskID int64) (*forge.PR, error), base func(taskID int64) string) func() []inbox.MergeReady {
	return func() []inbox.MergeReady {
		views, err := latest()
		if err != nil {
			return nil
		}
		var out []inbox.MergeReady
		for _, v := range views {
			if !v.MergeReady || v.CommitSHA == "" {
				continue
			}
			p, err := pr(v.TaskID)
			if err != nil || p == nil {
				continue
			}
			if p.State != forge.PRStateOpen || p.Draft || p.HeadSha != v.CommitSHA {
				continue
			}
			if p.Checks == nil || p.Checks.State != forge.ChecksSuccess {
				continue
			}
			if mergegate.IsReleasePR(p.HeadRef, p.Title) {
				continue
			}
			if base != nil && p.BaseRef != "" {
				if b := base(v.TaskID); b != "" && b != p.BaseRef {
					continue
				}
			}
			at := v.CreatedAt
			if v.FinishedAt != nil {
				at = *v.FinishedAt
			}
			out = append(out, inbox.MergeReady{TaskID: v.TaskID, PRNumber: p.Number, ExpectedHeadOID: v.CommitSHA, ValidationID: v.ID, At: at})
		}
		return out
	}
}

// latestValidationViews is the inbox's validation source: the newest
// validation of every live task, with its computed merge-ready label.
func latestValidationViews(db *store.Store, vals *validation.Service) func() ([]validation.View, error) {
	return func() ([]validation.View, error) {
		rows, err := db.ListLatestValidations()
		if err != nil {
			return nil, err
		}
		out := make([]validation.View, 0, len(rows))
		for _, r := range rows {
			if v, err := vals.ViewFromRow(r, true); err == nil {
				out = append(out, v)
			}
		}
		return out, nil
	}
}

type inboxActParams struct {
	Key string `json:"key"`
	// Option is the answer to a goal_decision item (#1579).
	Option string `json:"option,omitempty"`
}

// mergeInboxHandlers registers the action RPC of inbox items.
func mergeInboxHandlers(h *inboxHost, hs map[string]handlerFunc) {
	hs["inbox.act"] = func(ctx context.Context, rc *requestContext, raw json.RawMessage) (any, error) {
		const m = "inbox.act"
		if err := refuseAgent(m, rc); err != nil {
			return nil, err
		}
		var p inboxActParams
		if err := pluginParams(m, raw, &p); err != nil {
			return nil, err
		}
		return h.act(ctx, rc, p)
	}
}

// act runs an item's action. The item is re-read from the live derivation and
// the PR from the forge, so a stale item cannot enqueue a moved head or a body
// that now carries an OPEN DECISION.
func (h *inboxHost) act(ctx context.Context, rc *requestContext, p inboxActParams) (any, error) {
	const m = "inbox.act"
	if p.Key == "" {
		return nil, &rpcCodeError{code: codeInvalid, msg: m + ": key is required"}
	}
	items, err := h.svc.List(inbox.Filter{States: []string{inbox.StateNew, inbox.StateSeen, inbox.StateSnoozed}})
	if err != nil {
		return nil, fmt.Errorf("%s: %w", m, err)
	}
	var it *inbox.Item
	for i := range items {
		if items[i].Key == p.Key {
			it = &items[i]
			break
		}
	}
	if it == nil {
		return nil, &rpcCodeError{code: codeNotFound, msg: m + ": no such item"}
	}
	if it.Kind == inbox.KindGoalDecision {
		return h.answerGoalDecision(rc, it, p)
	}
	if it.Kind != inbox.KindMergeReady || it.Action == nil || it.Action.Kind != "enqueue_merge" {
		return nil, &rpcCodeError{code: codeInvalid, msg: m + ": this item has no enqueue action"}
	}
	expected := it.Action.ExpectedHeadOID
	if expected == "" {
		return nil, &rpcCodeError{code: codeInvalid, msg: m + ": the action carries no expected head"}
	}
	t, err := h.svc.DB.GetTask(it.TaskID)
	if err != nil || t.WorktreePath == nil || t.ArchivedAt != nil {
		return nil, &rpcCodeError{code: codeNotFound, msg: m + ": the task is not live"}
	}
	var prov forge.Provider
	if h.forge != nil {
		prov = h.forge()
	}
	if prov == nil {
		return nil, &rpcCodeError{code: codeUnavailable, msg: m + ": the forge is not available"}
	}
	pr, err := prov.PR(ctx, *t.WorktreePath, it.Links.PRNumber)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", m, err)
	}
	refuse := func(why string) error {
		return &rpcCodeError{code: codeConflict, msg: m + ": " + why}
	}
	switch {
	case pr.State != forge.PRStateOpen:
		return nil, refuse("the pull request is no longer open")
	case pr.Draft:
		return nil, refuse("the pull request is a draft")
	case pr.HeadSha != expected:
		return nil, refuse(fmt.Sprintf("the pull request head moved to %s; refresh the inbox", shortSHA(pr.HeadSha)))
	case pr.Checks == nil || pr.Checks.State != forge.ChecksSuccess:
		return nil, refuse("CI is not green on the validated head")
	}
	snap, err := prov.Get(ctx, *t.WorktreePath, "pr", pr.Number, "")
	if err != nil {
		return nil, fmt.Errorf("%s: %w", m, err)
	}
	if err := mergegate.Enqueue(snap.Body, expected); err != nil {
		return nil, &rpcCodeError{code: codeInvalid, msg: m + ": " + err.Error()}
	}
	if err := prov.EnqueuePR(ctx, *t.WorktreePath, pr.Number, expected); err != nil {
		return nil, fmt.Errorf("%s: %w", m, err)
	}
	// The audit row also tells the daemon's enqueuer (#1420) this head is in
	// the queue already.
	if _, err := h.svc.DB.RecordEnqueueAudit(store.EnqueueAudit{TaskID: t.ID, PRNumber: pr.Number, HeadSHA: expected, Outcome: store.EnqueueOutcomeEnqueued, Reason: "enqueued from the Inbox by " + inboxActor(rc)}); err != nil {
		log.Printf("%s: audit %q: %v", m, p.Key, err)
	}
	// The item is done once the queue holds this head: resolving hides it
	// while the PR stays open. A failure here must not undo the enqueue.
	if err := h.svc.Resolve([]string{p.Key}, inboxActor(rc)); err != nil {
		log.Printf("%s: resolve %q after enqueue: %v", m, p.Key, err)
	}
	h.Poke()
	return map[string]any{"ok": true, "prNumber": pr.Number, "expectedHeadOid": expected}, nil
}

// answerGoalDecision answers a goal_decision item with one of its options and
// applies the option's effect on the goal (#1579). The answer and the effect
// land in one store transaction; the item is resolved afterwards.
func (h *inboxHost) answerGoalDecision(rc *requestContext, it *inbox.Item, p inboxActParams) (any, error) {
	const m = "inbox.act"
	if p.Option == "" {
		return nil, &rpcCodeError{code: codeInvalid, msg: m + ": option is required for a goal decision"}
	}
	ans, err := h.svc.DB.AnswerGoalDecision(it.Links.GoalDecisionID, p.Option, inboxActor(rc))
	switch {
	case errors.Is(err, goal.ErrInvalid):
		return nil, &rpcCodeError{code: codeInvalid, msg: m + ": " + err.Error()}
	case errors.Is(err, store.ErrGoalDecisionAnswered):
		return nil, &rpcCodeError{code: codeConflict, msg: m + ": " + err.Error()}
	case errors.Is(err, store.ErrGoalDecisionNotFound), errors.Is(err, store.ErrGoalNotFound):
		return nil, &rpcCodeError{code: codeNotFound, msg: m + ": " + err.Error()}
	case err != nil:
		return nil, fmt.Errorf("%s: %w", m, err)
	}
	if err := h.svc.Resolve([]string{p.Key}, inboxActor(rc)); err != nil {
		log.Printf("%s: resolve %q after answer: %v", m, p.Key, err)
	}
	h.Poke()
	if h.goalAnswered != nil {
		h.goalAnswered()
	}
	return ans, nil
}

func shortSHA(s string) string {
	if len(s) > 12 {
		return s[:12]
	}
	return s
}
