package main

import (
	"context"
	"fmt"
	"os"
	"strings"
)

// cmdTurnUndo restores the files one turn changed (ADR-0057). It does not
// rewrite history, and it does not change the chat. --dry-run lists the
// paths and any refusal without writing.
func cmdTurnUndo(args []string) int {
	var runID string
	dry := false
	confirmShared := false
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--dry-run":
			dry = true
		case a == "--confirm-shared":
			confirmShared = true
		case strings.HasPrefix(a, "-"):
			fmt.Fprintf(os.Stderr, "turn undo: unknown flag %q\nusage: smind turn undo <runId> [--dry-run] [--confirm-shared]\n", a)
			return 2
		case runID == "":
			runID = a
		default:
			fmt.Fprintln(os.Stderr, "usage: smind turn undo <runId> [--dry-run] [--confirm-shared]")
			return 2
		}
	}
	if runID == "" {
		fmt.Fprintln(os.Stderr, "usage: smind turn undo <runId> [--dry-run] [--confirm-shared]")
		return 2
	}
	client, err := dialDaemon(context.Background())
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	defer client.Close()
	var res struct {
		Outcome string `json:"outcome"`
		Reason  string `json:"reason"`
		DryRun  bool   `json:"dryRun"`
		Paths   []struct {
			Path   string `json:"path"`
			Action string `json:"action"`
			Reason string `json:"reason"`
		} `json:"paths"`
	}
	if err := client.Call(context.Background(), "turn.undo", map[string]any{
		"runId": runID, "dryRun": dry, "confirmShared": confirmShared,
	}, &res); err != nil {
		fmt.Fprintf(os.Stderr, "turn undo: %v\n", err)
		return 1
	}
	if res.Reason != "" {
		fmt.Fprintf(os.Stderr, "%s (%s)\n", res.Outcome, res.Reason)
	} else {
		fmt.Fprintln(os.Stderr, res.Outcome)
	}
	for _, p := range res.Paths {
		if p.Reason != "" {
			fmt.Printf("%s\t%s\n", p.Path, p.Reason)
			continue
		}
		fmt.Printf("%s\t%s\n", p.Path, p.Action)
	}
	if res.Outcome == "refused" {
		return 1
	}
	return 0
}
