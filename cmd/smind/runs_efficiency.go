package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strconv"
	"strings"
	"text/tabwriter"

	"github.com/spacingmind/smind/internal/runs"
)

const runsEfficiencyUsage = `Usage:
  smind runs efficiency <run-id> [--json]
  smind runs efficiency [--profile <id|name>] [--provider <id>] [--by profile|provider] [--since <RFC3339>] [--until <RFC3339>] [--limit <n>] [--json]
`

func runRunsEfficiency(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	var (
		runID    string
		profile  string
		provider string
		groupBy  string
		since    string
		until    string
		limit    int
		asJSON   bool
	)

	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch arg {
		case "-h", "--help":
			fmt.Fprint(stdout, runsEfficiencyUsage)
			return 0
		case "--json":
			asJSON = true
		case "--profile", "--provider", "--by", "--group-by", "--since", "--until", "--limit":
			if i+1 >= len(args) {
				fmt.Fprintf(stderr, "smind runs efficiency: flag %q needs a value\n%s", arg, runsEfficiencyUsage)
				return 2
			}
			val := args[i+1]
			i++
			switch arg {
			case "--profile":
				profile = val
			case "--provider":
				provider = val
			case "--by", "--group-by":
				if val != "profile" && val != "provider" {
					fmt.Fprintf(stderr, "smind runs efficiency: --by must be profile or provider\n%s", runsEfficiencyUsage)
					return 2
				}
				groupBy = val
			case "--since":
				since = val
			case "--until":
				until = val
			case "--limit":
				n, err := strconv.Atoi(val)
				if err != nil || n <= 0 {
					fmt.Fprintf(stderr, "smind runs efficiency: --limit must be a positive integer\n%s", runsEfficiencyUsage)
					return 2
				}
				limit = n
			}
		default:
			if strings.HasPrefix(arg, "-") {
				fmt.Fprintf(stderr, "smind runs efficiency: unknown flag %q\n%s", arg, runsEfficiencyUsage)
				return 2
			}
			if runID != "" {
				fmt.Fprintf(stderr, "smind runs efficiency: unexpected argument %q\n%s", arg, runsEfficiencyUsage)
				return 2
			}
			runID = arg
		}
	}

	if runID != "" && (profile != "" || provider != "" || groupBy != "" || since != "" || until != "" || limit > 0) {
		fmt.Fprintf(stderr, "smind runs efficiency: <run-id> cannot be combined with aggregate filters\n%s", runsEfficiencyUsage)
		return 2
	}

	call, closeFn, err := retentionDial(ctx)
	if err != nil {
		fmt.Fprintf(stderr, "smind: %v\n", err)
		return 1
	}
	defer closeFn()

	if runID != "" {
		var res struct {
			Run runs.RunEfficiency `json:"run"`
		}
		if err := call(ctx, "runs.efficiency", map[string]any{"runId": runID}, &res); err != nil {
			fmt.Fprintf(stderr, "smind: %v\n", err)
			return 1
		}
		if asJSON {
			enc := json.NewEncoder(stdout)
			enc.SetIndent("", "  ")
			if err := enc.Encode(res.Run); err != nil {
				fmt.Fprintf(stderr, "smind: %v\n", err)
				return 1
			}
			return 0
		}
		printRunEfficiency(stdout, res.Run)
		return 0
	}

	params := map[string]any{}
	if profile != "" {
		params["profile"] = profile
	}
	if provider != "" {
		params["provider"] = provider
	}
	if groupBy != "" {
		params["groupBy"] = groupBy
	}
	if since != "" {
		params["since"] = since
	}
	if until != "" {
		params["until"] = until
	}
	if limit > 0 {
		params["limit"] = limit
	}

	var rep runs.EfficiencyReport
	if err := call(ctx, "runs.efficiency", params, &rep); err != nil {
		fmt.Fprintf(stderr, "smind: %v\n", err)
		return 1
	}
	if asJSON {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(rep); err != nil {
			fmt.Fprintf(stderr, "smind: %v\n", err)
			return 1
		}
		return 0
	}
	printEfficiencyReport(stdout, rep)
	return 0
}

