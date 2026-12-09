package main

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/connectivity"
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

func TestRunHealth_CLI_ShowsConnectivity(t *testing.T) {
	since := time.Date(2026, 12, 8, 14, 50, 0, 0, time.UTC)
	rep := runhealth.Report{
		Runs: []runhealth.Row{},
		Connectivity: []connectivity.HostState{
			{Host: "opencode.ai", Provider: "opencode-go", State: connectivity.StateDown, Since: since},
			{Host: "api.anthropic.com", Provider: "claude-native", State: connectivity.StateOK, Since: since.Add(time.Minute)},
		},
	}
	var params map[string]any
	stubRunHealth(t, rep, &params)

	var out, errb bytes.Buffer
	if code := runRun(context.Background(), []string{"health"}, &out, &errb); code != 0 {
		t.Fatalf("exit %d, stderr %q", code, errb.String())
	}
	table := out.String()
	for _, want := range []string{"no running runs", "HOST", "PROVIDER", "STATE", "SINCE", "opencode.ai", "opencode-go", "down", "2026-12-08 14:50 UTC", "api.anthropic.com", "ok"} {
		if !strings.Contains(table, want) {
			t.Errorf("table missing %q:\n%s", want, table)
		}
	}

	out.Reset()
	if code := runRun(context.Background(), []string{"health", "--json"}, &out, &errb); code != 0 {
		t.Fatalf("--json exit %d, stderr %q", code, errb.String())
	}
	want, _ := json.MarshalIndent(rep, "", "  ")
	if strings.TrimSpace(out.String()) != string(want) {
		t.Errorf("--json output =\n%s\nwant\n%s", out.String(), want)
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

func TestRenderRunHealth_HostBlock(t *testing.T) {
	var b strings.Builder
	renderRunHealth(&b, runhealth.Report{Host: runhealth.HostBlock{State: runhealth.HostUnknown}})
	if !strings.Contains(b.String(), "host: unknown") {
		t.Fatalf("output = %q, want host: unknown", b.String())
	}
	b.Reset()
	renderRunHealth(&b, runhealth.Report{Host: runhealth.HostBlock{State: runhealth.HostOK, Sample: &runhealth.HostSample{
		Load1: 3.5, LogicalCPU: 8, FreeSpace: []runhealth.FreeSpace{{Path: "/w", FreeBytes: 5e9, TotalBytes: 10e9}}}}})
	for _, want := range []string{"load1 3.50", "cpus 8", "free /w: 5.0 GB of 10.0 GB"} {
		if !strings.Contains(b.String(), want) {
			t.Errorf("output missing %q: %q", want, b.String())
		}
	}
}
