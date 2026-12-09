package inbox

import (
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/runs"
	"github.com/spacingmind/smind/internal/runs/failure"
	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/taskrunner"
	"github.com/spacingmind/smind/internal/validation"
)

type fx struct {
	svc               *Service
	perms             []runs.PendingPermission
	questions         []runs.PendingQuestion
	resolvedQuestions []runs.ResolvedQuestion
	views             []validation.View
	reviews           []Review
	stall             map[int64]time.Time
	pairs             []HostPair
	issues            []HostLinkIssue
	failed            []FailedRun
	now               time.Time
}

func newFx(t *testing.T) *fx {
	t.Helper()
	db, err := store.Open(filepath.Join(t.TempDir(), "smind.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	f := &fx{now: time.Date(2026, 10, 27, 12, 0, 0, 0, time.UTC), stall: map[int64]time.Time{}}
	f.svc = &Service{DB: db,
		Permissions:       func() []runs.PendingPermission { return f.perms },
		Questions:         func() []runs.PendingQuestion { return f.questions },
		ResolvedQuestions: func() []runs.ResolvedQuestion { return f.resolvedQuestions },
		Validations:       func() ([]validation.View, error) { return f.views, nil },
		Reviews:           func() ([]Review, error) { return f.reviews, nil },
		Stalls:            func() map[int64]time.Time { return f.stall },
		HostPairs:         func() []HostPair { return f.pairs },
		FailedRuns:        func() []FailedRun { return f.failed },
		HostLinkIssues: func() []HostLinkIssue {
			return f.issues
		},
		TaskTitle: func(id int64) string { return "task " + string(rune('A'+id)) },
		Now:       func() time.Time { return f.now }, noCache: true}
	return f
}

func verdict(id, task int64, status string, ready, stale bool) validation.View {
	fin := time.Date(2026, 10, 27, 11, 0, 0, 0, time.UTC)
	return validation.View{ID: id, TaskID: task, Status: status, MergeReady: ready, Stale: stale, CreatedAt: fin, FinishedAt: &fin,
		Verdict: &validation.Verdict{Status: status, BlockedReason: "no_browser"}}
}

func perm(req string, d *taskrunner.PermissionDetail) runs.PendingPermission {
	return runs.PendingPermission{RunID: "r1", TaskID: 1, ChatID: 1, RequestID: req, Summary: "Run `curl http://secret`", Detail: d}
}

func question(req string, texts ...string) runs.PendingQuestion {
	qs := make([]taskrunner.Question, 0, len(texts))
	for i, text := range texts {
		qs = append(qs, taskrunner.Question{ID: fmt.Sprintf("q%d", i+1), Text: text, Kind: taskrunner.QuestionSingle})
	}
	return runs.PendingQuestion{RunID: "r1", TaskID: 1, ChatID: 1, RequestID: req,
		Request: taskrunner.QuestionRequest{Source: "claude", Questions: qs}}
}

func review(id, task int64, verdict string) Review {
	return Review{ID: id, TaskID: task, Verdict: verdict, Status: "done", HeadSHA: "abc1234deadbeef",
		CreatedAt: time.Date(2026, 10, 27, 11, 30, 0, 0, time.UTC)}
}

func keysOf(items []Item) string {
	var k []string
	for _, it := range items {
		k = append(k, it.Key)
	}
	return strings.Join(k, ",")
}

func TestInboxList_DerivesPermissionVerdictStall(t *testing.T) {
	f := newFx(t)
	f.perms = []runs.PendingPermission{perm("q1", &taskrunner.PermissionDetail{Kind: "write", Path: "a.go"})}
	f.views = []validation.View{verdict(7, 2, "pass", true, false), verdict(8, 3, "fail", false, false)}
	f.stall[4] = time.Date(2026, 10, 27, 10, 0, 0, 0, time.UTC)
	items, err := f.svc.List(Filter{})
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 4 {
		t.Fatalf("items = %s", keysOf(items))
	}
	if items[0].Kind != KindPermission || items[0].Attention != "high" {
		t.Fatalf("a permission must lead: %+v", items[0])
	}
	got := map[string]Item{}
	for _, it := range items {
		got[it.Key] = it
		if it.State != StateNew {
			t.Errorf("%s state = %s", it.Key, it.State)
		}
	}
	if got["verdict:7"].Attention != "normal" || got["verdict:8"].Attention != "high" || got["stall:4:"+itoa(f.stall[4].Unix())].Kind != KindStall {
		t.Fatalf("items = %+v", got)
	}
	if got["verdict:7"].Links.ValidationID != 7 || got["perm:q1"].Links.PermissionRequestID != "q1" {
		t.Fatalf("links = %+v", got)
	}
	if byKind, _ := f.svc.List(Filter{Kinds: []string{KindStall}}); len(byKind) != 1 {
		t.Fatalf("kind filter = %v", keysOf(byKind))
	}
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }

func TestInboxList_StaleVerdictDropsOut(t *testing.T) {
	f := newFx(t)
	f.views = []validation.View{
		verdict(1, 1, "pass", false, true),  // stale pass
		verdict(2, 2, "fail", false, true),  // stale fail
		verdict(3, 3, "pass", false, false), // a pass that is not merge-ready and not stale (e.g. superseded)
		{ID: 4, TaskID: 4, Status: "running"},
	}
	if items, _ := f.svc.List(Filter{}); len(items) != 0 {
		t.Fatalf("stale/not-ready/running validations must not be inbox items: %s", keysOf(items))
	}
	sv := verdict(5, 5, "pass", false, false)
	sv.ScopeViolation = true
	f.views = []validation.View{sv}
	items, _ := f.svc.List(Filter{})
	if len(items) != 1 || !strings.Contains(items[0].Summary, "worktree") || items[0].Attention != "high" {
		t.Fatalf("a scope violation needs a decision: %+v", items)
	}
}

func TestInboxList_DerivesReviewKind(t *testing.T) {
	f := newFx(t)
	f.reviews = []Review{review(11, 2, "ACCEPTED"), review(12, 3, "CHANGES"), review(13, 4, "BLOCKED")}
	items, err := f.svc.List(Filter{})
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 3 {
		t.Fatalf("items = %s", keysOf(items))
	}
	got := map[string]Item{}
	for _, it := range items {
		got[it.Key] = it
		if it.Kind != KindReview {
			t.Errorf("%s kind = %s", it.Key, it.Kind)
		}
	}
	if got["review:11"].Attention != "normal" || got["review:12"].Attention != "normal" || got["review:13"].Attention != "high" {
		t.Fatalf("only BLOCKED is high: %+v", got)
	}
	if got["review:11"].Summary != "At abc1234" {
		t.Fatalf("summary = %q", got["review:11"].Summary)
	}
	if got["review:11"].TaskID != 2 || got["review:11"].Links.TaskID != 2 || got["review:11"].Links.ReviewID != 11 {
		t.Fatalf("links = %+v", got["review:11"])
	}
	if byKind, _ := f.svc.List(Filter{Kinds: []string{KindReview}}); len(byKind) != 3 {
		t.Fatalf("kind filter = %v", keysOf(byKind))
	}
}

func TestInboxList_ReviewReplacesVerdictRow(t *testing.T) {
	f := newFx(t)
	f.views = []validation.View{verdict(7, 2, "pass", true, false), verdict(8, 3, "pass", true, false)}
	f.reviews = []Review{review(21, 2, "ACCEPTED")}
	items, err := f.svc.List(Filter{})
	if err != nil {
		t.Fatal(err)
	}
	if keysOf(items) != "review:21,verdict:8" {
		t.Fatalf("keys = %q", keysOf(items))
	}
	n := 0
	for _, it := range items {
		if it.TaskID == 2 {
			n++
			if it.Kind != KindReview {
				t.Errorf("task 2 item kind = %s", it.Kind)
			}
		}
	}
	if n != 1 {
		t.Fatalf("task 2 has %d items, want exactly the review", n)
	}
}

func TestInboxList_StaleReviewDropsOut(t *testing.T) {
	f := newFx(t)
	f.views = []validation.View{verdict(7, 2, "pass", true, false)}
	r := review(21, 2, "ACCEPTED")
	r.Stale = "head moved"
	f.reviews = []Review{r}
	items, err := f.svc.List(Filter{})
	if err != nil {
		t.Fatal(err)
	}
	if keysOf(items) != "verdict:7" {
		t.Fatalf("a stale review must leave the task's verdict row listed: %q", keysOf(items))
	}
}

// TestInboxList_ReviewSummaryRedacted: the summary is only the PR, the
// first seven head chars and the failing gate ids, clipped to MaxSummary.
func TestInboxList_ReviewSummaryRedacted(t *testing.T) {
	f := newFx(t)
	f.reviews = []Review{{ID: 1, TaskID: 1, Verdict: "CHANGES", Status: "done", HeadSHA: "abc",
		FailingGates: []string{strings.Repeat("x", 300)}, CreatedAt: f.now}}
	items, _ := f.svc.List(Filter{})
	if len(items) != 1 {
		t.Fatalf("items = %s", keysOf(items))
	}
	s := items[0].Summary
	if rest := strings.TrimPrefix(s, "At abc: failing "); strings.Trim(rest, "x…") != "" {
		t.Fatalf("summary carries more than the head and gate ids: %q", s)
	}
	if len([]rune(s)) > MaxSummary {
		t.Fatalf("summary = %d runes, at most %d", len([]rune(s)), MaxSummary)
	}
}

// TestInboxList_ReviewSummaryCarriesPRNumber: the summary names the PR when
// the review has one, between the verdict and the head.
func TestInboxList_ReviewSummaryCarriesPRNumber(t *testing.T) {
	f := newFx(t)
	r := review(31, 2, "ACCEPTED")
	r.PRNumber = 12
	r.FailingGates = []string{"ci"}
	f.reviews = []Review{r}
	items, _ := f.svc.List(Filter{})
	if len(items) != 1 {
		t.Fatalf("items = %s", keysOf(items))
	}
	if want := "PR #12 at abc1234: failing ci"; items[0].Summary != want {
		t.Fatalf("summary = %q, want %q", items[0].Summary, want)
	}
	f.reviews = []Review{review(32, 2, "ACCEPTED")}
	items, _ = f.svc.List(Filter{})
	if items[0].Summary != "At abc1234" {
		t.Fatalf("summary = %q, want the shape without a PR", items[0].Summary)
	}
}

// TestInboxList_ReviewSummaryHasNoVerdictPrefix: the row's chip already shows
// the verdict, so the summary carries only the PR, the head and the failing
// gates — and "Review finished" when it carries none of them.
func TestInboxList_ReviewSummaryHasNoVerdictPrefix(t *testing.T) {
	f := newFx(t)
	r := review(41, 2, "ACCEPTED")
	r.PRNumber = 812
	f.reviews = []Review{r}
	items, _ := f.svc.List(Filter{})
	if want := "PR #812 at abc1234"; items[0].Summary != want {
		t.Fatalf("summary = %q, want %q", items[0].Summary, want)
	}
	r.FailingGates = []string{"scope", "ci"}
	f.reviews = []Review{r}
	items, _ = f.svc.List(Filter{})
	if want := "PR #812 at abc1234: failing scope, ci"; items[0].Summary != want {
		t.Fatalf("summary = %q, want %q", items[0].Summary, want)
	}
	f.reviews = []Review{review(42, 2, "CHANGES")}
	items, _ = f.svc.List(Filter{})
	if want := "At abc1234"; items[0].Summary != want {
		t.Fatalf("summary = %q, want %q (a leading head is capitalised)", items[0].Summary, want)
	}
	f.reviews = []Review{{ID: 43, TaskID: 2, Verdict: "ACCEPTED", Status: "done", CreatedAt: f.now}}
	items, _ = f.svc.List(Filter{})
	if want := "Review finished"; items[0].Summary != want {
		t.Fatalf("summary = %q, want %q", items[0].Summary, want)
	}
}

// TestInboxList_PolicyAllowedDeniedNotListed documents that only pending
// permissions derive: a request the policy already resolved (allowed or
// denied) is no longer pending, so it never reaches the source and never
// becomes an item.
func TestInboxList_PolicyAllowedDeniedNotListed(t *testing.T) {
	f := newFx(t)
	f.perms = []runs.PendingPermission{perm("pending-1", nil)}
	items, err := f.svc.List(Filter{})
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, it := range items {
		if it.Kind == KindPermission {
			n++
			if it.Key != "perm:pending-1" {
				t.Errorf("a resolved request must not be listed: %s", it.Key)
			}
		}
	}
	if n != 1 {
		t.Fatalf("permission items = %d of %s, want only the pending one", n, keysOf(items))
	}
}

func TestInboxList_RedactsPermissionSummary(t *testing.T) {
	f := newFx(t)
	f.perms = []runs.PendingPermission{
		perm("a", &taskrunner.PermissionDetail{Kind: "execute", Command: "curl -H 'Authorization: Bearer SECRET' https://x"}),
		perm("b", &taskrunner.PermissionDetail{Kind: "write", Path: strings.Repeat("d/", 100) + "f.go"}),
		perm("c", nil),
	}
	items, _ := f.svc.List(Filter{})
	for _, it := range items {
		if strings.Contains(it.Summary, "SECRET") || strings.Contains(it.Summary, "curl") {
			t.Fatalf("command text leaked into the summary: %q", it.Summary)
		}
		if len([]rune(it.Summary)) > MaxSummary {
			t.Fatalf("summary too long: %d", len([]rune(it.Summary)))
		}
	}
	if s := PermissionSummary(&taskrunner.PermissionDetail{Kind: "execute"}); s != "Run a command" {
		t.Fatalf("summary = %q", s)
	}
}

// TestInbox_PermissionSummaryShowsStewardSkip (#1349): a pending ask the
// Steward skipped carries the reason on its detail, and the Inbox item shows it.
func TestInbox_PermissionSummaryShowsStewardSkip(t *testing.T) {
	f := newFx(t)
	f.perms = []runs.PendingPermission{perm("s1", &taskrunner.PermissionDetail{
		Kind: "execute",
		Policy: &taskrunner.PolicyInfo{
			RuleID: runs.StewardSkipRuleID, Action: "ask",
			Why: "outside the Steward's scope: segment 0 (curl https://example.com): curl is network, host or infra: the Human decides",
		},
	})}
	items, err := f.svc.List(Filter{Kinds: []string{KindPermission}})
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 {
		t.Fatalf("permission items = %s, want one", keysOf(items))
	}
	s := items[0].Summary
	if !strings.Contains(s, "Steward skipped:") || !strings.Contains(s, "segment 0 (curl") {
		t.Fatalf("summary = %q, want the skip reason", s)
	}
	if len([]rune(s)) > MaxSummary {
		t.Fatalf("summary = %d runes, over %d", len([]rune(s)), MaxSummary)
	}
}

func TestInboxState_GCWhenKeyGone(t *testing.T) {
	f := newFx(t)
	f.views = []validation.View{verdict(1, 1, "fail", false, false)}
	if err := f.svc.Resolve([]string{"verdict:1"}, "local"); err != nil {
		t.Fatal(err)
	}
	if st, _ := f.svc.DB.ListInboxStates(); len(st) != 1 {
		t.Fatalf("states = %v", st)
	}
	f.views = nil // the item no longer derives
	if _, err := f.svc.List(Filter{}); err != nil {
		t.Fatal(err)
	}
	if st, _ := f.svc.DB.ListInboxStates(); len(st) != 0 {
		t.Fatalf("a state row must be garbage-collected once its key is gone: %v", st)
	}
}

func TestInboxResolve_HidesUntilDerivedKeyChanges(t *testing.T) {
	f := newFx(t)
	f.stall[4] = time.Unix(1000, 0)
	key := "stall:4:1000"
	if err := f.svc.Resolve([]string{key}, "local"); err != nil {
		t.Fatal(err)
	}
	if items, _ := f.svc.List(Filter{}); len(items) != 0 {
		t.Fatalf("resolved items are hidden: %s", keysOf(items))
	}
	if items, _ := f.svc.List(Filter{States: []string{StateResolved}}); len(items) != 1 {
		t.Fatalf("resolved filter = %s", keysOf(items))
	}
	f.stall[4] = time.Unix(2000, 0) // a new stall episode has a new key
	if items, _ := f.svc.List(Filter{}); len(items) != 1 || items[0].Key != "stall:4:2000" {
		t.Fatalf("a new episode must show up: %s", keysOf(items))
	}
}

func TestInboxSnooze_Max24h(t *testing.T) {
	f := newFx(t)
	f.stall[4] = time.Unix(1000, 0)
	key := "stall:4:1000"
	if err := f.svc.Snooze([]string{key}, f.now.Add(25*time.Hour), "local"); !errors.Is(err, ErrNotAllowed) {
		t.Fatalf("25h snooze err = %v", err)
	}
	if err := f.svc.Snooze([]string{key}, f.now.Add(-time.Minute), "local"); !errors.Is(err, ErrNotAllowed) {
		t.Fatalf("past snooze err = %v", err)
	}
	if err := f.svc.Snooze([]string{key}, f.now.Add(time.Hour), "local"); err != nil {
		t.Fatal(err)
	}
	if items, _ := f.svc.List(Filter{}); len(items) != 0 {
		t.Fatalf("a snoozed item is hidden: %s", keysOf(items))
	}
	if c, _ := f.svc.Count(); c.Total != 0 || c.Unseen != 0 {
		t.Fatalf("a snoozed item is not counted: %+v", c)
	}
	f.now = f.now.Add(2 * time.Hour) // the snooze expired
	items, _ := f.svc.List(Filter{})
	if len(items) != 1 || items[0].State != StateNew {
		t.Fatalf("an expired snooze reads as new again: %+v", items)
	}
}

func TestInboxSnooze_RefusedForPermission(t *testing.T) {
	f := newFx(t)
	f.perms = []runs.PendingPermission{perm("q1", nil)}
	if err := f.svc.Snooze([]string{"perm:q1"}, f.now.Add(time.Hour), "local"); !errors.Is(err, ErrNotAllowed) {
		t.Fatalf("snoozing a permission must be refused: %v", err)
	}
	if err := f.svc.Resolve([]string{"perm:q1"}, "local"); !errors.Is(err, ErrNotAllowed) {
		t.Fatalf("resolving a permission must be refused: %v", err)
	}
	if st, _ := f.svc.DB.ListInboxStates(); len(st) != 0 {
		t.Fatalf("a refused action stored something: %v", st)
	}
}

func TestInboxCount_PermissionAlwaysCounted(t *testing.T) {
	f := newFx(t)
	f.perms = []runs.PendingPermission{perm("q1", nil)}
	f.views = []validation.View{verdict(1, 1, "fail", false, false)}
	if err := f.svc.MarkSeen([]string{"perm:q1", "verdict:1"}, "local"); err != nil {
		t.Fatal(err)
	}
	c, err := f.svc.Count()
	if err != nil {
		t.Fatal(err)
	}
	if c.Total != 2 || c.Unseen != 1 || c.ByKind[KindPermission] != 1 || c.ByKind[KindVerdict] != 1 {
		t.Fatalf("a seen permission still counts as unseen, a seen verdict does not: %+v", c)
	}
}

// TestInbox_QuestionItemDerivedFromPending: a pending question derives one
// high-attention item keyed by its request id, and it leaves the list the
// moment the question is no longer pending -- exactly like a permission.
func TestInbox_QuestionItemDerivedFromPending(t *testing.T) {
	f := newFx(t)
	f.questions = []runs.PendingQuestion{question("qr1", "Which provider should this run use?")}
	items, err := f.svc.List(Filter{})
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 {
		t.Fatalf("items = %s", keysOf(items))
	}
	it := items[0]
	if it.Key != "ques:qr1" || it.Kind != KindQuestion || it.Attention != "high" || it.State != StateNew {
		t.Fatalf("item = %+v", it)
	}
	if it.TaskID != 1 || it.Title != "task B" {
		t.Fatalf("item task/title = %d/%q", it.TaskID, it.Title)
	}
	if it.Links.QuestionRequestID != "qr1" || it.Links.RunID != "r1" || it.Links.PermissionRequestID != "" {
		t.Fatalf("links = %+v", it.Links)
	}
	if !it.CreatedAt.Equal(f.now) {
		t.Fatalf("createdAt = %v, want the firstSeen time", it.CreatedAt)
	}
	f.questions = nil // answered: no longer pending
	items, _ = f.svc.List(Filter{})
	if len(items) != 0 {
		t.Fatalf("a resolved question must leave the list: %s", keysOf(items))
	}
}

func TestInbox_QuestionResolvedRowKeptWithTimestamp(t *testing.T) {
	f := newFx(t)
	q1 := question("qr1", "Which provider should this run use?")
	q2 := question("qr2", "Proceed with deploy?")
	f.questions = []runs.PendingQuestion{q1}

	if active, err := f.svc.List(Filter{}); err != nil || len(active) != 1 || active[0].Key != "ques:qr1" {
		t.Fatalf("while pending active = %+v, err = %v", active, err)
	}

	timeoutAt := f.now.Add(5 * time.Minute)
	answeredAt := f.now.Add(7 * time.Minute)
	f.questions = nil
	f.resolvedQuestions = []runs.ResolvedQuestion{
		{
			RunID: "r1", TaskID: 1, ChatID: 1, RequestID: "qr1",
			Request: &q1.Request, Resolution: taskrunner.QuestionResolvedTimeout, ResolvedAt: timeoutAt,
		},
		// Duplicate entry for qr1 must still produce only ONE row.
		{
			RunID: "r1", TaskID: 1, ChatID: 1, RequestID: "qr1",
			Request: &q1.Request, Resolution: taskrunner.QuestionResolvedTimeout, ResolvedAt: timeoutAt,
		},
		{
			RunID: "r1", TaskID: 1, ChatID: 1, RequestID: "qr2",
			Request: &q2.Request, Resolution: taskrunner.QuestionResolvedByHuman, ResolvedAt: answeredAt,
		},
	}

	if active, err := f.svc.List(Filter{}); err != nil || len(active) != 0 {
		t.Fatalf("resolved questions must not stay in default active list: %+v err=%v", active, err)
	}
	if c, err := f.svc.Count(); err != nil || c.Total != 0 || c.Unseen != 0 {
		t.Fatalf("resolved questions must not increment unseen/total count: %+v err=%v", c, err)
	}

	resolved, err := f.svc.List(Filter{States: []string{StateResolved}})
	if err != nil {
		t.Fatal(err)
	}
	if len(resolved) != 2 {
		t.Fatalf("resolved rows = %d (%s), want exactly 2", len(resolved), keysOf(resolved))
	}
	byKey := map[string]Item{}
	for _, it := range resolved {
		byKey[it.Key] = it
	}
	r1 := byKey["ques:qr1"]
	if r1.Kind != KindQuestion || r1.State != StateResolved || r1.Resolution != string(taskrunner.QuestionResolvedTimeout) || !r1.CreatedAt.Equal(timeoutAt) {
		t.Fatalf("timed-out row = %+v, want StateResolved resolution=timeout CreatedAt=%v", r1, timeoutAt)
	}
	if r1.Links.QuestionRequestID != "qr1" || r1.Links.RunID != "r1" || !strings.Contains(r1.Summary, "Which provider") {
		t.Fatalf("timed-out row links/summary = %+v", r1)
	}
	r2 := byKey["ques:qr2"]
	if r2.Kind != KindQuestion || r2.State != StateResolved || r2.Resolution != string(taskrunner.QuestionResolvedByHuman) || !r2.CreatedAt.Equal(answeredAt) {
		t.Fatalf("human-resolved row = %+v, want StateResolved resolution=human CreatedAt=%v", r2, answeredAt)
	}
}

// TestInbox_QuestionCannotBeSnoozedOrResolved mirrors the permission rule:
// a question is only ever answered, so both setters refuse it and store
// nothing.
func TestInbox_QuestionCannotBeSnoozedOrResolved(t *testing.T) {
	f := newFx(t)
	f.questions = []runs.PendingQuestion{question("qr1", "Proceed?")}
	if err := f.svc.Snooze([]string{"ques:qr1"}, f.now.Add(time.Hour), "local"); !errors.Is(err, ErrNotAllowed) {
		t.Fatalf("snoozing a question must be refused: %v", err)
	}
	if err := f.svc.Resolve([]string{"ques:qr1"}, "local"); !errors.Is(err, ErrNotAllowed) {
		t.Fatalf("resolving a question must be refused: %v", err)
	}
	if st, _ := f.svc.DB.ListInboxStates(); len(st) != 0 {
		t.Fatalf("a refused action stored something: %v", st)
	}
	if items, _ := f.svc.List(Filter{States: []string{StateSnoozed, StateResolved}}); len(items) != 0 {
		t.Fatalf("a question must never be hidden: %s", keysOf(items))
	}
}

// TestInbox_QuestionSummaryIsOneLineAndCapped: the summary is the first
// question's text with line breaks folded to spaces, never longer than
// MaxSummary runes.
func TestInbox_QuestionSummaryIsOneLineAndCapped(t *testing.T) {
	f := newFx(t)
	f.questions = []runs.PendingQuestion{question("qr1", "line one\nline two\n\nline three "+strings.Repeat("x", 300), "second question never shown")}
	items, _ := f.svc.List(Filter{})
	if len(items) != 1 {
		t.Fatalf("items = %s", keysOf(items))
	}
	s := items[0].Summary
	if strings.ContainsAny(s, "\n\r") {
		t.Fatalf("summary must be one line: %q", s)
	}
	if !strings.HasPrefix(s, "line one line two") || strings.Contains(s, "second question") {
		t.Fatalf("summary = %q, want the first question flattened", s)
	}
	if len([]rune(s)) > MaxSummary {
		t.Fatalf("summary = %d runes, at most %d", len([]rune(s)), MaxSummary)
	}
	if got := QuestionSummary(taskrunner.QuestionRequest{}); got != "An agent has a question" {
		t.Fatalf("empty request summary = %q", got)
	}
}

// TestInbox_QuestionCountedAsUnseen mirrors the permission rule: a seen
// question still counts as unseen -- it blocks a run until answered.
func TestInbox_QuestionCountedAsUnseen(t *testing.T) {
	f := newFx(t)
	f.questions = []runs.PendingQuestion{question("qr1", "Proceed?")}
	f.views = []validation.View{verdict(1, 1, "fail", false, false)}
	if err := f.svc.MarkSeen([]string{"ques:qr1", "verdict:1"}, "local"); err != nil {
		t.Fatal(err)
	}
	c, err := f.svc.Count()
	if err != nil {
		t.Fatal(err)
	}
	if c.Total != 2 || c.Unseen != 1 || c.ByKind[KindQuestion] != 1 {
		t.Fatalf("a seen question still counts as unseen, a seen verdict does not: %+v", c)
	}
}

func TestInboxState_UnknownKeyNotStored(t *testing.T) {
	f := newFx(t)
	if err := f.svc.Resolve([]string{"verdict:99"}, "local"); !errors.Is(err, ErrNotAllowed) {
		t.Fatalf("err = %v", err)
	}
	if err := f.svc.MarkSeen([]string{"verdict:99"}, "local"); err != nil {
		t.Fatalf("seen of an unknown key is a no-op, got %v", err)
	}
	if st, _ := f.svc.DB.ListInboxStates(); len(st) != 0 {
		t.Fatalf("stored states = %v", st)
	}
}

func TestInboxHostPairDerived(t *testing.T) {
	f := newFx(t)
	f.pairs = []HostPair{{HostID: "H1", Alias: "mac", Label: "Mac", Since: f.now.Add(-time.Minute)}}
	items, err := f.svc.List(Filter{})
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || items[0].Kind != KindHostPair || items[0].Key != "host_pair:H1" || items[0].Attention != "high" {
		t.Fatalf("items = %+v", items)
	}
	if items[0].Title != "mac" || items[0].Links.HostID != "H1" || items[0].TaskID != 0 {
		t.Fatalf("item = %+v", items[0])
	}
	if err := f.svc.Resolve([]string{"host_pair:H1"}, "t"); err != nil {
		t.Fatal(err)
	}
	if items, _ := f.svc.List(Filter{}); len(items) != 0 {
		t.Fatalf("a resolved pair must leave the list: %s", keysOf(items))
	}
}

func TestInboxHostDownOnlyAfterFiveMinutes(t *testing.T) {
	f := newFx(t)
	f.issues = []HostLinkIssue{{HostID: "H1", Alias: "mac", Kind: "down", Since: f.now.Add(-4*time.Minute - 59*time.Second)}}
	if items, _ := f.svc.List(Filter{}); len(items) != 0 {
		t.Fatalf("a link down under five minutes is not an inbox item: %s", keysOf(items))
	}
	f.issues[0].Since = f.now.Add(-5*time.Minute - time.Second)
	items, _ := f.svc.List(Filter{})
	if len(items) != 1 || items[0].Kind != KindHostDown || items[0].Attention != "normal" || items[0].Key != "host_down:H1:"+itoa(f.issues[0].Since.Unix()) {
		t.Fatalf("items = %+v", items)
	}
	before, _ := f.svc.Fingerprint()
	f.now = f.now.Add(time.Minute) // the outage ages; nothing a client renders may change
	after, _ := f.svc.Fingerprint()
	items, _ = f.svc.List(Filter{})
	if len(items) != 1 || items[0].Summary != "The link to this host is down" {
		t.Fatalf("items = %+v", items)
	}
	if before != after {
		t.Fatalf("fingerprint moved with the clock: %s != %s", before, after)
	}
}

func TestInboxHostRefusedHigh(t *testing.T) {
	f := newFx(t)
	f.issues = []HostLinkIssue{{HostID: "H1", Alias: "mac", Kind: "refused", Code: "fleet_version_unsupported",
		Guidance: "update smind on mac", Since: f.now.Add(-time.Minute)}}
	items, err := f.svc.List(Filter{})
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || items[0].Kind != KindHostRefused || items[0].Attention != "high" || items[0].Key != "host_refused:H1:fleet_version_unsupported" {
		t.Fatalf("items = %+v", items)
	}
	if items[0].Summary != "update smind on mac" {
		t.Fatalf("summary = %q", items[0].Summary)
	}
	f.issues[0].Guidance = ""
	items, _ = f.svc.List(Filter{})
	if len(items) != 1 || items[0].Summary != "The link was refused: fleet_version_unsupported" {
		t.Fatalf("summary without guidance = %+v", items)
	}
}

func TestInboxHostKindsAbsentWithoutSource(t *testing.T) {
	f := newFx(t)
	f.svc.HostPairs = nil
	f.svc.HostLinkIssues = nil
	items, err := f.svc.List(Filter{})
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 0 {
		t.Fatalf("items = %s", keysOf(items))
	}
	if c, _ := f.svc.Count(); c.Total != 0 {
		t.Fatalf("count = %+v", c)
	}
}

func TestInboxFingerprint_ChangesWithVisibleState(t *testing.T) {
	f := newFx(t)
	a, _ := f.svc.Fingerprint()
	f.stall[4] = time.Unix(1000, 0)
	b, _ := f.svc.Fingerprint()
	if a == b {
		t.Fatalf("a new item must change the fingerprint")
	}
	if err := f.svc.MarkSeen([]string{"stall:4:1000"}, "local"); err != nil {
		t.Fatal(err)
	}
	if c, _ := f.svc.Fingerprint(); c == b {
		t.Fatalf("a state change must change the fingerprint")
	}
	if d, _ := f.svc.Fingerprint(); d == "" {
		t.Fatal("empty")
	}
}

func failedRun(runID string, task int64, kind string, act *failure.Action) FailedRun {
	return FailedRun{RunID: runID, TaskID: task, Kind: kind, Action: act, FinishedAt: time.Date(2026, 11, 1, 9, 0, 0, 0, time.UTC)}
}

// TestDerive_RunFailedPerClass: each actionable failure class is an item with
// its action label as the summary; cli_exited and a transient run whose retry
// is queued are not.
func TestDerive_RunFailedPerClass(t *testing.T) {
	f := newFx(t)
	f.failed = []FailedRun{
		failedRun("r-auth", 1, failure.KindAuthExpired, &failure.Action{Kind: failure.ActionSignIn, Target: "settings:providers?provider=glm", Label: "Sign in again to glm"}),
		failedRun("r-model", 2, failure.KindModelNotInPlan, &failure.Action{Kind: failure.ActionPickModel, Label: "Pick another model"}),
		failedRun("r-plan", 3, failure.KindPlanWindowExhausted, &failure.Action{Kind: failure.ActionWaitUntil, Label: "Wait: 5h window resets 17:35"}),
		failedRun("r-res", 4, failure.KindRateLimited, &failure.Action{Kind: failure.ActionRetryNow, Label: "Retry"}),
		failedRun("r-t-spent", 5, failure.KindTransient429, &failure.Action{Kind: failure.ActionRetryNow, Label: "glm throttled briefly: retry"}),
		failedRun("r-t-retrying", 6, failure.KindTransient429, &failure.Action{Kind: failure.ActionAutoRetry, Label: "Retrying automatically (1 of 2)"}),
		failedRun("r-cli", 7, failure.KindCLIExited, &failure.Action{Kind: failure.ActionContinue, Label: "Continue the run"}),
	}
	items, err := f.svc.List(Filter{})
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]Item{}
	for _, it := range items {
		if it.Kind == KindRunFailed {
			got[it.Links.RunID] = it
		}
	}
	if len(got) != 5 {
		t.Fatalf("run_failed items = %v, want auth, model, plan, residual and spent-transient only", keysOf(items))
	}
	for run, att := range map[string]string{"r-auth": "high", "r-model": "high", "r-plan": "normal", "r-res": "normal", "r-t-spent": "normal"} {
		it, ok := got[run]
		if !ok || it.Attention != att || it.Key != "runfail:"+run || it.Links.TaskID == 0 || it.Summary == "" || it.Action == nil {
			t.Fatalf("%s item = %+v (ok %v), want attention %s, key runfail:%s, a summary and an action", run, it, ok, att, run)
		}
	}
	if got["r-auth"].Summary != "Sign in again to glm" || got["r-auth"].Action.Kind != failure.ActionSignIn {
		t.Fatalf("auth item = %+v", got["r-auth"])
	}
	for _, skip := range []string{"r-t-retrying", "r-cli"} {
		if _, ok := got[skip]; ok {
			t.Fatalf("%s must not be an inbox item", skip)
		}
	}
}

// TestDerive_RunFailedNewClasses: the three human-action classes are inbox
// items at high attention -- only a person can fix them.
func TestDerive_RunFailedNewClasses(t *testing.T) {
	f := newFx(t)
	f.failed = []FailedRun{
		failedRun("r-ctx", 1, failure.KindContextWindowExceeded, &failure.Action{Kind: failure.ActionNewChat, Label: "Start a fresh chat for this task"}),
		failedRun("r-budget", 2, failure.KindSessionBudgetExceeded, &failure.Action{Kind: failure.ActionRaiseBudget, Label: "Raise the session budget"}),
		failedRun("r-denials", 3, failure.KindTooManyDenials, &failure.Action{Kind: failure.ActionReviewPolicy, Label: "Review the permission policy"}),
	}
	items, err := f.svc.List(Filter{})
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]Item{}
	for _, it := range items {
		if it.Kind == KindRunFailed {
			got[it.Links.RunID] = it
		}
	}
	if len(got) != 3 {
		t.Fatalf("run_failed items = %v, want the three new classes", keysOf(items))
	}
	for run := range got {
		it := got[run]
		if it.Attention != "high" || it.Key != "runfail:"+run || it.Summary == "" || it.Action == nil {
			t.Fatalf("%s item = %+v, want attention high, key runfail:%s, a summary and an action", run, it, run)
		}
	}
}

