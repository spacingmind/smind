package wsapi

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/forge"
	"github.com/spacingmind/smind/internal/gitstate"
	"github.com/spacingmind/smind/internal/inbox"
	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/validation"
)

// fakeInboxGit serves one task PR snapshot to the inbox's merge_ready source.
type fakeInboxGit struct {
	pr  *forge.PR
	err error
}

func (f *fakeInboxGit) Get(int64) (gitstate.TaskGit, error) {
	if f.err != nil {
		return gitstate.TaskGit{}, f.err
	}
	return gitstate.TaskGit{PR: f.pr}, nil
}

func (f *fakeInboxGit) Refresh(taskID int64) (gitstate.TaskGit, error) { return f.Get(taskID) }

type inboxEnqueue struct {
	dir    string
	number int
	oid    string
}

// fakeInboxForge is the forge the enqueue action re-reads and calls.
type fakeInboxForge struct {
	forge.Provider
	pr         forge.PR
	body       string
	enqueued   []inboxEnqueue
	enqueueErr error
}

func (f *fakeInboxForge) PR(context.Context, string, int) (forge.PR, error) { return f.pr, nil }

func (f *fakeInboxForge) Get(context.Context, string, string, int, string) (*forge.Snapshot, error) {
	return &forge.Snapshot{Number: f.pr.Number, State: f.pr.State, Body: f.body}, nil
}

func (f *fakeInboxForge) EnqueuePR(_ context.Context, dir string, number int, oid string) error {
	if f.enqueueErr != nil {
		return f.enqueueErr
	}
	f.enqueued = append(f.enqueued, inboxEnqueue{dir: dir, number: number, oid: oid})
	return nil
}

// mergeReadyWiring is a real inbox host (the production constructor) over a
// real validation row and a fake git/forge boundary.
type mergeReadyWiring struct {
	*identEnv
	host  *inboxHost
	hs    map[string]handlerFunc
	forge *fakeInboxForge
	git   *fakeInboxGit
	head  string
}

func newMergeReadyWiring(t *testing.T) *mergeReadyWiring {
	t.Helper()
	e := newIdentEnv(t, "hang")
	head := gitIn(t, *e.seatTask.WorktreePath, "rev-parse", "HEAD")
	now := time.Now().UTC()
	ct, err := e.db.InsertValidationContract(e.seatTask.ID, strings.Repeat("a", 64), "{}", "body", now)
	if err != nil {
		t.Fatal(err)
	}
	val, err := e.db.InsertValidation(store.Validation{TaskID: e.seatTask.ID, ContractID: ct.ID, CommitSHA: head, ValidatorProfile: "validator"}, now)
	if err != nil {
		t.Fatal(err)
	}
	verdict, err := json.Marshal(validation.Verdict{V: 1, ContractID: ct.ID, ContractSha256: ct.Sha256, CommitSHA: head, Status: validation.StatusPass, Summary: "ok"})
	if err != nil {
		t.Fatal(err)
	}
	if err := e.db.SetValidationVerdict(val.ID, string(verdict), validation.StatusPass, false, now); err != nil {
		t.Fatal(err)
	}
	f := &fakeInboxForge{
		pr:   forge.PR{Number: 42, State: forge.PRStateOpen, HeadSha: head, Checks: &forge.Checks{State: forge.ChecksSuccess}},
		body: "Fixes #1405",
	}
	git := &fakeInboxGit{pr: &forge.PR{Number: 42, State: forge.PRStateOpen, HeadSha: head, Checks: &forge.Checks{State: forge.ChecksSuccess}}}
	h := newInboxHost(e.db, newEventBus(), e.api.Runs, newValidationService(e.db, nil), &stalledSource{}, nil, git, func() forge.Provider { return f }, func() bool { return false }, func() {})
	t.Cleanup(h.stop)
	return &mergeReadyWiring{identEnv: e, host: h, hs: inboxHandlers(h), forge: f, git: git, head: head}
}

// mergeReadyItem lists the inbox and returns its one merge_ready row.
func (w *mergeReadyWiring) mergeReadyItem(t *testing.T) inbox.Item {
	t.Helper()
	res, err := w.hs["inbox.list"](context.Background(), &requestContext{local: true}, json.RawMessage(`{}`))
	if err != nil {
		t.Fatalf("inbox.list: %v", err)
	}
	items := res.(map[string]any)["items"].([]inbox.Item)
	for _, it := range items {
		if it.Kind == inbox.KindMergeReady {
			return it
		}
	}
	t.Fatalf("no merge_ready item in %+v", items)
	return inbox.Item{}
}

