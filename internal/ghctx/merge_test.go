package ghctx

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/spacingmind/smind/internal/forge"
)

// enqueueRunner records the argv of the single gh call EnqueuePR makes.
type enqueueRunner struct {
	dir  string
	args []string
	err  error
}

func (r *enqueueRunner) run(_ context.Context, dir string, args ...string) (string, error) {
	r.dir, r.args = dir, args
	return "", r.err
}

func TestEnqueuePR_ArgvPinsExpectedHead(t *testing.T) {
	r := &enqueueRunner{}
	c := New(WithRunner(r.run))
	if err := c.EnqueuePR(context.Background(), "/w/task", 42, "abc123"); err != nil {
		t.Fatalf("EnqueuePR: %v", err)
	}
	want := []string{"pr", "merge", "42", "--match-head-commit", "abc123"}
	if r.dir != "/w/task" || !slices.Equal(r.args, want) {
		t.Fatalf("gh call = %q %v, want /w/task %v", r.dir, r.args, want)
	}
	// No merge strategy flag: gh only enqueues (or refuses) and never merges
	// directly.
	for _, a := range r.args {
		if a == "--squash" || a == "--merge" || a == "--rebase" || a == "--admin" || a == "--auto" {
			t.Fatalf("enqueue argv carries a merge flag: %v", r.args)
		}
	}
}

func TestEnqueuePR_RefusesMissingHeadOrNumber(t *testing.T) {
	r := &enqueueRunner{}
	c := New(WithRunner(r.run))
	for _, tc := range []struct {
		number int
		head   string
	}{
		{0, "abc"}, {42, ""}, {42, "   "},
	} {
		if err := c.EnqueuePR(context.Background(), "/w", tc.number, tc.head); err == nil {
			t.Fatalf("EnqueuePR(%d, %q) = nil, want an argument error", tc.number, tc.head)
		}
	}
	if r.args != nil {
		t.Fatalf("gh ran for an invalid call: %v", r.args)
	}
}

func TestEnqueuePR_MapsGhError(t *testing.T) {
	r := &enqueueRunner{err: errors.New("gh: exit status 1: merge queue is not enabled")}
	c := New(WithRunner(r.run))
	err := c.EnqueuePR(context.Background(), "/w", 42, "abc123")
	var fe *forge.Error
	if !errors.As(err, &fe) || fe.Code != forge.CodeError || !strings.Contains(fe.Detail, "merge queue is not enabled") {
		t.Fatalf("EnqueuePR error = %#v, want a typed forge error carrying gh's detail", err)
	}
}