// TestDerive_RunFailedResolvesOnLaterRun: the item is keyed by the failed run;
// once the source reports another run (or none), the key is gone.
func TestDerive_RunFailedResolvesOnLaterRun(t *testing.T) {
	f := newFx(t)
	f.failed = []FailedRun{failedRun("r1", 1, failure.KindAuthExpired, &failure.Action{Kind: failure.ActionSignIn, Label: "Sign in"})}
	items, _ := f.svc.List(Filter{})
	if keysOf(items) != "runfail:r1" {
		t.Fatalf("keys = %q", keysOf(items))
	}
	f.failed = nil
	items, _ = f.svc.List(Filter{})
	if len(items) != 0 {
		t.Fatalf("after a later run the item must vanish, got %q", keysOf(items))
	}
}

// TestDerive_RunFailedKeyStable: the same failed run gives the same key and
// created time on every read (the fingerprint must not churn).
func TestDerive_RunFailedKeyStable(t *testing.T) {
	f := newFx(t)
	f.failed = []FailedRun{failedRun("r1", 1, failure.KindModelNotInPlan, &failure.Action{Kind: failure.ActionPickModel, Label: "Pick another model"})}
	a, _ := f.svc.List(Filter{})
	f.now = f.now.Add(time.Hour)
	b, _ := f.svc.List(Filter{})
	if len(a) != 1 || len(b) != 1 || a[0].Key != b[0].Key || !a[0].CreatedAt.Equal(b[0].CreatedAt) || !a[0].CreatedAt.Equal(f.failed[0].FinishedAt) {
		t.Fatalf("a = %+v, b = %+v", a, b)
	}
}

