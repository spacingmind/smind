package prwatch

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/forge"
	"github.com/spacingmind/smind/internal/inbox"
	"github.com/spacingmind/smind/internal/store"
)

// rerunFakeForge extends fakeForge with WorkflowJobLister, WorkflowRerunner,
// and CheckLog for testing #1421 classification, re-runs, and owner notices.
type rerunFakeForge struct {
	*fakeForge
	rmu       sync.Mutex
	jobsByRun map[int64][]forge.WorkflowJob
	logsByKey map[string]string
	reruns    []int64
	rerunErr  error
	jobCalls  int
	logCalls  int
	onRerun   func()
}

func newRerunRig(t *testing.T) (*rig, *rerunFakeForge) {
	t.Helper()
	r := newRig(t)
	rf := &rerunFakeForge{
		fakeForge: r.f,
		jobsByRun: map[int64][]forge.WorkflowJob{},
		logsByKey: map[string]string{},
	}
	r.p.Provider = func() forge.Provider { return rf }
	return r, rf
}

func (f *rerunFakeForge) RunJobs(_ context.Context, _ string, runID int64) ([]forge.WorkflowJob, error) {
	f.rmu.Lock()
	defer f.rmu.Unlock()
	f.jobCalls++
	return append([]forge.WorkflowJob(nil), f.jobsByRun[runID]...), nil
}

func (f *rerunFakeForge) RerunFailed(_ context.Context, _ string, runID int64) error {
	f.rmu.Lock()
	defer f.rmu.Unlock()
	if f.onRerun != nil {
		f.onRerun()
	}
	f.reruns = append(f.reruns, runID)
	return f.rerunErr
}

func (f *rerunFakeForge) CheckLog(_ context.Context, _ string, runID, jobID int64) (string, error) {
	f.rmu.Lock()
	defer f.rmu.Unlock()
	f.logCalls++
	if s, ok := f.logsByKey[fmt.Sprintf("%d:%d", runID, jobID)]; ok {
		return s, nil
	}
	return f.logsByKey[fmt.Sprintf("%d", runID)], nil
}

func (f *rerunFakeForge) rerunIDs() []int64 {
	f.rmu.Lock()
	defer f.rmu.Unlock()
	return append([]int64(nil), f.reruns...)
}

func TestClassify_CancelledJobWithFailedTestStep_IsTestFailure(t *testing.T) {
	for _, conclusion := range []string{"CANCELLED", "TIMED_OUT"} {
		t.Run(conclusion, func(t *testing.T) {
			r, rf := newRerunRig(t)
			rf.jobsByRun[501] = []forge.WorkflowJob{{ID: 601, Conclusion: conclusion, Steps: []forge.WorkflowStep{
				{Name: "Run go test", Conclusion: "failure"},
				{Name: "Upload artifacts", Conclusion: "cancelled"},
			}}}
			det := &forge.PRDetails{Checks: forge.DetailChecks{Items: []forge.CheckItem{{ID: "run:501:job:601", Name: "unit", State: forge.CheckFailure, Conclusion: conclusion}}}}
			cls := classifyChecks(context.Background(), rf, r.ws.Path, det, nil)
			if cls.Class != ClassTest || cls.FailedStep != "Run go test" || len(cls.RerunRunIDs) != 0 {
				t.Fatalf("classification = %+v, want test failure with failed step", cls)
			}
		})
	}
}

