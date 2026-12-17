package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strconv"
	"strings"
	"text/tabwriter"
)

// cacheCount, cacheRootUsage, cacheUsageResult and cacheTrimResult mirror the
// `cache.usage` / `cache.trim` wire results (#1452). Paths come back only
// when the Human asks for them with --paths.
type cacheCount struct {
	Bytes int64 `json:"bytes"`
	Files int   `json:"files"`
}

type cacheRootUsage struct {
	Name        string     `json:"name"`
	Path        string     `json:"path,omitempty"`
	Missing     bool       `json:"missing,omitempty"`
	Trimmable   bool       `json:"trimmable,omitempty"`
	Total       cacheCount `json:"total"`
	Untouched7  cacheCount `json:"untouched7"`
	Untouched30 cacheCount `json:"untouched30"`
	Untouched90 cacheCount `json:"untouched90"`
	Skipped     int        `json:"skipped,omitempty"`
}

type cacheUsageResult struct {
	Roots     []cacheRootUsage `json:"roots"`
	Warn      bool             `json:"warn,omitempty"`
	WarnBytes int64            `json:"warnBytes"`
	Budget    int64            `json:"budget"`
}

type cacheTrimResult struct {
	Budget  int64      `json:"budget"`
	Before  cacheCount `json:"before"`
	After   cacheCount `json:"after"`
	Evict   cacheCount `json:"evict"`
	Applied bool       `json:"applied"`
	Failed  int        `json:"failed,omitempty"`
}

// cacheDial is a variable so tests can stub the daemon connection without
// ever starting a real daemon or touching ~/.smind.
var cacheDial = func(ctx context.Context) (wsCaller, error) {
	client, err := dialDaemon(ctx)
	if err != nil {
		return nil, err
	}
	return client.Call, nil
}

const cacheUsageText = `usage: smind cache usage [--json] [--paths]
       smind cache trim [--budget <size>] [--yes] [--json]`

func cmdCache(args []string) int {
	if len(args) == 0 {
		fmt.Fprintln(osStderr, cacheUsageText)
		return 2
	}
	switch args[0] {
	case "usage":
		jsonOut, paths := false, false
		for _, arg := range args[1:] {
			switch arg {
			case "--json":
				jsonOut = true
			case "--paths":
				paths = true
			default:
				fmt.Fprintln(osStderr, cacheUsageText)
				return 2
			}
		}
		return runCacheUsage(context.Background(), cacheDial, jsonOut, paths, osStdout, osStderr)
	case "trim":
		jsonOut, apply := false, false
		var budget *int64
		rest := args[1:]
		for i := 0; i < len(rest); i++ {
			arg := rest[i]
			switch {
			case arg == "--json":
				jsonOut = true
			case arg == "--yes":
				apply = true
			case arg == "--budget" || strings.HasPrefix(arg, "--budget="):
				val, ok := strings.CutPrefix(arg, "--budget=")
				if !ok {
					if i+1 >= len(rest) {
						fmt.Fprintln(osStderr, "smind cache trim: --budget wants a size, e.g. 60G")
						return 2
					}
					i++
					val = rest[i]
				}
				n, err := parseCacheSize(val)
				if err != nil {
					fmt.Fprintf(osStderr, "smind cache trim: %v\n", err)
					return 2
				}
				budget = &n
			default:
				fmt.Fprintln(osStderr, cacheUsageText)
				return 2
			}
		}
		return runCacheTrim(context.Background(), cacheDial, budget, apply, jsonOut, osStdout, osStderr)
	default:
		fmt.Fprintf(osStderr, "smind cache: unknown subcommand %q\n", args[0])
		return 2
	}
}

// parseCacheSize reads a size like 60G, 500MB, 1T or a plain byte count.
// The units are binary (G = 2^30), matching how the sizes are printed.
func parseCacheSize(s string) (int64, error) {
	t := strings.ToUpper(strings.TrimSpace(s))
	t = strings.TrimSuffix(strings.TrimSuffix(t, "B"), "I")
	mult := int64(1)
	if t != "" {
		switch t[len(t)-1] {
		case 'K':
			mult = 1 << 10
		case 'M':
			mult = 1 << 20
		case 'G':
			mult = 1 << 30
		case 'T':
			mult = 1 << 40
		}
		if mult != 1 {
			t = t[:len(t)-1]
		}
	}
	f, err := strconv.ParseFloat(t, 64)
	if err != nil || f < 0 || f*float64(mult) > float64(1<<62) {
		return 0, fmt.Errorf("--budget wants a size like 60G or 500M, got %q", s)
	}
	return int64(f * float64(mult)), nil
}