// TestInbox_ReviewItemCarriesAxesAdditively (ADR-0054): a two-axis review's
// item carries one {axis, verdict, status} per pass and nothing else of the
// seat's; an ordinary review's item is exactly what it always was, with no
// "axes" key.
func TestInbox_ReviewItemCarriesAxesAdditively(t *testing.T) {
	f := newFx(t)
	two := review(31, 2, "CHANGES")
	two.Axes = []ItemAxis{{Axis: "standards", Verdict: "CHANGES", Status: "done"}, {Axis: "spec", Status: "skipped", Reason: "no_spec"}}
	f.reviews = []Review{two, review(32, 3, "ACCEPTED")}
	items, err := f.svc.List(Filter{})
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]Item{}
	for _, it := range items {
		got[it.Key] = it
	}
	if a := got["review:31"].Axes; len(a) != 2 || a[0] != two.Axes[0] || a[1] != two.Axes[1] {
		t.Fatalf("two-axis item axes = %+v", a)
	}
	raw, _ := json.Marshal(got["review:31"])
	if !strings.Contains(string(raw), `"axes":[{"axis":"standards","verdict":"CHANGES","status":"done"},{"axis":"spec","status":"skipped","reason":"no_spec"}]`) {
		t.Fatalf("two-axis item JSON = %s", raw)
	}
	single, _ := json.Marshal(got["review:32"])
	if strings.Contains(string(single), "axes") || got["review:32"].Axes != nil {
		t.Fatalf("a single-axis item carries axes: %s", single)
	}
	if got["review:31"].Summary != got["review:32"].Summary {
		t.Fatalf("axes changed the summary: %q vs %q", got["review:31"].Summary, got["review:32"].Summary)
	}
}

