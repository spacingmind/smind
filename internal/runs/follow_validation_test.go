package runs

import (
	"context"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/taskrunner"
	"github.com/spacingmind/smind/internal/workspace"
)

const testSHA = "0123456789abcdef0123456789abcdef01234567"

// startValidator mimics validationSeat.request: a validator task under lead with
// a bound validation row and a run whose reply chat is requesterChat. withVerdict
// writes the verdict before the run starts (the validator submits it mid-run).
func (e *notifyEnv) startValidator(t *testing.T, lead store.Task, requesterChat int64) (store.Task, store.Validation, string) {
	t.Helper()
	rec, err := e.st.InsertValidationContract(lead.ID, "sha", "{}", "", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	val, err := e.st.InsertValidation(store.Validation{TaskID: lead.ID, ContractID: rec.ID, CommitSHA: testSHA, ValidatorProfile: "v"}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	vt, err := e.wm.CreateTask(lead.WorkspaceID, nil, "validate", workspace.WithParentTask(lead.ID))
	if err != nil {
		t.Fatal(err)
	}
	if err := e.st.SetValidationValidatorTask(val.ID, vt.ID, "/scratch"); err != nil {
		t.Fatal(err)
	}
	if err := e.st.SetValidationVerdict(val.ID, `{"status":"pass"}`, "pass", false, time.Now()); err != nil {
		t.Fatal(err)
	}
	runID, err := e.reg.Start(context.Background(), e.wm, e.runner, vt.ID, e.chatOf(t, vt.ID), taskrunner.ProviderGLM, "validate",
		taskrunner.PermissionSettings{}, "", WithOrigin(store.ChatQueueSourceAgent), WithReplyChat(requesterChat), WithNotifyOnFinish(requesterChat != 0))
	if err != nil {
		t.Fatal(err)
	}
	waitForStatus(t, e.reg, runID, StatusDone, 10*time.Second)
	evalFollows(t, e.reg, vt.ID)
	return vt, val, runID
}

func (e *notifyEnv) newRoot(t *testing.T, title string) (store.Task, int64) {
	t.Helper()
	task, err := e.wm.CreateTask(e.task.WorkspaceID, nil, title)
	if err != nil {
		t.Fatal(err)
	}
	return task, e.chatOf(t, task.ID)
}

// The requester A (not the lead) follows the validator with origin=validation.
func TestValidationRequest_RequesterFollowsValidator(t *testing.T) {
	e := newNotifyEnv(t)
	lead := e.newChild(t, e.task.ID, "L")
	vt, _, _ := e.startValidator(t, lead, e.parentChat.ID)
	all, err := e.st.ListFollowsOfFollower(e.task.ID)
	if err != nil {
		t.Fatal(err)
	}
	var fs []store.Follow
	for _, f := range all {
		if f.TargetTaskID == vt.ID {
			fs = append(fs, f)
		}
	}
	if len(fs) != 1 || fs[0].Origin != store.FollowOriginValidation || fs[0].Kinds != store.FollowKindRun {
		t.Fatalf("follows of requester on the validator = %+v, want one validation/run follow", fs)
	}
}

func TestValidationRequest_VerdictNoticeCarriesVerdictAndCommit(t *testing.T) {
	e := newNotifyEnv(t)
	e.reg.SetValidationMergeReady(func(store.Validation) bool { return true })
	aChat := e.parentChat.ID
	lead := e.newChild(t, e.task.ID, "L")
	_, val, _ := e.startValidator(t, lead, aChat)
	waitUntil(t, "requester heard the verdict", func() bool { return len(e.events(t, aChat)) == 1 })
	p := e.events(t, aChat)[0].Prompt
	for _, want := range []string{"validation #" + strconv.FormatInt(val.ID, 10), "pass", testSHA[:7], "merge-ready"} {
		if !strings.Contains(p, want) {
			t.Fatalf("notice = %q, missing %q", p, want)
		}
	}
	if strings.Contains(p, "not merge-ready") {
		t.Fatalf("notice = %q, want merge-ready", p)
	}
}

// A == L: the standing parent follow already tells the lead; no second follow.
func TestValidationRequest_LeadSelfRequest_NoDuplicateFollow(t *testing.T) {
	e := newNotifyEnv(t)
	lead := e.child
	e.childRun(t, lead.ID, StatusDone)
	leadChat := e.chatOf(t, lead.ID)
	vt, _, _ := e.startValidator(t, lead, leadChat)
	fs, err := e.st.ListFollowsOfFollower(lead.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(fs) != 1 || fs[0].Origin != store.FollowOriginParent || fs[0].TargetTaskID != vt.ID {
		t.Fatalf("follows of the lead = %+v, want only the standing parent follow", fs)
	}
	waitUntil(t, "lead heard the verdict", func() bool { return len(e.events(t, leadChat)) == 1 })
	time.Sleep(100 * time.Millisecond)
	if n := len(e.events(t, leadChat)); n != 1 {
		t.Fatalf("notices = %d, want exactly 1", n)
	}
}

func TestValidationRequest_ReplayEnqueuesOnce(t *testing.T) {
	e := newNotifyEnv(t)
	e.reg.SetNotifyDebounce(time.Hour)
	a, aChat := e.task, e.parentChat.ID
	lead := e.newChild(t, e.task.ID, "L")
	vt, _, runID := e.startValidator(t, lead, aChat)
	waitUntil(t, "first notice", func() bool { return len(e.events(t, aChat)) == 1 })
	if _, err := e.st.DB().Exec(`UPDATE event_consumers SET cursor = 0 WHERE name = ?`, FollowConsumerName); err != nil {
		t.Fatal(err)
	}
	e.st.SetEventWake(nil)
	d := attachFollowDispatcher(t, e.st, e.reg)
	if _, err := d.DispatchOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	e.reg.FollowConsumer().Sweep(context.Background())
	evalFollows(t, e.reg, vt.ID)
	if n := len(e.events(t, aChat)); n != 1 {
		t.Fatalf("after replay + sweep: %d notices, want 1", n)
	}
	if n := e.noticeCount(t, a.ID, runID, store.NoticeQueued); n != 1 {
		t.Fatalf("queued notice rows = %d, want 1", n)
	}
}

// An archived requester gets no follow and no wake; archiving either side cancels.
func TestValidationRequest_ArchivedRequester_NotWoken(t *testing.T) {
	e := newNotifyEnv(t)
	a, aChat := e.newRoot(t, "A")
	if _, err := e.st.ArchiveTask(a.ID); err != nil {
		t.Fatal(err)
	}
	lead := e.newChild(t, e.task.ID, "L")
	_, _, _ = e.startValidator(t, lead, aChat)
	time.Sleep(100 * time.Millisecond)
	if n := len(e.events(t, aChat)); n != 0 {
		t.Fatalf("archived requester got %d notices, want 0", n)
	}
	if fs, _ := e.st.ListFollowsOfFollower(a.ID); len(fs) != 0 {
		t.Fatalf("archived requester follows = %+v, want none", fs)
	}

	// Archiving the validator (target) cancels a live validation follow.
	b, bChat := e.newRoot(t, "B")
	lead2 := e.newChild(t, e.task.ID, "L2")
	vt, _, _ := e.startValidator(t, lead2, bChat)
	if _, err := e.st.ArchiveTask(vt.ID); err != nil {
		t.Fatal(err)
	}
	fs, _ := e.st.ListFollowsOfFollower(b.ID)
	for _, f := range fs {
		if f.State != store.FollowCancelled && f.State != store.FollowSettled {
			t.Fatalf("follow after archive = %s, want cancelled/settled", f.State)
		}
	}
}