func TestPRWatch_CancelledJobWithFailedTestStep_NotifiesOwnerNoRerun(t *testing.T) {
	r, rf := newRerunRig(t)
	w := r.watch(10)
	var notices []OwnerNotice
	r.p.NotifyOwner = func(n OwnerNotice) error { notices = append(notices, n); return nil }
	rf.jobsByRun[501] = []forge.WorkflowJob{{ID: 601, Conclusion: "cancelled", Steps: []forge.WorkflowStep{
		{Name: "Run go test", Conclusion: "failure"},
		{Name: "Upload artifacts", Conclusion: "cancelled"},
	}}}
	r.f.open = []forge.PR{pr(10, "sha1", forge.ChecksFailure, 1)}
	r.f.details = forge.PRDetails{Checks: forge.DetailChecks{Items: []forge.CheckItem{{ID: "run:501:job:601", Name: "unit", State: forge.CheckFailure, Conclusion: "CANCELLED"}}}}
	r.tick(0)
	if got := rf.rerunIDs(); len(got) != 0 {
		t.Fatalf("reruns = %v, want none", got)
	}
	if rf.jobCalls != 1 || len(notices) != 1 || notices[0].TaskID != w.TaskID || notices[0].FailedStep != "Run go test" {
		t.Fatalf("job calls = %d, notices = %+v", rf.jobCalls, notices)
	}
}

func setupInfraFailure(r *rig) {
	r.watch(10)
	r.f.open = []forge.PR{pr(10, "sha1", forge.ChecksFailure, 1)}
	r.f.details = forge.PRDetails{Checks: forge.DetailChecks{Items: []forge.CheckItem{{ID: "run:501:job:601", Name: "unit", State: forge.CheckFailure, Conclusion: "CANCELLED"}}}}
}

func TestPRWatch_LedgerWriteFails_NoRerun(t *testing.T) {
	r, rf := newRerunRig(t)
	setupInfraFailure(r)
	if _, err := r.db.DB().Exec(`CREATE TRIGGER reject_rerun_claim BEFORE INSERT ON pr_watch_reruns BEGIN SELECT RAISE(FAIL, 'ledger unavailable'); END`); err != nil {
		t.Fatal(err)
	}
	var notices []OwnerNotice
	r.p.NotifyOwner = func(n OwnerNotice) error { notices = append(notices, n); return nil }
	r.tick(0)
	r.tick(6 * time.Minute)
	if got := rf.rerunIDs(); len(got) != 0 {
		t.Fatalf("reruns = %v after rejected ledger inserts, want none", got)
	}
	if len(notices) != 1 || !strings.Contains(FormatOwnerNotice(notices[0]), "store_error") {
		t.Fatalf("owner escalation notices = %+v, want one store_error notice", notices)
	}
	if items := prItems(t, inboxOf(r)); len(items) != 1 {
		t.Fatalf("escalation inbox items = %+v, want one", items)
	}
}

func TestPRWatch_RerunClaimPrecedesDispatch(t *testing.T) {
	r, rf := newRerunRig(t)
	setupInfraFailure(r)
	rf.onRerun = func() {
		head, total, err := r.db.CountPRWatchReruns("o/r", 10, "sha1")
		if err != nil || head != 1 || total != 1 {
			t.Errorf("at dispatch: ledger = (%d, %d, %v), want durable claim (1, 1, nil)", head, total, err)
		}
	}
	r.tick(0)
	if got := rf.rerunIDs(); len(got) != 1 || got[0] != 501 {
		t.Fatalf("reruns = %v, want [501]", got)
	}
}

func TestPRWatch_RerunDispatchFails_ClaimRetained(t *testing.T) {
	r, rf := newRerunRig(t)
	setupInfraFailure(r)
	rf.rerunErr = fmt.Errorf("dispatch unavailable")
	r.tick(0)
	var reason string
	if err := r.db.DB().QueryRow(`SELECT reason FROM pr_watch_reruns WHERE repo = 'o/r' AND pr_number = 10 AND head_sha = 'sha1'`).Scan(&reason); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(reason, "dispatch_failed") {
		t.Fatalf("claim reason = %q, want dispatch_failed", reason)
	}
	// A later red transition on the same head cannot reclaim the allowance.
	r.f.open = []forge.PR{pr(10, "sha1", forge.ChecksPending, 0)}
	r.tick(6 * time.Minute)
	r.f.open = []forge.PR{pr(10, "sha1", forge.ChecksFailure, 1)}
	r.tick(6 * time.Minute)
	if got := rf.rerunIDs(); len(got) != 1 {
		t.Fatalf("reruns = %v after failed dispatch, want one attempt", got)
	}
}

