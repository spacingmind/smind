package main

import (
	"flag"
	"fmt"
	"os"
	"text/tabwriter"
	"time"
)

// smind goal outbound and smind goal class (#1583): a goal's outbound action
// log, and the Human's MCP action class table. class set and class rm are
// human-only.

type goalOutboundCLI struct {
	ID      int64     `json:"id"`
	GoalID  int64     `json:"goalId"`
	RunID   string    `json:"runId,omitempty"`
	Seat    string    `json:"seat,omitempty"`
	Tool    string    `json:"tool"`
	Class   string    `json:"class"`
	Target  string    `json:"target,omitempty"`
	Summary string    `json:"summary,omitempty"`
	Outcome string    `json:"outcome"`
	At      time.Time `json:"at"`
}

func cmdGoalOutbound(args []string) int {
	fs := flag.NewFlagSet("goal outbound", flag.ContinueOnError)
	limit := fs.Int("limit", 20, "how many rows, newest first (at most 200)")
	asJSON := fs.Bool("json", false, "output JSON")
	id, code := goalID("outbound", fs, args)
	if code != 0 {
		return code
	}
	var out struct {
		Outbound []goalOutboundCLI `json:"outbound"`
	}
	if code := goalCall("outbound", "goal.outbound", map[string]any{"id": id, "limit": *limit}, &out); code != 0 {
		return code
	}
	if *asJSON {
		return printJSON(out)
	}
	if len(out.Outbound) == 0 {
		fmt.Println("no outbound calls logged for this goal")
		return 0
	}
	w := tabwriter.NewWriter(os.Stdout, 0, 2, 2, ' ', 0)
	fmt.Fprintln(w, "WHEN\tCLASS\tOUTCOME\tTOOL\tSEAT\tRUN")
	for _, a := range out.Outbound {
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%s\n", a.At.Local().Format("2006-01-02 15:04"), a.Class, a.Outcome, a.Tool, a.Seat, a.RunID)
	}
	return flushTab(w)
}

func flushTab(w *tabwriter.Writer) int {
	if err := w.Flush(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	return 0
}

func cmdGoalClass(args []string) int {
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, goalUsage)
		return 2
	}
	switch args[0] {
	case "ls", "list":
		return cmdGoalClassList(args[1:])
	case "set":
		if len(args) != 3 {
			fmt.Fprintf(os.Stderr, "smind goal class set: want a tool and a class\n%s\n", goalUsage)
			return 2
		}
		var out struct {
			Row struct {
				Tool  string `json:"tool"`
				Class string `json:"class"`
			} `json:"row"`
		}
		if code := goalCall("class set", "actionClass.set", map[string]any{"tool": args[1], "class": args[2]}, &out); code != 0 {
			return code
		}
		fmt.Printf("%s is now %s\n", out.Row.Tool, out.Row.Class)
		return 0
	case "rm", "delete":
		if len(args) != 2 {
			fmt.Fprintf(os.Stderr, "smind goal class rm: want one tool\n%s\n", goalUsage)
			return 2
		}
		var out struct {
			Deleted bool `json:"deleted"`
		}
		if code := goalCall("class rm", "actionClass.delete", map[string]any{"tool": args[1]}, &out); code != 0 {
			return code
		}
		if !out.Deleted {
			fmt.Printf("%s had no row\n", args[1])
			return 0
		}
		fmt.Printf("removed %s; it takes its server's row or the built-in default\n", args[1])
		return 0
	}
	fmt.Fprintf(os.Stderr, "smind goal class: unknown subcommand %q\n%s\n", args[0], goalUsage)
	return 2
}

func cmdGoalClassList(args []string) int {
	fs := flag.NewFlagSet("goal class ls", flag.ContinueOnError)
	tool := fs.String("tool", "", "also say which class this tool resolves to")
	asJSON := fs.Bool("json", false, "output JSON")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	var out struct {
		Rows []struct {
			Tool  string `json:"tool"`
			Class string `json:"class"`
			Actor string `json:"actor,omitempty"`
		} `json:"rows"`
		Classes  []string `json:"classes"`
		Resolved *struct {
			Tool    string `json:"tool"`
			Class   string `json:"class"`
			Source  string `json:"source"`
			Refused bool   `json:"refused"`
		} `json:"resolved,omitempty"`
	}
	if code := goalCall("class ls", "actionClass.list", map[string]any{"tool": *tool}, &out); code != 0 {
		return code
	}
	if *asJSON {
		return printJSON(out)
	}
	if out.Resolved != nil {
		refused := ""
		if out.Resolved.Refused {
			refused = "; agents of a goal never make this call"
		}
		fmt.Printf("%s resolves to %s (from the %s)%s\n", out.Resolved.Tool, out.Resolved.Class, sourceWords(out.Resolved.Source), refused)
	}
	if len(out.Rows) == 0 {
		fmt.Println("no rows: every tool is classed by its verb")
		return 0
	}
	w := tabwriter.NewWriter(os.Stdout, 0, 2, 2, ' ', 0)
	fmt.Fprintln(w, "TOOL\tCLASS\tSET BY")
	for _, r := range out.Rows {
		fmt.Fprintf(w, "%s\t%s\t%s\n", r.Tool, r.Class, r.Actor)
	}
	return flushTab(w)
}

func sourceWords(source string) string {
	switch source {
	case "tool":
		return "tool's own row"
	case "server":
		return "server's row"
	}
	return "built-in default"
}
