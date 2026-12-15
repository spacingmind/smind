package main

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/spacingmind/smind/internal/runs"
)

func TestRunRunsEfficiency_SingleRunAndProfileJSON(t *testing.T) {
	orig := retentionDial
	t.Cleanup(func() { retentionDial = orig })

	var lastMethod string
	var lastParams map[string]any
	turns := 3
	tools := 6
	tpt := 2.0
	splits := 1
	shellSearch := 2
	readBytes := int64(4096)
	ttftMed, ttftP90 := int64(600), int64(1400)
	cacheHit := 0.82
	longGaps := 1

	retentionDial = func(_ context.Context) (wsCaller, func(), error) {
		return func(_ context.Context, method string, params any, out any) error {
			lastMethod = method
			b, _ := json.Marshal(params)
			lastParams = nil
			_ = json.Unmarshal(b, &lastParams)
			if lastParams["runId"] != nil {
				payload, _ := json.Marshal(map[string]any{
					"run": runs.RunEfficiency{
						RunID:                 "run-42",
						Provider:              "claude-native",
						Status:                "done",
						UsageReported:         true,
						Turns:                 &turns,
						TTFTMedianMs:          &ttftMed,
						TTFTP90Ms:             &ttftP90,
						TTFTEstimated:         true,
						ToolCalls:             &tools,
						ToolCallsPerTurn:      &tpt,
						SameFileEditSplits:    &splits,
						ReadOnlyShellSearches: &shellSearch,
						ReadBytes:             &readBytes,
						CacheHitRatio:         &cacheHit,
						LongGaps:              &longGaps,
					},
				})
				return json.Unmarshal(payload, out)
			}
			avgTurns := 3.0
			payload, _ := json.Marshal(runs.EfficiencyReport{
				GroupBy: "profile",
				Aggregates: []runs.EfficiencyAggregate{{
					GroupBy:               "profile",
					Key:                   "1",
					Label:                 "Builder",
					Runs:                  2,
					RunsWithUsage:         2,
					RunsWithEvents:        2,
					AvgTurns:              &avgTurns,
					TTFTMedianMs:          &ttftMed,
					TTFTP90Ms:             &ttftP90,
					TTFTEstimated:         true,
					AvgToolCallsPerTurn:   &tpt,
					TotalToolCalls:        &tools,
					SameFileEditSplits:    &splits,
					ReadOnlyShellSearches: &shellSearch,
					ReadBytes:             &readBytes,
					CacheHitRatio:         &cacheHit,
					LongGaps:              &longGaps,
				}},
			})
			return json.Unmarshal(payload, out)
		}, func() {}, nil
	}

	// 1. Single run text output.
	var out, errBuf bytes.Buffer
	code := runRuns(context.Background(), []string{"efficiency", "run-42"}, &out, &errBuf)
	if code != 0 {
		t.Fatalf("exit %d, stderr: %s", code, errBuf.String())
	}
	if lastMethod != "runs.efficiency" || lastParams["runId"] != "run-42" {
		t.Fatalf("rpc = %q %+v", lastMethod, lastParams)
	}
	got := out.String()
	for _, want := range []string{"run-42", "600ms / 1.4s (est.)", "82.0%", "4.0 KiB", "gap cache misses: unknown"} {
		if !strings.Contains(got, want) {
			t.Errorf("single run output missing %q:\n%s", want, got)
		}
	}

	// 2. Profile aggregate JSON output.
	out.Reset()
	errBuf.Reset()
	code = runRuns(context.Background(), []string{"efficiency", "--profile", "Builder", "--json"}, &out, &errBuf)
	if code != 0 {
		t.Fatalf("exit %d, stderr: %s", code, errBuf.String())
	}
	if lastParams["profile"] != "Builder" {
		t.Fatalf("params = %+v", lastParams)
	}
	var decoded runs.EfficiencyReport
	if err := json.Unmarshal(out.Bytes(), &decoded); err != nil {
		t.Fatalf("json decode failed: %v\n%s", err, out.String())
	}
	if len(decoded.Aggregates) != 1 || decoded.Aggregates[0].Label != "Builder" {
		t.Fatalf("decoded = %+v", decoded)
	}

	// 3. Reject combining run-id with --profile.
	out.Reset()
	errBuf.Reset()
	code = runRuns(context.Background(), []string{"efficiency", "run-42", "--profile", "Builder"}, &out, &errBuf)
	if code != 2 {
		t.Fatalf("expected exit 2, got %d", code)
	}
}