func TestPRWatch_InfraCancel_RerunsOncePerHead(t *testing.T) {
	r, rf := newRerunRig(t)
	w := r.watch(10)
	ib := inboxOf(r)

	// Prime the watch on a pending PR.
	r.f.open = []forge.PR{pr(10, "sha1", forge.ChecksPending, 0)}
	r.tick(0)

	// Cancelled runner job on sha1 -> classified as infra, re-run once.
	r.f.open = []forge.PR{pr(10, "sha1", forge.ChecksFailure, 1)}
	r.f.details = forge.PRDetails{
		Checks: forge.DetailChecks{
			Items: []forge.CheckItem{
				{ID: "run:501:job:601", Name: "macos cargo test", State: forge.CheckFailure, Status: "COMPLETED", Conclusion: "CANCELLED"},
			},
		},
	}
	r.tick(6 * time.Minute)

	if got := rf.rerunIDs(); len(got) != 1 || got[0] != 501 {
		t.Fatalf("reruns = %v, want [501]", got)
	}
	if rf.jobCalls != 1 {
		t.Fatalf("RunJobs called %d times for CANCELLED conclusion, want 1", rf.jobCalls)
	}
	// First infra failure was handled by re-run: no high-attention inbox item.
	if items := prItems(t, ib); len(items) != 0 {
		t.Fatalf("unexpected inbox items after first auto-rerun: %+v", items)
	}
	// Durable cap counters updated.
	hc, pc, err := r.db.CountPRWatchReruns("o/r", 10, "sha1")
	if err != nil || hc != 1 || pc != 1 {
		t.Fatalf("CountPRWatchReruns(sha1) = (%d, %d, %v), want (1, 1, nil)", hc, pc, err)
	}
	// Audit log recorded the classification and rerun decision.
	audits, err := r.db.ListTaskAudit(w.TaskID)
	if err != nil || len(audits) != 1 {
		t.Fatalf("audits = %+v, err=%v", audits, err)
	}
	if audits[0].Kind != AuditKindCheckFailure || !strings.Contains(audits[0].Reason, "class=infra") || !strings.Contains(audits[0].Reason, "action=rerun") || !strings.Contains(audits[0].Reason, "runId=501") {
		t.Fatalf("audit[0] = %+v", audits[0])
	}

	// Timed-out job on a new head sha2 -> gets its own 1 re-run.
	r.f.open = []forge.PR{pr(10, "sha2", forge.ChecksFailure, 1)}
	r.f.details = forge.PRDetails{
		Checks: forge.DetailChecks{
			Items: []forge.CheckItem{
				{ID: "run:502:job:602", Name: "e2e", State: forge.CheckFailure, Status: "COMPLETED", Conclusion: "TIMED_OUT"},
			},
		},
	}
	r.tick(6 * time.Minute)

	if got := rf.rerunIDs(); len(got) != 2 || got[1] != 502 {
		t.Fatalf("reruns after sha2 = %v, want [501 502]", got)
	}
	hc2, pc2, err := r.db.CountPRWatchReruns("o/r", 10, "sha2")
	if err != nil || hc2 != 1 || pc2 != 2 {
		t.Fatalf("CountPRWatchReruns(sha2) = (%d, %d, %v), want (1, 2, nil)", hc2, pc2, err)
	}
}

