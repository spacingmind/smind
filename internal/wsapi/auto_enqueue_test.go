package wsapi

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/spacingmind/smind/internal/forge"
	"github.com/spacingmind/smind/internal/mergegate"
	"github.com/spacingmind/smind/internal/permpolicy"
	"github.com/spacingmind/smind/internal/store"
)

// autoEnqueueWiring is the merge_ready wiring (a real validation at the
// task's head, a fake git and forge) plus the daemon's enqueuer over it. The
// PR targets develop, the workspace's integration branch.
type autoEnqueueWiring struct {
	*mergeReadyWiring
	enq *autoEnqueuer
}

func newAutoEnqueueWiring(t *testing.T) *autoEnqueueWiring {
	t.Helper()
	w := newMergeReadyWiring(t)
	for _, p := range []*forge.PR{w.git.pr, &w.forge.pr} {
		p.BaseRef, p.HeadRef, p.Title = "develop", "claude/issue-1420", "feat: auto-enqueue"
	}
	enq := newAutoEnqueuer(w.db, latestValidationViews(w.db, newValidationService(w.db, nil)),
		func(int64) (*forge.PR, error) { return w.git.pr, nil },
		func(store.Workspace) string { return "develop" },
		func() forge.Provider { return w.forge }, nil)
	return &autoEnqueueWiring{mergeReadyWiring: w, enq: enq}
}

func (w *autoEnqueueWiring) audit(t *testing.T) []store.EnqueueAudit {
	t.Helper()
	rows, err := w.db.ListEnqueueAudit(w.seatTask.ID, 50)
	if err != nil {
		t.Fatal(err)
	}
	return rows
}

func (w *autoEnqueueWiring) wantSkip(t *testing.T, want string) {
	t.Helper()
	res := w.enq.pass(context.Background())
	if len(w.forge.enqueued) != 0 || len(res.Enqueued) != 0 {
		t.Fatalf("enqueued %+v, want a skip", w.forge.enqueued)
	}
	if got := res.Skipped[42]; !strings.Contains(got, want) {
		t.Fatalf("skip reason = %q, want %q", got, want)
	}
	rows := w.audit(t)
	if len(rows) == 0 || rows[0].Outcome != store.EnqueueOutcomeSkipped || !strings.Contains(rows[0].Reason, want) {
		t.Fatalf("audit = %+v, want a skip row naming %q", rows, want)
	}
}

// AC1: a pass on the PR's exact head with green checks is enqueued once,
// pinned to that head, with one audit row.
func TestAutoEnqueue_PassOnExactHead_EnqueuesOnce(t *testing.T) {
	w := newAutoEnqueueWiring(t)
	for i := 0; i < 3; i++ {
		w.enq.pass(context.Background())
	}
	if len(w.forge.enqueued) != 1 {
		t.Fatalf("enqueued = %+v, want exactly one call", w.forge.enqueued)
	}
	if got := w.forge.enqueued[0]; got.number != 42 || got.oid != w.head {
		t.Fatalf("enqueue = %+v, want PR 42 at %s", got, w.head)
	}
	rows := w.audit(t)
	if len(rows) != 1 || rows[0].Outcome != store.EnqueueOutcomeEnqueued || rows[0].HeadSHA != w.head {
		t.Fatalf("audit = %+v, want one enqueued row", rows)
	}
}

// AC2: a push after validation moved the head: nothing is enqueued.
func TestAutoEnqueue_HeadMovedAfterValidation_Skips(t *testing.T) {
	w := newAutoEnqueueWiring(t)
	moved := strings.Repeat("b", 40)
	w.git.pr.HeadSha, w.forge.pr.HeadSha = moved, moved
	w.wantSkip(t, mergegate.SkipHeadMoved)

	// The cached snapshot is current but the live read already moved.
	w2 := newAutoEnqueueWiring(t)
	w2.forge.pr.HeadSha = moved
	w2.wantSkip(t, mergegate.SkipHeadMoved)
}

// AC3: a base other than the integration branch is skipped with its name.
func TestAutoEnqueue_BaseNotIntegrationBranch_Skips(t *testing.T) {
	w := newAutoEnqueueWiring(t)
	w.git.pr.BaseRef, w.forge.pr.BaseRef = "master", "master"
	w.wantSkip(t, "not the integration branch develop")
}