func (w *mergeReadyWiring) act(t *testing.T, key string) (any, error) {
	t.Helper()
	raw, err := json.Marshal(map[string]any{"key": key})
	if err != nil {
		t.Fatal(err)
	}
	return w.hs["inbox.act"](context.Background(), &requestContext{local: true}, raw)
}

// TestValidatedHead_ProductionSourceAndActionEnqueuesWithExpectedHeadOid is
// AC4 through the wired path: the production inbox host derives the
// merge_ready row from a real passing validation at the PR's head with green
// CI, and the action consumer enqueues exactly that head.
func TestValidatedHead_ProductionSourceAndActionEnqueuesWithExpectedHeadOid(t *testing.T) {
	t.Run("enqueues the validated head", func(t *testing.T) {
		w := newMergeReadyWiring(t)
		it := w.mergeReadyItem(t)
		if it.Action == nil || it.Action.Kind != "enqueue_merge" || it.Action.Target != "merge_queue" {
			t.Fatalf("action = %+v, want enqueue_merge/merge_queue", it.Action)
		}
		if it.Action.ExpectedHeadOID != w.head {
			t.Fatalf("expectedHeadOid = %q, want the validated head %q", it.Action.ExpectedHeadOID, w.head)
		}
		if it.Attention != "high" {
			t.Fatalf("attention = %q, want high", it.Attention)
		}
		if _, err := w.act(t, it.Key); err != nil {
			t.Fatalf("inbox.act: %v", err)
		}
		if len(w.forge.enqueued) != 1 {
			t.Fatalf("enqueued = %+v, want one call", w.forge.enqueued)
		}
		if got := w.forge.enqueued[0]; got.number != 42 || got.oid != w.head || got.dir != *w.seatTask.WorktreePath {
			t.Fatalf("enqueue = %+v, want PR 42 at %s in %s", got, w.head, *w.seatTask.WorktreePath)
		}
		// Acting resolved the row: the same head is not enqueued twice.
		if items := w.listItems(t); len(items) != 0 {
			t.Fatalf("merge_ready item still listed after enqueue: %+v", items)
		}
	})

	t.Run("an OPEN DECISION refuses and names the marker", func(t *testing.T) {
		w := newMergeReadyWiring(t)
		it := w.mergeReadyItem(t)
		w.forge.body = "## Summary\n\nOPEN DECISION: should this merge automatically?\n"
		_, err := w.act(t, it.Key)
		if err == nil || !strings.Contains(err.Error(), "OPEN DECISION") {
			t.Fatalf("inbox.act error = %v, want a refusal naming OPEN DECISION", err)
		}
		if len(w.forge.enqueued) != 0 {
			t.Fatalf("enqueued despite the marker: %+v", w.forge.enqueued)
		}
	})

	t.Run("a moved head refuses", func(t *testing.T) {
		w := newMergeReadyWiring(t)
		it := w.mergeReadyItem(t)
		w.forge.pr.HeadSha = strings.Repeat("b", 40)
		_, err := w.act(t, it.Key)
		if err == nil || !strings.Contains(err.Error(), "head moved") {
			t.Fatalf("inbox.act error = %v, want a moved-head refusal", err)
		}
		if len(w.forge.enqueued) != 0 {
			t.Fatalf("enqueued a moved head: %+v", w.forge.enqueued)
		}
	})

	t.Run("red CI derives no row", func(t *testing.T) {
		w := newMergeReadyWiring(t)
		w.git.pr.Checks.State = forge.ChecksFailure
		w.host.svc.Invalidate()
		if items := w.listItems(t); len(items) != 0 {
			t.Fatalf("merge_ready derived with red CI: %+v", items)
		}
	})
}

// listItems lists the inbox and keeps the merge_ready rows.
func (w *mergeReadyWiring) listItems(t *testing.T) []inbox.Item {
	t.Helper()
	res, err := w.hs["inbox.list"](context.Background(), &requestContext{local: true}, json.RawMessage(`{}`))
	if err != nil {
		t.Fatalf("inbox.list: %v", err)
	}
	var out []inbox.Item
	for _, it := range res.(map[string]any)["items"].([]inbox.Item) {
		if it.Kind == inbox.KindMergeReady {
			out = append(out, it)
		}
	}
	return out
}
