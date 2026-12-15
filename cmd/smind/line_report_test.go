package main

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/spacingmind/smind/internal/linereport"
)

func TestRunLineReport_TextAndJSON(t *testing.T) {
	orig := lineDial
	t.Cleanup(func() { lineDial = orig })

	var lastMethod string
	var lastParams map[string]any
	rate := 0.75
	rework := 0.25
	workMed, workP90 := int64(3000), int64(5000)
	touches := 0.5

	lineDial = func(_ context.Context) (wsCaller, func(), error) {
		return func(_ context.Context, method string, params any, out any) error {
			lastMethod = method
			b, _ := json.Marshal(params)
			lastParams = nil
			_ = json.Unmarshal(b, &lastParams)
			payload, _ := json.Marshal(linereport.Report{
				SchemaVersion: linereport.SchemaVersion,
				KaizenLabel:   linereport.KaizenLabel,
				Summary: linereport.Summary{
					Items:               4,
					Runs:                6,
					HumanTouches:        linereport.HumanTouches{Total: 2, PermissionAnswers: 1, ManualLeadSends: 1},
					HumanTouchesPerItem: &touches,
				},
				Stations: []linereport.StationReport{
					{
						Station:            linereport.StationValidator,
						Throughput:         4,
						KnownOutcomes:      4,
						FirstPassCount:     3,
						FirstPassRate:      &rate,
						ReworkLoopsPerItem: &rework,
						MedianWorkMs:       &workMed,
						P90WorkMs:          &workP90,
						TopFailures:        []linereport.FailureCount{{Kind: "verdict_fail", Count: 1}},
					},
					{
						Station:     linereport.StationCI,
						Throughput:  0,
						Unknown:     2,
						TopFailures: []linereport.FailureCount{},
					},
				},
				Seats: []linereport.SeatReport{
					{
						Seat:          "Builder",
						Runs:          6,
						Throughput:    4,
						FirstPassRate: &rate,
					},
				},
			})
			return json.Unmarshal(payload, out)
		}, func() {}, nil
	}

	var out, errBuf bytes.Buffer
	code := runLineReport(context.Background(), []string{"--since", "14d", "--workspace", "3"}, &out, &errBuf)
	if code != 0 {
		t.Fatalf("exit %d, stderr: %s", code, errBuf.String())
	}
	if lastMethod != "line.report" || lastParams["since"] != "14d" || lastParams["workspaceId"] != float64(3) {
		t.Fatalf("rpc = %q %+v", lastMethod, lastParams)
	}
	got := out.String()
	for _, want := range []string{"Line report (v1", "75.0%", "3.0s / 5.0s", "verdict_fail(1)", "unknown", "Builder"} {
		if !strings.Contains(got, want) {
			t.Errorf("text output missing %q:\n%s", want, got)
		}
	}

	out.Reset()
	errBuf.Reset()
	code = runLineReport(context.Background(), []string{"--json"}, &out, &errBuf)
	if code != 0 {
		t.Fatalf("json exit %d, stderr: %s", code, errBuf.String())
	}
	var decoded linereport.Report
	if err := json.Unmarshal(out.Bytes(), &decoded); err != nil {
		t.Fatalf("json decode failed: %v", err)
	}
	if decoded.SchemaVersion != linereport.SchemaVersion || decoded.KaizenLabel != "kaizen" {
		t.Fatalf("decoded = %+v", decoded)
	}
}
