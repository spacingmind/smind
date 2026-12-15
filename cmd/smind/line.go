package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"strconv"
	"strings"
)

type lineStopCLIResult struct {
	Active      bool   `json:"active"`
	WorkspaceID int64  `json:"workspaceId"`
	PulledBy    string `json:"pulledBy,omitempty"`
	Reason      string `json:"reason,omitempty"`
	PulledAt    string `json:"pulledAt,omitempty"`
}

type lineStopPullCLIResult struct {
	LineStop lineStopCLIResult `json:"lineStop"`
	Created  bool              `json:"created"`
}

func cmdLine(args []string) int {
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "usage: smind line <status|stop|release|report> ...")
		return 2
	}
	switch args[0] {
	case "status":
		return cmdLineStatus(args[1:])
	case "stop", "pull":
		return cmdLinePull(args[1:])
	case "release":
		return cmdLineRelease(args[1:])
	case "report":
		return cmdLineReport(args[1:])
	default:
		fmt.Fprintf(os.Stderr, "smind line: unknown subcommand %q\n", args[0])
		return 2
	}
}

func parseWorkspaceID(args []string) (int64, []string, error) {
	fs := flag.NewFlagSet("line", flag.ContinueOnError)
	fs.SetOutput(ioDiscard{})
	var wsID int64
	fs.Int64Var(&wsID, "workspace", 0, "workspace id")
	fs.Int64Var(&wsID, "w", 0, "workspace id")
	if err := fs.Parse(args); err != nil {
		return 0, nil, err
	}
	rest := fs.Args()
	if wsID == 0 && len(rest) > 0 {
		// allow positional workspace id
		id, err := strconv.ParseInt(rest[0], 10, 64)
		if err == nil {
			wsID = id
			rest = rest[1:]
		}
	}
	if wsID <= 0 {
		return 0, rest, fmt.Errorf("workspace id is required (--workspace <id>)")
	}
	return wsID, rest, nil
}

type ioDiscard struct{}

func (ioDiscard) Write(p []byte) (int, error) { return len(p), nil }

func cmdLineStatus(args []string) int {
	wsID, _, err := parseWorkspaceID(args)
	if err != nil {
		fmt.Fprintln(os.Stderr, "usage: smind line status --workspace <id>")
		return 2
	}
	client, err := dialDaemon(context.Background())
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	defer client.Close()
	var res lineStopCLIResult
	if err := client.Call(context.Background(), "line.stop.status", map[string]any{"workspaceId": wsID}, &res); err != nil {
		fmt.Fprintf(os.Stderr, "line status: %v\n", err)
		return 1
	}
	printLineStatus(res)
	return 0
}

func printLineStatus(res lineStopCLIResult) {
	if !res.Active {
		fmt.Printf("workspace %d: line running\n", res.WorkspaceID)
		return
	}
	fmt.Printf("workspace %d: line STOPPED\n", res.WorkspaceID)
	fmt.Printf("  pulled by: %s\n", res.PulledBy)
	fmt.Printf("  pulled at: %s\n", res.PulledAt)
	fmt.Printf("  reason: %s\n", res.Reason)
}

func cmdLinePull(args []string) int {
	fs := flag.NewFlagSet("line stop", flag.ContinueOnError)
	fs.SetOutput(ioDiscard{})
	var wsID int64
	var reason string
	var haltRuns bool
	fs.Int64Var(&wsID, "workspace", 0, "workspace id")
	fs.Int64Var(&wsID, "w", 0, "workspace id")
	fs.StringVar(&reason, "reason", "", "reason for stopping the line (required)")
	fs.BoolVar(&haltRuns, "halt-runs", false, "also stop running runs through the existing stop path")
	if err := fs.Parse(args); err != nil {
		fmt.Fprintln(os.Stderr, "usage: smind line stop --workspace <id> --reason <reason> [--halt-runs]")
		return 2
	}
	rest := fs.Args()
	if wsID == 0 && len(rest) > 0 {
		if id, err := strconv.ParseInt(rest[0], 10, 64); err == nil {
			wsID = id
			rest = rest[1:]
		}
	}
	// allow reason as remaining args if not provided as flag
	if reason == "" && len(rest) > 0 {
		reason = strings.Join(rest, " ")
	}
	if wsID <= 0 || strings.TrimSpace(reason) == "" {
		fmt.Fprintln(os.Stderr, "usage: smind line stop --workspace <id> --reason <reason> [--halt-runs]")
		return 2
	}
	client, err := dialDaemon(context.Background())
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	defer client.Close()
	var res lineStopPullCLIResult
	if err := client.Call(context.Background(), "line.stop.pull", map[string]any{"workspaceId": wsID, "reason": reason, "haltRuns": haltRuns}, &res); err != nil {
		fmt.Fprintf(os.Stderr, "line stop: %v\n", err)
		return 1
	}
	if res.Created {
		fmt.Println("line stopped")
	} else {
		fmt.Println("line already stopped")
	}
	printLineStatus(res.LineStop)
	return 0
}

func cmdLineRelease(args []string) int {
	wsID, _, err := parseWorkspaceID(args)
	if err != nil {
		fmt.Fprintln(os.Stderr, "usage: smind line release --workspace <id>")
		return 2
	}
	client, err := dialDaemon(context.Background())
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	defer client.Close()
	var res lineStopCLIResult
	if err := client.Call(context.Background(), "line.stop.release", map[string]any{"workspaceId": wsID}, &res); err != nil {
		fmt.Fprintf(os.Stderr, "line release: %v\n", err)
		return 1
	}
	fmt.Printf("workspace %d: line running\n", res.WorkspaceID)
	return 0
}
