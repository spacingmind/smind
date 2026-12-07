package main

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/spacingmind/smind/internal/runhealth"
)

func stubRunHealth(t *testing.T, rep runhealth.Report, gotParams *map[string]any) {
	t.Helper()
	old := runHealthDial
	t.Cleanup(func() { runHealthDial = old })
	runHealthDial = func(context.Context) (wsCaller, func(), error) {
		return func(_ context.Context, method string, params any, result any) error {
			if method != "run.health" {
				t.Fatalf("method = %q, want run.health", method)
			}
			*gotParams, _ = params.(map[string]any)
			raw, _ := json.Marshal(rep)
			return json.Unmarshal(raw, result)
		}, func() {}, nil
	}
}

func TestRunHealth_CLIFlagsAndJSONShape(t *testing.T) {
	rep := runhealth.Report{Runs: []runhealth.Row{{
		RunID: "run-abcdef123", TaskID: 7, Task: "ship", ProfileName: "lead", Kind: "M", AgeSeconds: 3600,
		IdleMinutes: 20, RateLimitRetries: 1, OverdueAfterSeconds: 14400, Verdicts: []string{"RATE-LIMIT", "STALE"},
	}}}
	var params map[string]any
	stubRunHealth(t, rep, &params)

	var out, errb bytes.Buffer
	if code := runRun(context.Background(), []string{"health", "--stale", "30", "--overdue", "90m", "--json"}, &out, &errb); code != 0 {
		t.Fatalf("exit %d, stderr %q", code, errb.String())
	}
	if params["staleMinutes"] != 30 || params["overdueMinutes"] != 90 {
		t.Errorf("params = %v, want staleMinutes 30 and overdueMinutes 90", params)
	}
	// The CLI --json output is exactly the RPC report: same rows, same keys.
	want, _ := json.MarshalIndent(rep, "", "  ")
	if strings.TrimSpace(out.String()) != string(want) {
		t.Errorf("--json output =\n%s\nwant\n%s", out.String(), want)
	}

	out.Reset()
	if code := runRun(context.Background(), []string{"health"}, &out, &errb); code != 0 {
		t.Fatalf("exit %d", code)
	}
	if len(params) != 0 {
		t.Errorf("params without flags = %v, want none (daemon defaults)", params)
	}
	table := out.String()
	for _, want := range []string{"RUN", "VERDICT", "run-abcd", "lead", "RATE-LIMIT,STALE", "1.0h", "20m"} {
		if !strings.Contains(table, want) {
			t.Errorf("table missing %q:\n%s", want, table)
		}
	}
}

func TestRunHealth_CLIUsageErrors(t *testing.T) {
	for _, args := range [][]string{{}, {"nope"}, {"health", "--stale"}, {"health", "--stale", "0"}, {"health", "--overdue", "5s"}, {"health", "--overdue", "x"}, {"health", "--bogus"}} {
		var out, errb bytes.Buffer
		if code := runRun(context.Background(), args, &out, &errb); code != 2 || errb.Len() == 0 {
			t.Errorf("runRun(%v) = %d, stderr %q; want exit 2 with a message", args, code, errb.String())
		}
	}
}