// TestInbox_ReviewSupersessionUnchanged: axes change nothing about which
// reviews are items: a two-axis review still replaces the task's verdict row
// and a stale one still drops out.
func TestInbox_ReviewSupersessionUnchanged(t *testing.T) {
	f := newFx(t)
	f.views = []validation.View{verdict(7, 2, "pass", true, false)}
	r := review(41, 2, "ACCEPTED")
	r.Axes = []ItemAxis{{Axis: "standards", Verdict: "ACCEPTED", Status: "done"}, {Axis: "spec", Verdict: "ACCEPTED", Status: "done"}}
	f.reviews = []Review{r}
	if items, _ := f.svc.List(Filter{}); keysOf(items) != "review:41" {
		t.Fatalf("keys = %q, want the review to replace the verdict row", keysOf(items))
	}
	r.Stale = "head moved"
	f.reviews = []Review{r}
	if items, _ := f.svc.List(Filter{}); keysOf(items) != "verdict:7" {
		t.Fatalf("keys = %q, want the stale two-axis review to drop out", keysOf(items))
	}
}

func TestValidationRecord_InboxCarriesValidatorProfile(t *testing.T) {
	f := newFx(t)
	v := verdict(7, 1, "pass", true, false)
	v.ValidatorProfile = "validator-codex"
	f.views = []validation.View{v}
	items, err := f.svc.List(Filter{})
	if err != nil || len(items) != 1 || items[0].ValidatorProfile != "validator-codex" {
		t.Fatalf("items=%+v err=%v", items, err)
	}
}