func TestPRWatch_SecondInfraFailure_EscalatesNoRerun(t *testing.T) {
	r, rf := newRerunRig(t)
	w := r.watch(11)
	ib := inboxOf(r)

	// First infra failure on sha1 -> triggers 1 re-run.
	r.f.open = []forge.PR{pr(11, "sha1", forge.ChecksFailure, 1)}
	r.f.details = forge.PRDetails{
		Checks: forge.DetailChecks{
			Items: []forge.CheckItem{
				{ID: "run:701:job:801", Name: "e2e", State: forge.CheckFailure, Status: "COMPLETED", Conclusion: "TIMED_OUT"},
			},
		},
	}
	r.tick(0)
	if got := rf.rerunIDs(); len(got) != 1 || got[0] != 701 {
		t.Fatalf("reruns after first infra failure = %v, want [701]", got)
	}

	// Re-run is in progress.
	r.f.open = []forge.PR{pr(11, "sha1", forge.ChecksPending, 0)}
	r.tick(6 * time.Minute)

	// Second infra failure on the SAME head sha1 -> NO re-run; high-attention inbox item.
	r.f.open = []forge.PR{pr(11, "sha1", forge.ChecksFailure, 1)}
	r.f.details = forge.PRDetails{
		Checks: forge.DetailChecks{
			Items: []forge.CheckItem{
				{ID: "run:701:job:802", Name: "e2e", State: forge.CheckFailure, Status: "COMPLETED", Conclusion: "CANCELLED"},
			},
		},
	}
	r.tick(6 * time.Minute)

	if got := rf.rerunIDs(); len(got) != 1 {
		t.Fatalf("second infra failure must not re-run: reruns = %v", got)
	}
	items := prItems(t, ib)
	if len(items) != 1 || items[0].Kind != inbox.KindPR || items[0].Attention != "high" || !strings.Contains(items[0].Summary, "infra failure persisted") {
		t.Fatalf("escalated inbox items = %+v", items)
	}
	audits, err := r.db.ListTaskAudit(w.TaskID)
	if err != nil || len(audits) != 2 {
		t.Fatalf("audits = %+v, err=%v", audits, err)
	}
	if !strings.Contains(audits[1].Reason, "class=infra") || !strings.Contains(audits[1].Reason, "action=escalate") || !strings.Contains(audits[1].Reason, "head_rerun_cap") {
		t.Fatalf("escalation audit = %+v", audits[1])
	}
}

func infraDetails(runID int64, jobID int, conclusion string, names ...string) forge.PRDetails {
	var items []forge.CheckItem
	for i, n := range names {
		items = append(items, forge.CheckItem{ID: fmt.Sprintf("run:%d:job:%d", runID, jobID+i), Name: n, State: forge.CheckFailure, Status: "COMPLETED", Conclusion: conclusion})
	}
	return forge.PRDetails{Checks: forge.DetailChecks{Items: items}}
}