func printRunEfficiency(w io.Writer, e runs.RunEfficiency) {
	fmt.Fprintf(w, "Run:       %s (%s)\n", e.RunID, e.Status)
	prov := e.Provider
	if e.Model != "" {
		prov += " / " + e.Model
	}
	fmt.Fprintf(w, "Provider:  %s\n", prov)
	if e.ProfileID != nil {
		label := e.ProfileName
		if label == "" {
			label = fmt.Sprintf("#%d", *e.ProfileID)
		}
		fmt.Fprintf(w, "Profile:   %s\n", label)
	}
	if e.HistoryPruned {
		fmt.Fprintln(w, "History:   pruned (event-derived metrics unknown)")
	}
	fmt.Fprintf(w, "Turns:     %s\n", fmtOptInt(e.Turns))
	fmt.Fprintf(w, "TTFT:      %s\n", fmtOptTTFT(e.TTFTMedianMs, e.TTFTP90Ms, e.TTFTEstimated))
	fmt.Fprintf(w, "Tools:     %s (%s / turn)\n", fmtOptInt(e.ToolCalls), fmtOptFloat(e.ToolCallsPerTurn, 2))
	fmt.Fprintf(w, "Splits:    %s same-file edit splits\n", fmtOptInt(e.SameFileEditSplits))
	fmt.Fprintf(w, "Shell:     %s read-only searches\n", fmtOptInt(e.ReadOnlyShellSearches))
	fmt.Fprintf(w, "Reads:     %s\n", fmtOptBytes(e.ReadBytes))
	fmt.Fprintf(w, "Cache hit: %s\n", fmtOptPercent(e.CacheHitRatio))
	fmt.Fprintf(w, "Long gaps: %s (>60s), gap cache misses: %s\n", fmtOptInt(e.LongGaps), fmtOptInt(e.GapCacheMisses))
}

func printEfficiencyReport(w io.Writer, rep runs.EfficiencyReport) {
	if len(rep.Aggregates) == 0 {
		fmt.Fprintln(w, "no completed runs matched")
		return
	}
	tw := tabwriter.NewWriter(w, 0, 2, 2, ' ', 0)
	header := "PROFILE"
	if rep.GroupBy == "provider" {
		header = "PROVIDER"
	}
	fmt.Fprintf(tw, "%s\tRUNS\tAVG TURNS\tTTFT (P50/P90)\tTOOLS/TURN\tEDIT SPLITS\tSHELL SEARCH\tREAD BYTES\tCACHE HIT\tGAP MISSES\n", header)
	for _, a := range rep.Aggregates {
		fmt.Fprintf(tw, "%s\t%d\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n",
			a.Label,
			a.Runs,
			fmtOptFloat(a.AvgTurns, 1),
			fmtOptTTFT(a.TTFTMedianMs, a.TTFTP90Ms, a.TTFTEstimated),
			fmtOptFloat(a.AvgToolCallsPerTurn, 2),
			fmtOptInt(a.SameFileEditSplits),
			fmtOptInt(a.ReadOnlyShellSearches),
			fmtOptBytes(a.ReadBytes),
			fmtOptPercent(a.CacheHitRatio),
			fmtOptInt(a.GapCacheMisses),
		)
	}
	_ = tw.Flush()
	if rep.Truncated {
		fmt.Fprintf(w, "(showing %d most recent completed runs; pass --limit or --since to narrow)\n", len(rep.Runs))
	}
}

func fmtOptInt(v *int) string {
	if v == nil {
		return "unknown"
	}
	return strconv.Itoa(*v)
}

func fmtOptFloat(v *float64, prec int) string {
	if v == nil {
		return "unknown"
	}
	return strconv.FormatFloat(*v, 'f', prec, 64)
}

func fmtOptPercent(v *float64) string {
	if v == nil {
		return "unknown"
	}
	return fmt.Sprintf("%.1f%%", *v*100)
}

func fmtOptTTFT(med, p90 *int64, estimated bool) string {
	if med == nil {
		return "unknown"
	}
	s := fmtDurationMs(*med)
	if p90 != nil {
		s += " / " + fmtDurationMs(*p90)
	}
	if estimated {
		s += " (est.)"
	}
	return s
}

func fmtDurationMs(ms int64) string {
	if ms < 1000 {
		return fmt.Sprintf("%dms", ms)
	}
	return fmt.Sprintf("%.1fs", float64(ms)/1000.0)
}

func fmtOptBytes(v *int64) string {
	if v == nil {
		return "unknown"
	}
	n := *v
	switch {
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MiB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%.1f KiB", float64(n)/(1<<10))
	default:
		return fmt.Sprintf("%d B", n)
	}
}
