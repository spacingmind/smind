package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/spacingmind/smind/internal/connectivity"
	"github.com/spacingmind/smind/internal/runhealth"
)

const runUsage = `Usage:
  smind run health [--stale <minutes>] [--overdue <duration>] [--json]
                                  list running runs with wall age, minutes since the last event, rate-limit retries
                                  and verdicts (RATE-LIMIT, STALE, OVERDUE), plus provider-host connectivity;
                                  read-only. --stale defaults to
                                  orchestration.health.staleMinutes (15); --overdue (e.g. 3h) replaces the per-size
                                  thresholds for this call
`

// runHealthDial is a variable so tests can stub the daemon connection.
var runHealthDial = func(ctx context.Context) (wsCaller, func(), error) {
	client, err := dialDaemon(ctx)
	if err != nil {
		return nil, nil, err
	}
	return client.Call, func() { _ = client.Close() }, nil
}

func cmdRun(args []string) int {
	return runRun(context.Background(), args, osStdout, osStderr)
}

// runRun is cmdRun with its environment injected. Exit codes: 0 ok, 1 a daemon
// or call error, 2 usage.
func runRun(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 || args[0] != "health" {
		fmt.Fprint(stderr, runUsage)
		return 2
	}
	params := map[string]any{}
	jsonOut := false
	rest := args[1:]
	for i := 0; i < len(rest); i++ {
		switch rest[i] {
		case "--json":
			jsonOut = true
		case "--stale", "--overdue":
			if i+1 >= len(rest) {
				fmt.Fprint(stderr, runUsage)
				return 2
			}
			flag, val := rest[i], rest[i+1]
			i++
			if flag == "--stale" {
				n, err := strconv.Atoi(val)
				if err != nil || n < 1 {
					fmt.Fprintf(stderr, "smind: --stale wants a whole number of minutes >= 1, got %q\n", val)
					return 2
				}
				params["staleMinutes"] = n
				continue
			}
			d, err := time.ParseDuration(val)
			if err != nil || d < time.Minute {
				fmt.Fprintf(stderr, "smind: --overdue wants a duration of at least 1m (e.g. 90m, 3h), got %q\n", val)
				return 2
			}
			params["overdueMinutes"] = int((d + time.Minute - 1) / time.Minute)
		default:
			fmt.Fprint(stderr, runUsage)
			return 2
		}
	}
	call, closeFn, err := runHealthDial(ctx)
	if err != nil {
		fmt.Fprintf(stderr, "smind: %v\n", err)
		return 1
	}
	defer closeFn()
	var rep runhealth.Report
	if err := call(ctx, "run.health", params, &rep); err != nil {
		fmt.Fprintf(stderr, "smind: %v\n", err)
		return 1
	}
	if rep.Runs == nil {
		rep.Runs = []runhealth.Row{}
	}
	if jsonOut {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(rep); err != nil {
			fmt.Fprintf(stderr, "smind: %v\n", err)
			return 1
		}
		return 0
	}
	renderRunHealth(stdout, rep)
	return 0
}

func renderRunHealth(w io.Writer, rep runhealth.Report) {
	if len(rep.Runs) == 0 {
		fmt.Fprintln(w, "no running runs")
	} else {
		tw := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
		fmt.Fprintln(tw, "RUN\tTASK\tPROFILE\tAGE\tIDLE\tRL\tVERDICT\tTITLE")
		for _, r := range rep.Runs {
			id := r.RunID
			if len(id) > 8 {
				id = id[:8]
			}
			verdict := "ok"
			if len(r.Verdicts) > 0 {
				verdict = strings.Join(r.Verdicts, ",")
			}
			title := r.Task
			if len([]rune(title)) > 48 {
				title = string([]rune(title)[:48])
			}
			fmt.Fprintf(tw, "%s\t%d\t%s\t%s\t%dm\t%d\t%s\t%s\n", id, r.TaskID, r.ProfileName, healthAge(r.AgeSeconds), r.IdleMinutes, r.RateLimitRetries, verdict, title)
		}
		_ = tw.Flush()
	}
	renderConnectivity(w, rep.Connectivity)
	renderHost(w, rep.Host)
}

// renderHost prints the host block (#1459): "host: unknown" when nothing is
// known, else load, CPU count and the free space of each watched path.
func renderHost(w io.Writer, h runhealth.HostBlock) {
	if h.State != runhealth.HostOK || h.Sample == nil {
		fmt.Fprintln(w, "host: unknown")
		return
	}
	s := h.Sample
	fmt.Fprintf(w, "host: load1 %.2f load15 %.2f cpus %d disk-tps %.0f (sampled %s)\n",
		s.Load1, s.Load15, s.LogicalCPU, s.DiskTPS, s.TakenAt.UTC().Format("2006-01-02 15:04:05 UTC"))
	for _, f := range s.FreeSpace {
		fmt.Fprintf(w, "  free %s: %.1f GB of %.1f GB\n", f.Path, float64(f.FreeBytes)/1e9, float64(f.TotalBytes)/1e9)
	}
}

// renderConnectivity prints the provider-host reachability section (#1387),
// one row per known host. An ok host has no "since" (it is not an outage).
func renderConnectivity(w io.Writer, hosts []connectivity.HostState) {
	if len(hosts) == 0 {
		return
	}
	tw := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
	fmt.Fprintln(tw, "HOST\tPROVIDER\tSTATE\tSINCE")
	for _, h := range hosts {
		since := ""
		if h.State != connectivity.StateOK && !h.Since.IsZero() {
			since = h.Since.UTC().Format("2006-01-02 15:04 UTC")
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", h.Host, h.Provider, h.State, since)
	}
	_ = tw.Flush()
}

func healthAge(sec int64) string {
	d := time.Duration(sec) * time.Second
	if d >= time.Hour {
		return fmt.Sprintf("%.1fh", d.Hours())
	}
	return fmt.Sprintf("%dm", int(d/time.Minute))
}
