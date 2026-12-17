package main

import (
	"flag"
	"fmt"
	"os"
	"strconv"
	"text/tabwriter"
)

// smind goal rule (#1588): a goal's standing rules. A rule lets one kind of
// outbound call above the goal's grant run after a cancel window, up to a
// daily cap; the Human cancels a held call in the Inbox or on mobile. rule
// add and rule rm are human-only.

type goalRuleCLI struct {
	ID                  int64  `json:"id"`
	Connection          string `json:"connection"`
	Class               string `json:"class"`
	DailyCap            int    `json:"dailyCap"`
	CancelWindowSeconds int    `json:"cancelWindowSeconds"`
	UsedToday           int    `json:"usedToday"`
}

func cmdGoalRule(args []string) int {
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, goalUsage)
		return 2
	}
	switch args[0] {
	case "ls", "list":
		return cmdGoalRuleList(args[1:])
	case "add":
		return cmdGoalRuleAdd(args[1:])
	case "rm", "delete":
		if len(args) != 3 {
			fmt.Fprintf(os.Stderr, "smind goal rule rm: want a goal id and a rule id\n%s\n", goalUsage)
			return 2
		}
		goalID, err1 := strconv.ParseInt(args[1], 10, 64)
		ruleID, err2 := strconv.ParseInt(args[2], 10, 64)
		if err1 != nil || err2 != nil || goalID <= 0 || ruleID <= 0 {
			fmt.Fprintf(os.Stderr, "smind goal rule rm: want a goal id and a rule id\n%s\n", goalUsage)
			return 2
		}
		var out struct {
			Deleted bool `json:"deleted"`
		}
		if code := goalCall("rule rm", "goal.deleteRule", map[string]any{"id": goalID, "ruleId": ruleID}, &out); code != 0 {
			return code
		}
		if !out.Deleted {
			fmt.Printf("goal %d has no rule %d\n", goalID, ruleID)
			return 0
		}
		fmt.Printf("removed rule %d; calls it already holds keep their window\n", ruleID)
		return 0
	}
	fmt.Fprintf(os.Stderr, "smind goal rule: unknown subcommand %q\n%s\n", args[0], goalUsage)
	return 2
}

func cmdGoalRuleList(args []string) int {
	fs := flag.NewFlagSet("goal rule ls", flag.ContinueOnError)
	asJSON := fs.Bool("json", false, "output JSON")
	id, code := goalID("rule ls", fs, args)
	if code != 0 {
		return code
	}
	var out struct {
		Rules []goalRuleCLI `json:"rules"`
	}
	if code := goalCall("rule ls", "goal.rules", map[string]any{"id": id}, &out); code != 0 {
		return code
	}
	if *asJSON {
		return printJSON(out)
	}
	if len(out.Rules) == 0 {
		fmt.Println("no standing rules on this goal")
		return 0
	}
	w := tabwriter.NewWriter(os.Stdout, 0, 2, 2, ' ', 0)
	fmt.Fprintln(w, "ID\tCONNECTION\tCLASS\tWINDOW\tTODAY")
	for _, r := range out.Rules {
		fmt.Fprintf(w, "%d\t%s\t%s\t%ds\t%d/%d\n", r.ID, r.Connection, r.Class, r.CancelWindowSeconds, r.UsedToday, r.DailyCap)
	}
	return flushTab(w)
}

func cmdGoalRuleAdd(args []string) int {
	fs := flag.NewFlagSet("goal rule add", flag.ContinueOnError)
	conn := fs.String("connection", "", "the connection (MCP server) the rule covers")
	class := fs.String("class", "", "draft, send_private or publish; money and legal are refused")
	dailyCap := fs.Int("cap", 0, "how many calls a day (UTC) the rule lets run")
	window := fs.Int("window", 0, "the cancel window in seconds (default 600)")
	asJSON := fs.Bool("json", false, "output JSON")
	id, code := goalID("rule add", fs, args)
	if code != 0 {
		return code
	}
	rule := map[string]any{"connection": *conn, "class": *class, "dailyCap": *dailyCap, "cancelWindowSeconds": *window}
	var out struct {
		Rule goalRuleCLI `json:"rule"`
	}
	if code := goalCall("rule add", "goal.addRule", map[string]any{"id": id, "rule": rule}, &out); code != 0 {
		return code
	}
	if *asJSON {
		return printJSON(out)
	}
	r := out.Rule
	fmt.Printf("rule %d: %s calls on %s run after a %ds cancel window, up to %d a day\n", r.ID, r.Class, r.Connection, r.CancelWindowSeconds, r.DailyCap)
	return 0
}
