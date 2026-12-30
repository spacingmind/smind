package main

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/eval"
)

func TestEvalCLI_CompareAndShow(t *testing.T) {
	st := eval.Store{Dir: t.TempDir()}
	mk := func(id, status string) eval.Result {
		return eval.Result{ID: id, Set: "s", Cases: []eval.CaseResult{{ID: "a", Status: status, RunID: "run-" + id}}}
	}
	for _, r := range []eval.Result{mk("r1", eval.StatusPass), mk("r2", eval.StatusFail)} {
		if err := st.Save(r); err != nil {
			t.Fatal(err)
		}
	}
	var out, errOut bytes.Buffer
	env := evalIO{out: &out, errOut: &errOut, store: st}
	if code := runEval([]string{"compare", "s", "r1"}, env); code != 0 {
		t.Fatalf("compare = %d: %s", code, errOut.String())
	}
	if !strings.Contains(out.String(), "regressed") || !strings.Contains(out.String(), "smind task logs run-r2") {
		t.Fatalf("compare output = %q", out.String())
	}
	out.Reset()
	if code := runEval([]string{"show", "s", "r2"}, env); code != 0 {
		t.Fatal(errOut.String())
	}
	var r eval.Result
	if err := json.Unmarshal(out.Bytes(), &r); err != nil || r.ID != "r2" {
		t.Fatalf("show = %q (%v)", out.String(), err)
	}
}

// evalFakeDaemon answers the RPCs liveEval uses.
type evalFakeDaemon struct{ methods []string }

func (f *evalFakeDaemon) Close() error { return nil }
func (f *evalFakeDaemon) Call(_ context.Context, method string, params, result any) error {
	f.methods = append(f.methods, method)
	var v any
	switch method {
	case "task.create":
		v = map[string]any{"id": 7, "worktreePath": "/wt/7"}
	case "profile.get":
		v = map[string]any{"provider": "fake", "model": "m"}
	case "run.start":
		v = map[string]any{"runId": "run-1"}
	case "run.list":
		v = []map[string]any{{"ID": "run-1", "Status": "error", "FailureKind": "rate_limited", "Err": "429", "Usage": map[string]any{"costUsd": 0.5}}}
	}
	b, _ := json.Marshal(v)
	return json.Unmarshal(b, result)
}

func TestEvalLive_MapsRunToCaseRecord(t *testing.T) {
	d := &evalFakeDaemon{}
	l := &liveEval{client: d, workspaceID: 3, profileID: 9, poll: time.Millisecond}
	sb, err := l.Open(context.Background(), "s-a", "")
	if err != nil || sb.TaskID != 7 || sb.Dir != "/wt/7" {
		t.Fatalf("Open = %+v, %v", sb, err)
	}
	run, err := l.Run(context.Background(), sb, eval.Case{ID: "a", Prompt: "p"}, eval.Target{})
	if err != nil {
		t.Fatal(err)
	}
	if run.RunID != "run-1" || run.FailureKind != "rate_limited" || run.CostUSD != 0.5 {
		t.Fatalf("run = %+v", run)
	}
}

func TestEvalCLI_RunRequiresWorkspace(t *testing.T) {
	var errOut bytes.Buffer
	if code := runEval([]string{"run", "set.yaml"}, evalIO{out: &bytes.Buffer{}, errOut: &errOut}); code != 2 {
		t.Fatalf("code = %d", code)
	}
}

// labelsFakeDaemon answers review.labels.export with two labels.
type labelsFakeDaemon struct{ params any }

func (f *labelsFakeDaemon) Close() error { return nil }
func (f *labelsFakeDaemon) Call(_ context.Context, method string, params, result any) error {
	if method != "review.labels.export" {
		return nil
	}
	f.params = params
	b, _ := json.Marshal(map[string]any{"labels": []map[string]any{
		{"kind": "handoff", "subject": "run-1", "label": "rejected", "reason": "tests never ran"},
		{"kind": "handoff", "subject": "run-2", "label": "accepted"},
	}})
	return json.Unmarshal(b, result)
}

func TestEvalCLI_LabelsPrintsJSONLines(t *testing.T) {
	d := &labelsFakeDaemon{}
	var out, errOut bytes.Buffer
	env := evalIO{out: &out, errOut: &errOut, dial: func(context.Context) (daemonCaller, error) { return d, nil }}
	if code := runEval([]string{"labels", "--kind", "handoff"}, env); code != 0 {
		t.Fatalf("labels = %d: %s", code, errOut.String())
	}
	if p, _ := json.Marshal(d.params); string(p) != `{"kind":"handoff"}` {
		t.Fatalf("params = %s", p)
	}
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 2 {
		t.Fatalf("output = %q, want 2 lines", out.String())
	}
	var first struct{ Kind, Subject, Label string }
	if err := json.Unmarshal([]byte(lines[0]), &first); err != nil || first.Subject != "run-1" || first.Label != "rejected" {
		t.Fatalf("first line = %q (%v)", lines[0], err)
	}
}