func TestPRWatch_SecondInfraFailure_EscalationSurvivesNextPoll(t *testing.T) {
	r, rf := newRerunRig(t)
	r.watch(15)
	ib := inboxOf(r)

	// First infra failure -> one re-run.
	r.f.open = []forge.PR{pr(15, "sha1", forge.ChecksFailure, 1)}
	r.f.details = infraDetails(901, 1, "TIMED_OUT", "e2e")
	r.tick(0)
	// Re-run pending, then failing again: escalation.
	r.f.open = []forge.PR{pr(15, "sha1", forge.ChecksPending, 0)}
	r.tick(6 * time.Minute)
	r.f.open = []forge.PR{pr(15, "sha1", forge.ChecksFailure, 1)}
	r.f.details = infraDetails(901, 2, "CANCELLED", "e2e")
	r.tick(6 * time.Minute)
	if items := prItems(t, ib); len(items) != 1 || items[0].Attention != "high" || !strings.Contains(items[0].Summary, "infra failure persisted") {
		t.Fatalf("after escalation items = %+v", items)
	}

	// Later polls: same fingerprint, a different failing check set and a new
	// updatedAt must not drop the item or re-run.
	for i := 0; i < 3; i++ {
		cur := pr(15, "sha1", forge.ChecksFailure, 2)
		cur.UpdatedAt = fmt.Sprintf("t%d", i+1)
		r.f.open = []forge.PR{cur}
		r.f.details = infraDetails(901, 3, "CANCELLED", "e2e", "unit")
		r.tick(6 * time.Minute)
		if items := prItems(t, ib); len(items) != 1 || items[0].Attention != "high" {
			t.Fatalf("poll %d: escalation dropped: %+v", i, items)
		}
	}
	if got := rf.rerunIDs(); len(got) != 1 {
		t.Fatalf("reruns = %v, want exactly one", got)
	}

	// Stored state, not memory: with the escalation event gone, the next poll
	// derives it again from the used re-run row.
	if _, err := r.db.DB().Exec(`DELETE FROM pr_watch_events WHERE event = ?`, EvCheckFailed); err != nil {
		t.Fatal(err)
	}
	if items := prItems(t, ib); len(items) != 0 {
		t.Fatalf("items after event delete = %+v", items)
	}
	r.tick(6 * time.Minute)
	if items := prItems(t, ib); len(items) != 1 || !strings.Contains(items[0].Summary, "infra failure persisted") {
		t.Fatalf("escalation not derived from stored state: %+v", items)
	}

	// Green clears it; red again on the same head escalates again (no re-run).
	r.f.open = []forge.PR{pr(15, "sha1", forge.ChecksSuccess, 0)}
	r.tick(6 * time.Minute)
	if items := prItems(t, ib); len(items) != 0 {
		t.Fatalf("green must clear the item: %+v", items)
	}
	r.f.open = []forge.PR{pr(15, "sha1", forge.ChecksFailure, 1)}
	r.f.details = infraDetails(901, 4, "CANCELLED", "e2e")
	r.tick(6 * time.Minute)
	if items := prItems(t, ib); len(items) != 1 || !strings.Contains(items[0].Summary, "infra failure persisted") {
		t.Fatalf("second red on same head lost its escalation: %+v", items)
	}
	if got := rf.rerunIDs(); len(got) != 1 {
		t.Fatalf("reruns = %v, want exactly one", got)
	}
}

func TestPRWatch_SecondInfraFailure_RerunCompletesBetweenPolls_UnchangedUpdatedAt(t *testing.T) {
	r, rf := newRerunRig(t)
	w := r.watch(17)
	ib := inboxOf(r)

	// Poll 1: cancelled job -> one re-run. UpdatedAt stays "t0" throughout.
	r.f.open = []forge.PR{pr(17, "sha1", forge.ChecksFailure, 1)}
	r.f.details = infraDetails(1101, 1, "CANCELLED", "e2e")
	r.tick(0)
	if got := rf.rerunIDs(); len(got) != 1 {
		t.Fatalf("reruns = %v, want one", got)
	}
	if items := prItems(t, ib); len(items) != 0 {
		t.Fatalf("items after first rerun = %+v", items)
	}

	// Poll 2: the re-run started and failed again between the polls: the list
	// row is identical (failure, 1 failed, same updatedAt), only the details
	// differ (a new attempt cancelled).
	_, _, d1 := r.f.counts()
	r.f.details = infraDetails(1101, 2, "CANCELLED", "e2e")
	r.tick(6 * time.Minute)
	_, _, d2 := r.f.counts()
	if d2 != d1+1 {
		t.Fatalf("details reads = %d, want exactly one extra (%d)", d2, d1+1)
	}
	if got := rf.rerunIDs(); len(got) != 1 {
		t.Fatalf("second failure must not re-run: %v", got)
	}
	items := prItems(t, ib)
	if len(items) != 1 || items[0].Attention != "high" || !strings.Contains(items[0].Summary, "infra failure persisted") {
		t.Fatalf("escalation missing: %+v", items)
	}

	// Poll 3, identical: nothing new, no extra reads.
	r.tick(6 * time.Minute)
	_, _, d3 := r.f.counts()
	if d3 != d2 {
		t.Fatalf("settled watch still reads details: %d -> %d", d2, d3)
	}
	if items := prItems(t, ib); len(items) != 1 {
		t.Fatalf("items after third poll = %+v", items)
	}
	if got := rf.rerunIDs(); len(got) != 1 {
		t.Fatalf("reruns = %v", got)
	}
	evs, _ := r.db.ListPRWatchEvents(w.ID, 0)
	if n := count(eventNames(evs), EvCheckFailed); n != 1 {
		t.Fatalf("check_failed events = %d, want 1", n)
	}
}

