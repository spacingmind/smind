package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/spacingmind/smind/internal/eval"
	"github.com/spacingmind/smind/internal/runs"
	"github.com/spacingmind/smind/internal/validation"
)

const evalSecret = "ghp_abcdefghijklmnopqrstuvwxyz1234567890"

type scheduledDaemon struct {
	t       *testing.T
	budgets []float64
	status  runs.Status
	cost    any
	stopped bool
}

func (f *scheduledDaemon) Close() error { return nil }
func (f *scheduledDaemon) Call(_ context.Context, method string, params, result any) error {
	p := params.(map[string]any)
	var v any
	switch method {
	case "task.create", "run.start":
		if p["profileId"] != int64(7) {
			f.t.Fatal("wrong profile")
		}
		if method == "task.create" {
			f.budgets = append(f.budgets, p["budgetUsd"].(float64))
			v = map[string]any{"id": 1, "worktreePath": "/fake"}
		} else {
			v = map[string]string{"runId": "fake"}
		}
	case "profile.get":
		v = map[string]string{"provider": "fake"}
	case "run.list":
		v = []any{map[string]any{"id": "fake", "status": f.status, "err": evalSecret, "usage": map[string]any{"costUsd": f.cost}}}
	case "run.stop":
		f.stopped = true
		return nil
	default:
		f.t.Fatalf("unexpected %s", method)
	}
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, result)
}

func TestScheduledEval(t *testing.T) {
	var output bytes.Buffer
	var posts []string
	f := &scheduledDaemon{t: t, status: runs.StatusDone, cost: 0.25}
	env := evalIO{out: &output, errOut: &output, store: eval.Store{Dir: t.TempDir()},
		dial: func(context.Context) (daemonCaller, error) { return f, nil },
		readFile: func(string) ([]byte, error) {
			return []byte(`name: suite
cases:
  - &one
    id: ` + evalSecret + `
    prompt: test
    checks: [{name: test, run: go test ./cmd/foo}]
  - {<<: *one, id: second}
  - {<<: *one, id: third}
`), nil
		},
		checks: func(context.Context, validation.TestCommand) (int, string, error) { return 0, evalSecret, nil },
		publish: func(_ context.Context, repo string, n int, body string) error {
			if repo != "owner/repo" || n != 42 {
				t.Fatal("wrong destination")
			}
			posts = append(posts, body)
			return nil
		}}
	args := strings.Fields("scheduled set.yaml --workspace 1 --budget-usd 1 --max-cases 2 --repo owner/repo --issue 42")
	if runEval(args, env) == 0 || !strings.Contains(output.String(), "--profile") || len(f.budgets) > 0 {
		t.Fatal("missing profile accepted")
	}
	if runEval(append(args, "--profile", evalSecret), env) == 0 {
		t.Fatal("invalid profile accepted")
	}
	args = append(args, "--profile", "7")
	run := func(code, cases int, want string) {
		t.Helper()
		f.budgets = nil
		before := len(posts)
		if got := runEval(args, env); got != code || len(f.budgets) != cases || len(posts) != before+1 || !strings.Contains(posts[before], want) {
			t.Fatalf("code %d budgets %v posts %d, expected %q", got, f.budgets, len(posts), want)
		}
	}
	run(0, 2, "No matching baseline")
	if f.budgets[1] != 0.75 {
		t.Fatal("remaining budget not passed")
	}
	f.status = runs.StatusError
	f.cost = 1.25
	run(1, 1, "Budget stop: over budget")
	if !strings.Contains(posts[1], "Case 1: **regressed**") {
		t.Fatal("missing partial comparison")
	}
	f.cost = 1.0
	run(1, 1, "limit reached")
	f.cost = 1.25
	f.status = runs.StatusRunning
	run(1, 1, "over budget")
	if !f.stopped {
		t.Fatal("active run not stopped")
	}
	f.status = runs.StatusError
	f.cost = nil
	run(1, 1, "cost unavailable")
	f.cost = 0.25
	run(1, 2, "2 regressed")
	f.status = runs.StatusDone
	if runEval(append(args, "--dry-run"), env) != 0 || len(posts) != 6 || !strings.Contains(output.String(), "2 fixed") {
		t.Fatal("dry run")
	}
	env.publish = func(context.Context, string, int, string) error { return errors.New(evalSecret) }
	if runEval(args, env) == 0 {
		t.Fatal("publication failure ignored")
	}
	if strings.Contains(output.String()+strings.Join(posts, ""), evalSecret) {
		t.Fatal("secret leaked")
	}
}
