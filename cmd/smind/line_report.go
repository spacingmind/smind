package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"

	"github.com/spacingmind/smind/internal/linereport"
)

const lineReportUsage = `Usage:
  smind line report [--since <7d|24h|RFC3339>] [--until <RFC3339>] [--workspace <id>] [--json]
`

var lineDial = func(ctx context.Context) (wsCaller, func(), error) {
	client, err := dialDaemon(ctx)
	if err != nil {
		return nil, nil, err
	}
	return client.Call, func() { _ = client.Close() }, nil
}

func cmdLineReport(args []string) int {
	return runLineReport(context.Background(), args, osStdout, osStderr)
}

func runLineReport(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("line report", flag.ContinueOnError)
	fs.SetOutput(ioDiscard{})
	var (
		since  string
		until  string
		wsID   int64
		asJSON bool
	)
	fs.StringVar(&since, "since", "7d", "lookback window (e.g. 7d, 24h, or RFC3339)")
	fs.StringVar(&until, "until", "", "optional upper bound (RFC3339)")
	fs.Int64Var(&wsID, "workspace", 0, "optional workspace id")
	fs.Int64Var(&wsID, "w", 0, "optional workspace id")
	fs.BoolVar(&asJSON, "json", false, "output versioned JSON")
	if err := fs.Parse(args); err != nil {
		if err == flag.ErrHelp {
			fmt.Fprint(stdout, lineReportUsage)
			return 0
		}
		fmt.Fprintf(stderr, "smind line report: %v\n%s", err, lineReportUsage)
		return 2
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(stderr, "smind line report: unexpected arguments: %s\n%s", strings.Join(fs.Args(), " "), lineReportUsage)
		return 2
	}
	if wsID < 0 {
		fmt.Fprintf(stderr, "smind line report: --workspace must be positive\n%s", lineReportUsage)
		return 2
	}

	call, closeFn, err := lineDial(ctx)
	if err != nil {
		fmt.Fprintf(stderr, "smind: %v\n", err)
		return 1
	}
	defer closeFn()

	params := map[string]any{}
	if strings.TrimSpace(since) != "" {
		params["since"] = strings.TrimSpace(since)
	}
	if strings.TrimSpace(until) != "" {
		params["until"] = strings.TrimSpace(until)
	}
	if wsID > 0 {
		params["workspaceId"] = wsID
	}

	var rep linereport.Report
	if err := call(ctx, "line.report", params, &rep); err != nil {
		fmt.Fprintf(stderr, "smind line report: %v\n", err)
		return 1
	}

	if asJSON {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(rep); err != nil {
			fmt.Fprintf(stderr, "smind line report: %v\n", err)
			return 1
		}
		return 0
	}

	printLineReport(stdout, rep)
	return 0
}

func printLineReport(w io.Writer, rep linereport.Report) {
	scope := "all workspaces"
	if rep.WorkspaceID != nil {
		scope = fmt.Sprintf("workspace %d", *rep.WorkspaceID)
	}
	fmt.Fprintf(w, "Line report (v%d, %s): %d items, %d runs\n", rep.SchemaVersion, scope, rep.Summary.Items, rep.Summary.Runs)
	ht := rep.Summary.HumanTouches
	fmt.Fprintf(w, "Human touches: %d total (%s/item — %d permission answers, %d manual lead sends, %d manual enqueues, %d hand commits)\n\n",
		ht.Total,
		fmtLineFloat(rep.Summary.HumanTouchesPerItem, 2),
		ht.PermissionAnswers, ht.ManualLeadSends, ht.ManualEnqueues, ht.HandCommits,
	)

	fmt.Fprintln(w, "Stations:")
	tw := tabwriter.NewWriter(w, 0, 2, 2, ' ', 0)
	fmt.Fprintln(tw, "STATION\tTHROUGHPUT\tFIRST-PASS\tREWORK/ITEM\tWAIT (P50/P90)\tWORK (P50/P90)\tTOUCHES/ITEM\tUNKNOWN\tTOP FAILURES")
	for _, s := range rep.Stations {
		fmt.Fprintf(tw, "%s\t%d\t%s\t%s\t%s\t%s\t%s\t%d\t%s\n",
			s.Station,
			s.Throughput,
			fmtLineRate(s.FirstPassRate),
			fmtLineFloat(s.ReworkLoopsPerItem, 2),
			fmtLineLatencyPair(s.MedianWaitMs, s.P90WaitMs),
			fmtLineLatencyPair(s.MedianWorkMs, s.P90WorkMs),
			fmtLineFloat(s.HumanTouchesPerItem, 2),
			s.Unknown,
			fmtLineFailures(s.TopFailures),
		)
	}
	_ = tw.Flush()

	if len(rep.Seats) > 0 {
		fmt.Fprintln(w, "\nSeats:")
		stw := tabwriter.NewWriter(w, 0, 2, 2, ' ', 0)
		fmt.Fprintln(stw, "SEAT\tRUNS\tTHROUGHPUT\tFIRST-PASS\tREWORK/ITEM\tWORK (P50/P90)\tTOUCHES/ITEM\tUNKNOWN\tTOP FAILURES")
		for _, s := range rep.Seats {
			fmt.Fprintf(stw, "%s\t%d\t%d\t%s\t%s\t%s\t%s\t%d\t%s\n",
				s.Seat,
				s.Runs,
				s.Throughput,
				fmtLineRate(s.FirstPassRate),
				fmtLineFloat(s.ReworkLoopsPerItem, 2),
				fmtLineLatencyPair(s.MedianWorkMs, s.P90WorkMs),
				fmtLineFloat(s.HumanTouchesPerItem, 2),
				s.Unknown,
				fmtLineFailures(s.TopFailures),
			)
		}
		_ = stw.Flush()
	}
}

func fmtLineRate(v *float64) string {
	if v == nil {
		return "unknown"
	}
	return fmt.Sprintf("%.1f%%", *v*100)
}

func fmtLineFloat(v *float64, prec int) string {
	if v == nil {
		return "unknown"
	}
	return fmt.Sprintf("%.*f", prec, *v)
}

func fmtLineLatencyPair(med, p90 *int64) string {
	if med == nil {
		return "unknown"
	}
	if p90 == nil {
		return fmtLineMs(*med)
	}
	return fmtLineMs(*med) + " / " + fmtLineMs(*p90)
}

func fmtLineMs(ms int64) string {
	switch {
	case ms < 1000:
		return fmt.Sprintf("%dms", ms)
	case ms < 60_000:
		return fmt.Sprintf("%.1fs", float64(ms)/1000.0)
	default:
		return fmt.Sprintf("%.1fm", float64(ms)/60000.0)
	}
}

func fmtLineFailures(fs []linereport.FailureCount) string {
	if len(fs) == 0 {
		return "-"
	}
	parts := make([]string, len(fs))
	for i, f := range fs {
		parts[i] = fmt.Sprintf("%s(%d)", f.Kind, f.Count)
	}
	return strings.Join(parts, ", ")
}
