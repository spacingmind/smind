package wsapi

import (
	"context"
	"strings"
	"testing"

	"github.com/spacingmind/smind/internal/forge"
	"github.com/spacingmind/smind/internal/ghctx"
	"github.com/spacingmind/smind/internal/gitstate"
)

type fakeGitSvc struct {
	getPR  *forge.PR
	refPR  *forge.PR
	getErr error
	refErr error
}

func (f *fakeGitSvc) Get(taskID int64) (gitstate.TaskGit, error) {
	if f.getErr != nil {
		return gitstate.TaskGit{}, f.getErr
	}
	tg := gitstate.TaskGit{}
	tg.PR = f.getPR
	return tg, nil
}

func (f *fakeGitSvc) Refresh(taskID int64) (gitstate.TaskGit, error) {
	if f.refErr != nil {
		return gitstate.TaskGit{}, f.refErr
	}
	tg := gitstate.TaskGit{}
	tg.PR = f.refPR
	return tg, nil
}

func newChecks(state string) *forge.Checks {
	return &forge.Checks{State: state}
}

func newPR(headSha string, checks *forge.Checks) *forge.PR {
	return &forge.PR{HeadSha: headSha, Checks: checks}
}

func TestValidationCIGate_CheckRunsGreen_NoStatuses_Accepts(t *testing.T) {
	t.Parallel()
	// seat-level: ci reports success (check-runs green, no legacy statuses)
	e := newSeatEnv(t)
	e.seat.ci = func(_ context.Context, _ int64, _ string) (string, bool, error) { return "success", true, nil }
	r, err := e.request(t, e.lead, map[string]any{"taskId": e.seatTask.ID})
	if err != nil {
		t.Fatalf("expected accept, got %v", err)
	}
	if r.ValidationID == 0 {
		t.Fatal("expected validation id")
	}
	e.stopValidator(t, r)
	e.waitDone(t, r.ValidationID)

	// empty combined status (no check-runs/statuses) is "none", not pending
	if !ghctx.Available() {
		t.Skip("gh not available")
	}
	runner := func(ctx context.Context, dir string, args ...string) (string, error) { return "{}", nil }
	gh := &githubHolder{c: ghctx.New(ghctx.WithRunner(runner))}
	sha := "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	fake := &fakeGitSvc{refPR: newPR(sha, nil)} // no checks => no statuses
	got, _, err := validationCIGate(context.Background(), fake, gh, nil, 1, sha)
	if err != nil {
		t.Fatalf("err = %v", err)
	}
	if got == "pending" {
		t.Fatalf("empty combined status treated as pending: %q", got)
	}
}

func TestValidationCIGate_CheckRunPending_Refuses(t *testing.T) {
	t.Parallel()
	e := newSeatEnv(t)
	e.seat.ci = func(_ context.Context, _ int64, _ string) (string, bool, error) { return "pending", true, nil }
	_, err := e.request(t, e.lead, map[string]any{"taskId": e.seatTask.ID})
	if err == nil {
		t.Fatal("expected refusal")
	}
	if !strings.Contains(err.Error(), "pending") {
		t.Fatalf("err = %v", err)
	}
}

func TestValidationCIGate_StatusFailure_Refuses(t *testing.T) {
	t.Parallel()
	e := newSeatEnv(t)
	e.seat.ci = func(_ context.Context, _ int64, _ string) (string, bool, error) { return "failure", true, nil }
	_, err := e.request(t, e.lead, map[string]any{"taskId": e.seatTask.ID})
	if err == nil {
		t.Fatal("expected refusal")
	}
	if !strings.Contains(err.Error(), "failure") {
		t.Fatalf("err = %v", err)
	}
}

func TestValidationCIGate_StaleCachedState_RefreshedBeforeGate(t *testing.T) {
	t.Parallel()
	if !ghctx.Available() {
		t.Skip("gh not available")
	}
	runner := func(ctx context.Context, dir string, args ...string) (string, error) { return "{}", nil }
	gh := &githubHolder{c: ghctx.New(ghctx.WithRunner(runner))}
	sha := "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	fake := &fakeGitSvc{
		getPR: newPR(sha, newChecks("pending")), // stale cached state
		refPR: newPR(sha, newChecks("success")), // refreshed state
	}
	got, hasRemote, err := validationCIGate(context.Background(), fake, gh, nil, 1, sha)
	// db is nil; PR path is taken (tg.PR != nil), so db not needed.
	if err != nil {
		t.Fatalf("err = %v", err)
	}
	if !hasRemote {
		t.Fatal("expected hasRemote true")
	}
	if got != "success" {
		t.Fatalf("got %q, want refreshed success", got)
	}
}

