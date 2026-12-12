package ghctx

import (
	"context"
	"slices"
	"testing"

	"github.com/spacingmind/smind/internal/forge"
)

func TestClient_RerunFailed(t *testing.T) {
	var gotArgs []string
	c := New(WithRunner(func(_ context.Context, _ string, args ...string) (string, error) {
		gotArgs = append([]string(nil), args...)
		return "", nil
	}))
	if err := c.RerunFailed(context.Background(), "/tmp", 98765); err != nil {
		t.Fatalf("RerunFailed: %v", err)
	}
	want := []string{"run", "rerun", "98765", "--failed"}
	if !slices.Equal(gotArgs, want) {
		t.Fatalf("argv = %v, want %v", gotArgs, want)
	}
	if err := c.RerunFailed(context.Background(), "/tmp", 0); err == nil {
		t.Fatal("expected error for runID=0")
	}
}

func TestClient_RunJobs(t *testing.T) {
	var gotArgs []string
	c := New(WithRunner(func(_ context.Context, _ string, args ...string) (string, error) {
		gotArgs = append([]string(nil), args...)
		return `{"jobs":[{"databaseId":201,"name":"unit","status":"COMPLETED","conclusion":"FAILURE","steps":[{"number":1,"name":"Set up job","status":"COMPLETED","conclusion":"SUCCESS"},{"number":2,"name":"Run go test","status":"COMPLETED","conclusion":"FAILURE"}]}]}`, nil
	}))
	jobs, err := c.RunJobs(context.Background(), "/tmp", 12345)
	if err != nil {
		t.Fatalf("RunJobs: %v", err)
	}
	wantArgs := []string{"run", "view", "12345", "--json", "jobs"}
	if !slices.Equal(gotArgs, wantArgs) {
		t.Fatalf("argv = %v, want %v", gotArgs, wantArgs)
	}
	if len(jobs) != 1 || jobs[0].ID != 201 || jobs[0].Conclusion != "failure" || len(jobs[0].Steps) != 2 || jobs[0].Steps[1].Name != "Run go test" || jobs[0].Steps[1].Conclusion != "failure" {
		t.Fatalf("jobs = %+v", jobs)
	}
	// Verify interface satisfaction.
	var _ forge.WorkflowJobLister = c
	var _ forge.WorkflowRerunner = c
}