// AC3: a release PR, a draft, an OPEN DECISION and red or pending checks are
// skipped with a named reason.
func TestAutoEnqueue_ReleaseOrDraftOrOpenDecision_Skips(t *testing.T) {
	cases := map[string]struct {
		edit func(*autoEnqueueWiring)
		want string
	}{
		"release": {func(w *autoEnqueueWiring) { w.git.pr.HeadRef = "release-please--branches--develop" }, mergegate.SkipRelease},
		"draft":   {func(w *autoEnqueueWiring) { w.git.pr.Draft = true }, mergegate.SkipDraft},
		"open decision": {func(w *autoEnqueueWiring) {
			w.forge.body = "OPEN DECISION: should this merge automatically?"
		}, mergegate.SkipOpenDecisionTag},
		"failing": {func(w *autoEnqueueWiring) { w.git.pr.Checks.State = forge.ChecksFailure }, mergegate.SkipChecksFailing},
		"pending": {func(w *autoEnqueueWiring) { w.git.pr.Checks.State = forge.ChecksPending }, mergegate.SkipChecksPending},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			w := newAutoEnqueueWiring(t)
			tc.edit(w)
			w.wantSkip(t, tc.want)
		})
	}
}

// AC4: the PR is found through the task to PR link, so a PR opened from a
// -v2 branch of the same task is enqueued like any other.
func TestAutoEnqueue_V2BranchMatchedByTaskLink(t *testing.T) {
	w := newAutoEnqueueWiring(t)
	w.git.pr.HeadRef, w.forge.pr.HeadRef = "claude/issue-1420-v2", "claude/issue-1420-v2"
	res := w.enq.pass(context.Background())
	if len(w.forge.enqueued) != 1 || !slices.Contains(res.Enqueued, 42) {
		t.Fatalf("enqueued = %+v, want the -v2 PR enqueued", w.forge.enqueued)
	}
}

// AC5: with auto-enqueue off nothing is enqueued and the Inbox keeps the
// one-click enqueue row.
func TestAutoEnqueue_OptOut_InboxOnly(t *testing.T) {
	w := newAutoEnqueueWiring(t)
	if _, err := w.db.SetAutoEnqueue(w.seatTask.WorkspaceID, false, "local"); err != nil {
		t.Fatal(err)
	}
	w.wantSkip(t, mergegate.SkipAutoEnqueueOff)
	if it := w.mergeReadyItem(t); it.Action == nil || it.Action.Kind != "enqueue_merge" {
		t.Fatalf("action = %+v, want the one-click enqueue", it.Action)
	}
}

// The setting is on by default; only the Human changes it.
func TestAutoEnqueue_SettingRPCs(t *testing.T) {
	w := newAutoEnqueueWiring(t)
	hs := autoEnqueueHandlers(w.db, func(store.Workspace) string { return "develop" }, nil)
	if !slices.Contains(permpolicy.HumanOnlyRPCs, "workspace.autoEnqueue.set") {
		t.Fatal("workspace.autoEnqueue.set is not on permpolicy.HumanOnlyRPCs")
	}
	call := func(m string, rc *requestContext, params map[string]any) (map[string]any, error) {
		raw, err := json.Marshal(params)
		if err != nil {
			t.Fatal(err)
		}
		res, err := hs[m](context.Background(), rc, raw)
		if err != nil {
			return nil, err
		}
		out, _ := res.(map[string]any)
		return out, nil
	}
	ws := w.seatTask.WorkspaceID
	got, err := call("workspace.autoEnqueue.get", &requestContext{local: true, runScoped: true}, map[string]any{"workspaceId": ws})
	if err != nil {
		t.Fatal(err)
	}
	if set := got["setting"].(store.AutoEnqueueSetting); !set.Enabled || set.Set || got["integrationBranch"] != "develop" {
		t.Fatalf("get = %+v, want on by default with develop", got)
	}
	if _, err := call("workspace.autoEnqueue.set", &requestContext{local: true, runScoped: true}, map[string]any{"workspaceId": ws, "enabled": false}); err == nil {
		t.Fatal("an agent changed the setting")
	}
	if _, err := call("workspace.autoEnqueue.set", &requestContext{local: true}, map[string]any{"workspaceId": ws}); err == nil {
		t.Fatal("a set without enabled was accepted")
	}
	got, err = call("workspace.autoEnqueue.set", &requestContext{local: true}, map[string]any{"workspaceId": ws, "enabled": false})
	if err != nil {
		t.Fatal(err)
	}
	if set := got["setting"].(store.AutoEnqueueSetting); set.Enabled || !set.Set {
		t.Fatalf("after set = %+v, want off", set)
	}
	if _, err := call("workspace.autoEnqueue.get", &requestContext{local: true}, map[string]any{"workspaceId": ws + 1000}); err == nil {
		t.Fatal("a missing workspace was read")
	}
}
