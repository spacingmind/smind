package wsapi

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/spacingmind/smind/internal/forge"
	"github.com/spacingmind/smind/internal/gitstate"
)

type fakeGitSvc struct {
	getPR    *forge.PR
	refPR    *forge.PR
	getErr   error
	refErr   error
	getCalls atomic.Int32
	refCalls atomic.Int32
}

func (f *fakeGitSvc) Get(taskID int64) (gitstate.TaskGit, error) {
	f.getCalls.Add(1)
	if f.getErr != nil {
		return gitstate.TaskGit{}, f.getErr
	}
	tg := gitstate.TaskGit{}
	tg.PR = f.getPR
	return tg, nil
}

func (f *fakeGitSvc) Refresh(taskID int64) (gitstate.TaskGit, error) {
	f.refCalls.Add(1)
	if f.refErr != nil {
		return gitstate.TaskGit{}, f.refErr
	}
	tg := gitstate.TaskGit{}
	tg.PR = f.refPR
	return tg, nil
}

type fakeCIForge struct {
	available bool
	repo      forge.Repo
	repoErr   error
}

func (f fakeCIForge) Available() bool { return f.available }

func (f fakeCIForge) Repo(_ context.Context, _ string) (forge.Repo, error) {
	if f.repoErr != nil {
		return forge.Repo{}, f.repoErr
	}
	return f.repo, nil
}

func newChecks(state string) *forge.Checks {
	return &forge.Checks{State: state}
}

func newPR(headSha string, checks *forge.Checks) *forge.PR {
	return &forge.PR{HeadSha: headSha, Checks: checks}
}

func wireGate(e *seatEnv, gitSvc gitStateService, f ciForge) {
	e.seat.ci = func(ctx context.Context, taskID int64, sha string) (string, bool, error) {
		return validationCIGate(ctx, gitSvc, f, e.db, taskID, sha)
	}
}

func TestValidationCIGate_CheckRunsGreen_NoStatuses_Accepts(t *testing.T) {
	t.Parallel()
	e := newSeatEnv(t)
	fake := &fakeGitSvc{refPR: newPR(e.head, newChecks("success"))}
	wireGate(e, fake, fakeCIForge{available: true})

	r, err := e.request(t, e.lead, map[string]any{"taskId": e.seatTask.ID})
	if err != nil {
		t.Fatalf("expected accept, got %v", err)
	}
	if r.ValidationID == 0 {
		t.Fatal("expected validation id")
	}
	if fake.refCalls.Load() != 1 {
		t.Fatalf("expected 1 Refresh call, got %d", fake.refCalls.Load())
	}
	e.stopValidator(t, r)
	e.waitDone(t, r.ValidationID)

	// Empty combined status (no check-runs/statuses) is "none", not "pending".
	emptyFake := &fakeGitSvc{refPR: newPR(e.head, nil)}
	got, hasRemote, err := validationCIGate(context.Background(), emptyFake, fakeCIForge{available: true}, nil, e.seatTask.ID, e.head)
	if err != nil {
		t.Fatalf("err = %v", err)
	}
	if !hasRemote {
		t.Fatal("expected hasRemote true")
	}
	if got != "none" {
		t.Fatalf("empty checks state = %q, want %q", got, "none")
	}
}

func TestValidationCIGate_CheckRunPending_Refuses(t *testing.T) {
	t.Parallel()
	e := newSeatEnv(t)
	fake := &fakeGitSvc{refPR: newPR(e.head, newChecks("pending"))}
	wireGate(e, fake, fakeCIForge{available: true})

	_, err := e.request(t, e.lead, map[string]any{"taskId": e.seatTask.ID})
	if err == nil {
		t.Fatal("expected refusal")
	}
	if !strings.Contains(err.Error(), "pending") {
		t.Fatalf("err = %v, want mention of pending", err)
	}
	if fake.refCalls.Load() != 1 {
		t.Fatalf("expected 1 Refresh call, got %d", fake.refCalls.Load())
	}
}