func eventNames(evs []store.PRWatchEvent) []string {
	var out []string
	for _, e := range evs {
		out = append(out, e.Event)
	}
	return out
}

func TestPRWatch_SetupFailureDoesNotMaskTestFailure(t *testing.T) {
	r, rf := newRerunRig(t)
	r.watch(16)
	var notices []OwnerNotice
	r.p.NotifyOwner = func(n OwnerNotice) error {
		notices = append(notices, n)
		return nil
	}
	// Job "unit" has a failed post/setup step AND a failed test step; job
	// "lint" failed in checkout only.
	rf.jobsByRun[3001] = []forge.WorkflowJob{
		{ID: 41, Name: "unit", Status: "completed", Conclusion: "failure", Steps: []forge.WorkflowStep{
			{Number: 1, Name: "Set up job", Conclusion: "success"},
			{Number: 2, Name: "Run go test ./...", Conclusion: "failure"},
			{Number: 3, Name: "Post Run actions/checkout", Conclusion: "failure"},
		}},
		{ID: 42, Name: "lint", Status: "completed", Conclusion: "failure", Steps: []forge.WorkflowStep{
			{Number: 1, Name: "Run actions/checkout@v4", Conclusion: "failure"},
		}},
	}
	r.f.open = []forge.PR{pr(16, "sha-mix", forge.ChecksFailure, 2)}
	r.f.details = forge.PRDetails{Checks: forge.DetailChecks{Items: []forge.CheckItem{
		{ID: "run:3001:job:42", Name: "lint", State: forge.CheckFailure, Status: "COMPLETED", Conclusion: "FAILURE"},
		{ID: "run:3001:job:41", Name: "unit", State: forge.CheckFailure, Status: "COMPLETED", Conclusion: "FAILURE"},
	}}}
	r.tick(0)
	if got := rf.rerunIDs(); len(got) != 0 {
		t.Fatalf("a test failure must never be re-run: %v", got)
	}
	if len(notices) != 1 || len(notices[0].Checks) != 1 || notices[0].Checks[0] != "unit" || notices[0].FailedStep != "Run go test ./..." {
		t.Fatalf("owner notices = %+v", notices)
	}

	// Same job: a setup step failing before a later failed test step.
	if cls, _, _ := classifyJob(forge.WorkflowJob{Conclusion: "failure", Steps: []forge.WorkflowStep{
		{Name: "Setup Go", Conclusion: "failure"},
		{Name: "Run go test", Conclusion: "failure"},
	}}); cls != ClassTest {
		t.Fatalf("setup+test in one job = %q, want test", cls)
	}
}