// runCacheUsage is the testable core of `smind cache usage`.
func runCacheUsage(ctx context.Context, dial func(context.Context) (wsCaller, error), jsonOut, paths bool, stdout, stderr io.Writer) int {
	call, err := dial(ctx)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	var params any
	if paths {
		params = map[string]any{"paths": true}
	}
	var raw json.RawMessage
	if err := call(ctx, "cache.usage", params, &raw); err != nil {
		fmt.Fprintf(stderr, "cache usage: %v\n", err)
		return 1
	}
	if jsonOut {
		return printIndented(raw, "cache usage", stdout, stderr)
	}
	var res cacheUsageResult
	if err := json.Unmarshal(raw, &res); err != nil {
		fmt.Fprintf(stderr, "cache usage: %v\n", err)
		return 1
	}
	tw := tabwriter.NewWriter(stdout, 0, 4, 2, ' ', 0)
	header := "CACHE\tSIZE\tFILES\tNOT REUSED 30D\tNOT REUSED 90D"
	if paths {
		header += "\tPATH"
	}
	fmt.Fprintln(tw, header)
	for _, r := range res.Roots {
		name := r.Name
		if r.Trimmable {
			name += " (trimmable)"
		}
		if r.Missing {
			line := name + "\tnone\t-\t-\t-"
			if paths {
				line += "\t" + r.Path
			}
			fmt.Fprintln(tw, line)
			continue
		}
		line := fmt.Sprintf("%s\t%s\t%d\t%s\t%s", name, humanBytes(r.Total.Bytes), r.Total.Files, humanBytes(r.Untouched30.Bytes), humanBytes(r.Untouched90.Bytes))
		if paths {
			line += "\t" + r.Path
		}
		fmt.Fprintln(tw, line)
	}
	_ = tw.Flush()
	for _, r := range res.Roots {
		if r.Skipped > 0 {
			fmt.Fprintf(stdout, "%s: %d unreadable entries were not counted\n", r.Name, r.Skipped)
		}
	}
	if res.Warn {
		fmt.Fprintf(stdout, "Warning: the Go build cache is above %s. `smind cache trim` shows what trimming it to %s would remove.\n", humanBytes(res.WarnBytes), humanBytes(res.Budget))
	}
	return 0
}

// runCacheTrim is the testable core of `smind cache trim`: a dry run unless
// apply (--yes) is set.
func runCacheTrim(ctx context.Context, dial func(context.Context) (wsCaller, error), budget *int64, apply, jsonOut bool, stdout, stderr io.Writer) int {
	call, err := dial(ctx)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	params := map[string]any{"apply": apply}
	if budget != nil {
		params["budgetBytes"] = *budget
	}
	var raw json.RawMessage
	if err := call(ctx, "cache.trim", params, &raw); err != nil {
		fmt.Fprintf(stderr, "cache trim: %v\n", err)
		return 1
	}
	if jsonOut {
		return printIndented(raw, "cache trim", stdout, stderr)
	}
	var res cacheTrimResult
	if err := json.Unmarshal(raw, &res); err != nil {
		fmt.Fprintf(stderr, "cache trim: %v\n", err)
		return 1
	}
	fmt.Fprintf(stdout, "Go build cache: %s in %d files, budget %s.\n", humanBytes(res.Before.Bytes), res.Before.Files, humanBytes(res.Budget))
	switch {
	case res.Evict.Files == 0:
		fmt.Fprintln(stdout, "Nothing to remove: the cache is within the budget.")
	case !res.Applied:
		fmt.Fprintf(stdout, "Trimming would remove %s in %d files (the ones reused longest ago). Run again with --yes to remove them.\n", humanBytes(res.Evict.Bytes), res.Evict.Files)
	default:
		fmt.Fprintf(stdout, "Removed %s in %d files. The cache is now %s.\n", humanBytes(res.Before.Bytes-res.After.Bytes), res.Evict.Files-res.Failed, humanBytes(res.After.Bytes))
		if res.Failed > 0 {
			fmt.Fprintf(stdout, "%d file(s) could not be removed and were kept.\n", res.Failed)
		}
	}
	return 0
}

func printIndented(raw json.RawMessage, what string, stdout, stderr io.Writer) int {
	var buf bytes.Buffer
	if err := json.Indent(&buf, raw, "", "  "); err != nil {
		fmt.Fprintf(stderr, "%s: %v\n", what, err)
		return 1
	}
	fmt.Fprintln(stdout, buf.String())
	return 0
}