// Follow_RootTaskBlocked_ReachesInbox (#1246): a root task's blocked handoff,
// with no follower, is a high-attention handoff_blocked row.
func TestInboxList_RootTaskBlockedHandoff(t *testing.T) {
	f := newFx(t)
	at := time.Date(2026, 10, 27, 9, 0, 0, 0, time.UTC)
	f.svc.BlockedHandoffs = func() []BlockedHandoff {
		return []BlockedHandoff{{RunID: "r1", TaskID: 3, Outcome: "blocked", Summary: "needs a decision", SubmittedAt: at}}
	}
	items, err := f.svc.List(Filter{Kinds: []string{KindHandoffBlocked}})
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || items[0].Key != "handoff:r1" || items[0].Attention != "high" || items[0].Links.TaskID != 3 ||
		!strings.Contains(items[0].Summary, "blocked") || !strings.Contains(items[0].Summary, "needs a decision") {
		t.Fatalf("items = %+v", items)
	}
}

// TestInboxList_StewardDecisionDigest (#1334): every Steward Mode answer is a
// row the Human can read; a Steward failure is high attention.
func TestInboxList_StewardDecisionDigest(t *testing.T) {
	f := newFx(t)
	at := time.Date(2026, 12, 7, 9, 0, 0, 0, time.UTC)
	f.svc.StewardDecisions = func() []StewardDecision {
		return []StewardDecision{
			{RequestID: "q1", TaskID: 3, Decision: "allow", Target: "go test ./...", Reason: "inside the worktree", At: at},
			{RequestID: "q2", TaskID: 3, Decision: "error", Target: "make build", Reason: "seat down", At: at},
		}
	}
	items, err := f.svc.List(Filter{Kinds: []string{KindStewardDecision}})
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 2 {
		t.Fatalf("items = %+v", items)
	}
	by := map[string]Item{}
	for _, it := range items {
		by[it.Key] = it
	}
	if a := by["stwd:q1"]; a.Attention != "normal" || !strings.Contains(a.Summary, "Steward allow") || !strings.Contains(a.Summary, "go test ./...") {
		t.Fatalf("allow row = %+v", a)
	}
	if e := by["stwd:q2"]; e.Attention != "high" || !strings.Contains(e.Summary, "you were asked") {
		t.Fatalf("error row = %+v", e)
	}
}