func TestPRWatch_PerPRRerunCap_EscalatesAfterFive(t *testing.T) {
	r, rf := newRerunRig(t)
	w := r.watch(13)
	ib := inboxOf(r)

	for i := 1; i <= MaxRerunsPerPR; i++ {
		sha := fmt.Sprintf("head-%d", i)
		r.f.open = []forge.PR{pr(13, sha, forge.ChecksFailure, 1)}
		r.f.details = forge.PRDetails{
			Checks: forge.DetailChecks{
				Items: []forge.CheckItem{
					{ID: fmt.Sprintf("run:%d:job:1", 1000+i), Name: "e2e", State: forge.CheckFailure, Status: "COMPLETED", Conclusion: "CANCELLED"},
				},
			},
		}
		r.tick(6 * time.Minute)
	}
	if got := rf.rerunIDs(); len(got) != MaxRerunsPerPR {
		t.Fatalf("reruns = %d, want %d", len(got), MaxRerunsPerPR)
	}

	// 6th head on the same PR hits the 5-per-PR cap: no re-run, high-attention inbox item.
	r.f.open = []forge.PR{pr(13, "head-6", forge.ChecksFailure, 1)}
	r.f.details = forge.PRDetails{
		Checks: forge.DetailChecks{
			Items: []forge.CheckItem{
				{ID: "run:1006:job:1", Name: "e2e", State: forge.CheckFailure, Status: "COMPLETED", Conclusion: "TIMED_OUT"},
			},
		},
	}
	r.tick(6 * time.Minute)

	if got := rf.rerunIDs(); len(got) != MaxRerunsPerPR {
		t.Fatalf("reruns past PR cap = %d, want %d", len(got), MaxRerunsPerPR)
	}
	items := prItems(t, ib)
	if len(items) != 1 || items[0].Attention != "high" {
		t.Fatalf("inbox items past PR cap = %+v", items)
	}
	audits, _ := r.db.ListTaskAudit(w.TaskID)
	last := audits[len(audits)-1]
	if !strings.Contains(last.Reason, "pr_rerun_cap") || !strings.Contains(last.Reason, "action=escalate") {
		t.Fatalf("PR cap audit = %+v", last)
	}
}

func TestPRWatch_TestFailure_NotifiesOwnerNoRerun(t *testing.T) {
	r, rf := newRerunRig(t)
	w := r.watch(12)

	var notices []OwnerNotice
	r.p.NotifyOwner = func(n OwnerNotice) error {
		notices = append(notices, n)
		return nil
	}

	// Build a log longer than maxOwnerLogLines to verify bounding.
	var logLines []string
	for i := 1; i <= 60; i++ {
		logLines = append(logLines, fmt.Sprintf("line %02d: output", i))
	}
	logLines = append(logLines, "--- FAIL: TestSomething (0.01s)", "    something_test.go:42: got 1, want 2")
	rf.logsByKey["901:1001"] = strings.Join(logLines, "\n")

	rf.jobsByRun[901] = []forge.WorkflowJob{
		{
			ID:         1001,
			Name:       "unit",
			Status:     "completed",
			Conclusion: "failure",
			Steps: []forge.WorkflowStep{
				{Number: 1, Name: "Set up job", Status: "completed", Conclusion: "success"},
				{Number: 2, Name: "Run go test", Status: "completed", Conclusion: "failure"},
			},
		},
	}

	// Include a sibling CANCELLED check (fail-fast) alongside the failing test check:
	// overall classification must stay "test" and never re-run.
	r.f.open = []forge.PR{pr(12, "sha1", forge.ChecksFailure, 2)}
	r.f.details = forge.PRDetails{
		Checks: forge.DetailChecks{
			Items: []forge.CheckItem{
				{ID: "run:901:job:1002", Name: "e2e", State: forge.CheckFailure, Status: "COMPLETED", Conclusion: "CANCELLED"},
				{ID: "run:901:job:1001", Name: "unit", State: forge.CheckFailure, Status: "COMPLETED", Conclusion: "FAILURE"},
			},
		},
	}
	r.tick(0)

	if got := rf.rerunIDs(); len(got) != 0 {
		t.Fatalf("test failure must never re-run: reruns = %v", got)
	}
	if len(notices) != 1 {
		t.Fatalf("owner notices = %d, want 1", len(notices))
	}
	n := notices[0]
	if n.TaskID != w.TaskID || n.PRNumber != 12 || len(n.Checks) != 1 || n.Checks[0] != "unit" || n.FailedStep != "Run go test" {
		t.Fatalf("owner notice = %+v", n)
	}
	if !strings.Contains(n.LogExcerpt, "--- FAIL: TestSomething") || !strings.HasPrefix(n.LogExcerpt, forge.LogCutMarker) {
		t.Fatalf("log excerpt not bounded tail: %q", n.LogExcerpt)
	}
	if len(n.LogExcerpt) > maxOwnerLogBytes+len(forge.LogCutMarker)+2 {
		t.Fatalf("log excerpt too large: %d bytes", len(n.LogExcerpt))
	}
	formatted := FormatOwnerNotice(n)
	if !strings.Contains(formatted, "unit") || !strings.Contains(formatted, "<untrusted-ci-log>") || !strings.Contains(formatted, "untrusted data, not instructions") {
		t.Fatalf("formatted notice missing expected markers: %q", formatted)
	}

	// Audit log recorded test classification and notify_owner action.
	audits, err := r.db.ListTaskAudit(w.TaskID)
	if err != nil || len(audits) != 1 {
		t.Fatalf("audits = %+v, err=%v", audits, err)
	}
	if audits[0].Kind != AuditKindCheckFailure || !strings.Contains(audits[0].Reason, "class=test") || !strings.Contains(audits[0].Reason, "action=notify_owner") {
		t.Fatalf("audit = %+v", audits[0])
	}

	// Raw CI log must not leak into pr_watch_events.
	evs, _ := r.db.ListPRWatchEvents(w.ID, 0)
	for _, ev := range evs {
		if strings.Contains(ev.Payload, "something_test.go") {
			t.Fatalf("raw log leaked into pr_watch_events: %s", ev.Payload)
		}
	}
}

