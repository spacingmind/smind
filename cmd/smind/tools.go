package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"text/tabwriter"

	"github.com/spacingmind/smind/internal/config"
	"github.com/spacingmind/smind/internal/toolsets"
)

const cmdToolsUsage = `usage:
  smind tools [ls] [--json]        list the optional tool sets and which are on
  smind tools enable <id>...       turn sets on ("all" for every set that lifts no protection)
  smind tools disable <id>...      turn sets off ("all" for every set)

Every set is off until you turn it on. Agents get a set's tools from their next
run; learning needs a daemon restart. Some sets lift a protection, as the list
says: name those to turn them on. Inside an agent run enable and disable are
refused.`

// cmdTools implements `smind tools`: the one place to see and switch the
// optional workflows (internal/toolsets). It edits config.yaml like `smind
// config set`, so it also works while the daemon is stopped.
func cmdTools(args []string) int { return runTools(args, os.Stdout, os.Stderr) }

func runTools(args []string, stdout, stderr io.Writer) int {
	verb := "ls"
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		verb, args = args[0], args[1:]
	}
	switch verb {
	case "ls", "list":
		return toolsLs(args, stdout, stderr)
	case "enable", "disable":
		return toolsSet(verb, args, stdout, stderr)
	case "help":
		fmt.Fprintln(stdout, cmdToolsUsage)
		return 0
	}
	fmt.Fprintf(stderr, "smind tools: unknown subcommand %q\n%s\n", verb, cmdToolsUsage)
	return 2
}

func toolsLs(args []string, stdout, stderr io.Writer) int {
	asJSON := false
	for _, a := range args {
		switch a {
		case "--json":
			asJSON = true
		case "-h", "--help":
			fmt.Fprintln(stdout, cmdToolsUsage)
			return 0
		default:
			fmt.Fprintf(stderr, "smind tools ls: unexpected argument %q\n%s\n", a, cmdToolsUsage)
			return 2
		}
	}
	rows := toolSetsReply{Sets: []toolSetRow{}}
	for _, s := range toolsets.All() {
		ck, _ := config.LookupConfigKey(s.Key)
		rows.Sets = append(rows.Sets, toolSetRow{ID: s.ID, Title: s.Title, Summary: s.Summary, Key: s.Key,
			Enabled: toolsets.On(s.ID), Restart: ck.Restart, Tools: append([]string{}, s.Tools...), Loosens: s.Loosens})
	}
	if asJSON {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(rows); err != nil {
			fmt.Fprintf(stderr, "smind tools ls: %v\n", err)
			return 1
		}
		return 0
	}
	w := tabwriter.NewWriter(stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "ID\tSTATE\tWHAT IT DOES")
	for _, s := range rows.Sets {
		state := "off"
		if s.Enabled {
			state = "on"
		}
		summary := s.Summary
		if s.Loosens {
			summary += " Lifts a protection."
		}
		fmt.Fprintf(w, "%s\t%s\t%s\n", s.ID, state, summary)
	}
	_ = w.Flush()
	fmt.Fprintln(stdout, "\nTurn one on with: smind tools enable <id>")
	return 0
}

func toolsSet(verb string, ids []string, stdout, stderr io.Writer) int {
	if len(ids) == 0 {
		fmt.Fprintf(stderr, "smind tools %s: which set?\n%s\n", verb, cmdToolsUsage)
		return 2
	}
	var picked []toolsets.Set
	var left []string // sets "all" does not turn on
	for _, id := range ids {
		if id == "all" {
			picked = slices.DeleteFunc(toolsets.All(), func(s toolsets.Set) bool {
				skip := verb == "enable" && s.Loosens && !slices.Contains(ids, s.ID)
				if skip {
					left = append(left, s.ID)
				}
				return skip
			})
			break
		}
		s, ok := toolsets.Lookup(id)
		if !ok {
			fmt.Fprintf(stderr, "smind tools %s: no tool set %q (run: smind tools)\n", verb, id)
			return 2
		}
		picked = append(picked, s)
	}
	value, state := "true", "on"
	if verb == "disable" {
		value, state = "false", "off"
	}
	for _, s := range picked {
		if err := config.Set(s.Key, value); err != nil {
			fmt.Fprintf(stderr, "smind tools %s %s: %v\n", verb, s.ID, err)
			return 1
		}
		note := ""
		if ck, ok := config.LookupConfigKey(s.Key); ok && ck.Restart {
			note = " (after the daemon restarts)"
		}
		fmt.Fprintf(stdout, "%s: %s%s\n", s.ID, state, note)
	}
	if len(left) > 0 {
		fmt.Fprintf(stdout, "Not turned on, because each lifts a protection: %s. Name one to turn it on.\n", strings.Join(left, ", "))
	}
	return 0
}
