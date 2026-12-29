package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"time"

	"github.com/spacingmind/smind/internal/runs"
)

const modelUsage = "Usage: smind model suggest [--kind quick|default|deep] [--free] [--json]"

func cmdModel(args []string) int {
	return runModel(context.Background(), args, osStdout, osStderr)
}

func runModel(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 || args[0] != "suggest" {
		fmt.Fprintln(stderr, modelUsage)
		return 2
	}
	fs := flag.NewFlagSet("model suggest", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var p runs.ModelSuggestParams
	fs.StringVar(&p.Kind, "kind", "default", "quick, default or deep")
	fs.BoolVar(&p.AllowFree, "free", false, "include free endpoints that may retain prompts")
	asJSON := fs.Bool("json", false, "print JSON")
	if fs.Parse(args[1:]) != nil || fs.NArg() != 0 || (p.Kind != "quick" && p.Kind != "default" && p.Kind != "deep") {
		fmt.Fprintln(stderr, modelUsage)
		return 2
	}
	call, closeFn, err := providerDial(ctx)
	if err != nil {
		return cooldownDialError(err, stderr)
	}
	defer closeFn()
	var result runs.ModelSuggestions
	if err := call(ctx, "model.suggest", p, &result); err != nil {
		fmt.Fprintf(stderr, "smind: %v\n", err)
		return 1
	}
	if *asJSON {
		if err := json.NewEncoder(stdout).Encode(result); err != nil {
			fmt.Fprintf(stderr, "smind: %v\n", err)
			return 1
		}
		return 0
	}
	if len(result.Suggestions) == 0 {
		fmt.Fprintln(stdout, "No models available.")
	}
	for _, s := range result.Suggestions {
		fmt.Fprintf(stdout, "%s  %s", s.Provider, s.Model)
		if s.Profile != "" {
			fmt.Fprintf(stdout, "  (%s)", s.Profile)
		}
		fmt.Fprintf(stdout, "  %s\n", s.Reason)
	}
	for _, s := range result.Skipped {
		fmt.Fprintf(stdout, "Skipped %s  %s  %s", s.Provider, s.Model, s.Reason)
		if s.ResetsAt != nil {
			fmt.Fprintf(stdout, "  Resets %s", s.ResetsAt.Format(time.RFC3339))
		}
		fmt.Fprintln(stdout)
	}
	return 0
}