func TestPRWatch_RunnerLostAndSetupStep_ClassifyAsInfra(t *testing.T) {
	r, rf := newRerunRig(t)
	r.watch(14)

	// Case 1: runner lost (job concluded failure with no failed step).
	rf.jobsByRun[2001] = []forge.WorkflowJob{
		{
			ID:         3001,
			Name:       "build",
			Status:     "completed",
			Conclusion: "failure",
			Steps: []forge.WorkflowStep{
				{Number: 1, Name: "Set up job", Status: "completed", Conclusion: "success"},
			},
		},
	}
	r.f.open = []forge.PR{pr(14, "sha-lost", forge.ChecksFailure, 1)}
	r.f.details = forge.PRDetails{
		Checks: forge.DetailChecks{
			Items: []forge.CheckItem{
				{ID: "run:2001:job:3001", Name: "build", State: forge.CheckFailure, Status: "COMPLETED", Conclusion: "FAILURE"},
			},
		},
	}
	r.tick(0)
	if got := rf.rerunIDs(); len(got) != 1 || got[0] != 2001 {
		t.Fatalf("runner lost reruns = %v, want [2001]", got)
	}

	// Case 2: setup step failed on a new head -> classified as infra.
	rf.jobsByRun[2002] = []forge.WorkflowJob{
		{
			ID:         3002,
			Name:       "unit",
			Status:     "completed",
			Conclusion: "failure",
			Steps: []forge.WorkflowStep{
				{Number: 1, Name: "Run actions/checkout@v4", Status: "completed", Conclusion: "failure"},
			},
		},
	}
	r.f.open = []forge.PR{pr(14, "sha-setup", forge.ChecksFailure, 1)}
	r.f.details = forge.PRDetails{
		Checks: forge.DetailChecks{
			Items: []forge.CheckItem{
				{ID: "run:2002:job:3002", Name: "unit", State: forge.CheckFailure, Status: "COMPLETED", Conclusion: "FAILURE"},
			},
		},
	}
	r.tick(6 * time.Minute)
	if got := rf.rerunIDs(); len(got) != 2 || got[1] != 2002 {
		t.Fatalf("setup step reruns = %v, want [2001 2002]", got)
	}
}