func TestValidationCIGate_StatusFailure_Refuses(t *testing.T) {
	t.Parallel()
	e := newSeatEnv(t)
	fake := &fakeGitSvc{refPR: newPR(e.head, newChecks("failure"))}
	wireGate(e, fake, fakeCIForge{available: true})

	_, err := e.request(t, e.lead, map[string]any{"taskId": e.seatTask.ID})
	if err == nil {
		t.Fatal("expected refusal")
	}
	if !strings.Contains(err.Error(), "failure") {
		t.Fatalf("err = %v, want mention of failure", err)
	}
	if fake.refCalls.Load() != 1 {
		t.Fatalf("expected 1 Refresh call, got %d", fake.refCalls.Load())
	}
}

func TestValidationCIGate_StaleCachedState_RefreshedBeforeGate(t *testing.T) {
	t.Parallel()
	e := newSeatEnv(t)
	fake := &fakeGitSvc{
		getPR: newPR(e.head, newChecks("pending")), // stale cached state
		refPR: newPR(e.head, newChecks("success")), // refreshed state
	}
	wireGate(e, fake, fakeCIForge{available: true})

	r, err := e.request(t, e.lead, map[string]any{"taskId": e.seatTask.ID})
	if err != nil {
		t.Fatalf("expected refreshed success to accept, got %v", err)
	}
	if r.ValidationID == 0 {
		t.Fatal("expected validation id")
	}
	if fake.refCalls.Load() != 1 {
		t.Fatalf("expected 1 Refresh call, got %d", fake.refCalls.Load())
	}
	if fake.getCalls.Load() != 0 {
		t.Fatalf("expected 0 Get calls, got %d", fake.getCalls.Load())
	}
	e.stopValidator(t, r)
	e.waitDone(t, r.ValidationID)
}

func TestValidationCIGate_RefreshError_NotSilentlyStale(t *testing.T) {
	t.Parallel()
	e := newSeatEnv(t)

	// Refresh fails while stale cached Get holds "success": gate must fail
	// closed with a clear error rather than silently accepting stale state.
	fake := &fakeGitSvc{
		getPR:  newPR(e.head, newChecks("success")),
		refErr: errors.New("gh api 503"),
	}
	wireGate(e, fake, fakeCIForge{available: true})

	_, err := e.request(t, e.lead, map[string]any{"taskId": e.seatTask.ID})
	if err == nil {
		t.Fatal("expected refusal on refresh error, got nil")
	}
	if !strings.Contains(err.Error(), "could not refresh CI state") {
		t.Fatalf("err = %v, want %q", err, "could not refresh CI state")
	}
	if fake.getCalls.Load() != 0 {
		t.Fatalf("expected 0 Get fallback calls, got %d", fake.getCalls.Load())
	}

	// Refresh succeeds but returns a stale cached PR snapshot (e.g. poller
	// hit rate limit / auth failure with an existing cached PR): must also
	// fail closed rather than trusting the stale snapshot.
	stalePR := newPR(e.head, newChecks("success"))
	stalePR.Stale = "rate_limited"
	staleFake := &fakeGitSvc{refPR: stalePR}
	wireGate(e, staleFake, fakeCIForge{available: true})

	_, err = e.request(t, e.lead, map[string]any{"taskId": e.seatTask.ID})
	if err == nil {
		t.Fatal("expected refusal on stale PR snapshot, got nil")
	}
	if !strings.Contains(err.Error(), "could not refresh CI state") {
		t.Fatalf("err = %v, want %q", err, "could not refresh CI state")
	}

	// Untracked / gitless task remains unaffected (not an error, no remote).
	untrackedFake := &fakeGitSvc{refErr: gitstate.ErrNotTracked}
	state, hasRemote, err := validationCIGate(context.Background(), untrackedFake, fakeCIForge{available: true}, nil, e.seatTask.ID, e.head)
	if err != nil || hasRemote || state != "" {
		t.Fatalf("ErrNotTracked = (%q, %v, %v), want (\"\", false, nil)", state, hasRemote, err)
	}
}
