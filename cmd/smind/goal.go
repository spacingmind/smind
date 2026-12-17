package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/spacingmind/smind/internal/goal"
)

// smind goal (#1572): the Human's goals. ls, show and export read; every
// other verb is human-only (the CLI refuses it in an agent run and the
// daemon refuses an agent caller).

const goalUsage = `usage:
  smind goal ls [--state <state>] [--parent <id>] [--roots] [--json]
  smind goal show <id> [--json]
  smind goal create --title <text> [--parent <id>] [--pack <name>] [--criteria <text>] [--deadline <YYYY-MM-DD>] [--budget <usd>] [--weight 1-10] [--autonomy L0|L1|L2|L3] [--connections a,b] [--json]
  smind goal edit <id> [--title ...] [--pack ...] [--criteria ...] [--deadline ...|--clear-deadline] [--budget ...|--clear-budget] [--weight ...|--clear-weight] [--autonomy ...] [--connections a,b] [--json]
  smind goal activate|pause|resume|stop|met|missed <id> [--json]
  smind goal export [<id>] [-o <file>]
  smind goal import <file|-> [--parent <id>] [--json]
  smind goal outbound <id> [--limit <n>] [--json]
  smind goal class ls [--tool <name>] [--json]
  smind goal class set <tool|mcp__<server>__*> read|draft|send_private|publish|money|legal
  smind goal class rm <tool|mcp__<server>__*>
  smind goal rule ls <id> [--json]
  smind goal rule add <id> --connection <name> --class draft|send_private|publish --cap <n> [--window <seconds>] [--json]
  smind goal rule rm <id> <rule id>
A new goal starts as a draft. Stopping a goal stops its unfinished children.
Import creates every goal in the file as a draft. outbound lists the MCP calls
above read that a goal's agents asked to make. class sets the action class of an
MCP tool or a whole server; an agent of a goal never makes a money or legal call,
and a tool with no row is classed by its verb (unknown verbs are legal). rule
lets one kind of call above a goal's grant run after a cancel window (default
10 minutes), up to a daily cap; cancel a held call in the Inbox or on mobile.
All but ls, show, export, outbound, class ls and rule ls are human-only.`

type goalCLI struct {
	ID          int64      `json:"id"`
	ParentID    *int64     `json:"parentId,omitempty"`
	Title       string     `json:"title"`
	Pack        string     `json:"pack,omitempty"`
	Criteria    string     `json:"criteria,omitempty"`
	Deadline    *time.Time `json:"deadline,omitempty"`
	BudgetUSD   *float64   `json:"budgetUsd,omitempty"`
	Autonomy    string     `json:"autonomy,omitempty"`
	Connections []string   `json:"connections,omitempty"`
	Weight      *int       `json:"weight,omitempty"`
	State       string     `json:"state"`
	CreatedAt   time.Time  `json:"createdAt"`
	UpdatedAt   time.Time  `json:"updatedAt"`
}

// goalStateVerbs maps a state verb to the state it moves a goal to.
var goalStateVerbs = map[string]string{
	"activate": "active", "pause": "paused", "resume": "active",
	"stop": "stopped", "met": "met", "missed": "missed",
}

func cmdGoal(args []string) int {
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, goalUsage)
		return 2
	}
	switch args[0] {
	case "ls", "list":
		return cmdGoalList(args[1:])
	case "show", "get":
		return cmdGoalShow(args[1:])
	case "create", "new":
		return cmdGoalCreate(args[1:])
	case "edit":
		return cmdGoalEdit(args[1:])
	case "activate", "pause", "resume", "stop", "met", "missed":
		return cmdGoalSetState(args[0], args[1:])
	case "export":
		return cmdGoalExport(args[1:])
	case "import":
		return cmdGoalImport(args[1:], os.Stdin)
	case "outbound":
		return cmdGoalOutbound(args[1:])
	case "class":
		return cmdGoalClass(args[1:])
	case "rule":
		return cmdGoalRule(args[1:])
	case "-h", "--help", "help":
		fmt.Println(goalUsage)
		return 0
	}
	fmt.Fprintf(os.Stderr, "smind goal: unknown subcommand %q\n%s\n", args[0], goalUsage)
	return 2
}

func goalCall(sub, method string, params, out any) int {
	client, err := dialDaemon(context.Background())
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	defer client.Close()
	if err := client.Call(context.Background(), method, params, out); err != nil {
		fmt.Fprintf(os.Stderr, "smind goal %s: %v\n", sub, err)
		return 1
	}
	return 0
}

// goalID takes the one positional <id> a verb needs; flags may come before or
// after it.
func goalID(sub string, fs *flag.FlagSet, args []string) (int64, int) {
	var pos []string
	rest := args
	for {
		if err := fs.Parse(rest); err != nil {
			return 0, 2
		}
		if fs.NArg() == 0 {
			break
		}
		pos = append(pos, fs.Arg(0))
		rest = fs.Args()[1:]
	}
	if len(pos) != 1 {
		fmt.Fprintf(os.Stderr, "smind goal %s: want one goal id\n%s\n", sub, goalUsage)
		return 0, 2
	}
	id, err := strconv.ParseInt(pos[0], 10, 64)
	if err != nil || id <= 0 {
		fmt.Fprintf(os.Stderr, "smind goal %s: %q is not a goal id\n", sub, pos[0])
		return 0, 2
	}
	return id, 0
}

func cmdGoalList(args []string) int {
	fs := flag.NewFlagSet("goal ls", flag.ContinueOnError)
	state := fs.String("state", "", "only goals in this state")
	parent := fs.Int64("parent", 0, "only the direct children of this goal")
	roots := fs.Bool("roots", false, "only goals with no parent")
	asJSON := fs.Bool("json", false, "output JSON")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	params := map[string]any{"state": *state, "roots": *roots}
	if *parent > 0 {
		params["parentId"] = *parent
	}
	var out struct {
		Goals []goalCLI `json:"goals"`
	}
	if code := goalCall("ls", "goal.list", params, &out); code != 0 {
		return code
	}
	if *asJSON {
		return printJSON(out)
	}
	if len(out.Goals) == 0 {
		fmt.Println("no goals")
		return 0
	}
	tw := tabwriter.NewWriter(os.Stdout, 0, 2, 2, ' ', 0)
	fmt.Fprintln(tw, "ID\tPARENT\tSTATE\tAUTONOMY\tDEADLINE\tTITLE")
	for _, g := range out.Goals {
		parent, deadline := "-", "-"
		if g.ParentID != nil {
			parent = strconv.FormatInt(*g.ParentID, 10)
		}
		if g.Deadline != nil {
			deadline = g.Deadline.UTC().Format("2006-01-02")
		}
		fmt.Fprintf(tw, "%d\t%s\t%s\t%s\t%s\t%s\n", g.ID, parent, g.State, g.Autonomy, deadline, g.Title)
	}
	tw.Flush()
	return 0
}

func cmdGoalShow(args []string) int {
	fs := flag.NewFlagSet("goal show", flag.ContinueOnError)
	asJSON := fs.Bool("json", false, "output JSON")
	id, code := goalID("show", fs, args)
	if code != 0 {
		return code
	}
	var out struct {
		Goal     goalCLI   `json:"goal"`
		Children []goalCLI `json:"children"`
	}
	if code := goalCall("show", "goal.get", map[string]any{"id": id}, &out); code != 0 {
		return code
	}
	if *asJSON {
		return printJSON(out)
	}
	printGoal(out.Goal)
	if len(out.Children) > 0 {
		fmt.Println("children:")
		for _, c := range out.Children {
			fmt.Printf("  %d  %s  %s\n", c.ID, c.State, c.Title)
		}
	}
	return 0
}

func printGoal(g goalCLI) {
	fmt.Printf("goal %d: %s\n", g.ID, g.Title)
	fmt.Printf("  state:       %s\n", g.State)
	fmt.Printf("  autonomy:    %s\n", g.Autonomy)
	if g.ParentID != nil {
		fmt.Printf("  parent:      %d\n", *g.ParentID)
	}
	if g.Pack != "" {
		fmt.Printf("  pack:        %s\n", g.Pack)
	}
	if g.Deadline != nil {
		fmt.Printf("  deadline:    %s\n", g.Deadline.UTC().Format("2006-01-02"))
	}
	if g.BudgetUSD != nil {
		fmt.Printf("  budget:      $%.2f\n", *g.BudgetUSD)
	}
	if g.Weight != nil {
		fmt.Printf("  weight:      %d\n", *g.Weight)
	}
	if len(g.Connections) > 0 {
		fmt.Printf("  connections: %s\n", strings.Join(g.Connections, ", "))
	}
	if g.Criteria != "" {
		fmt.Printf("  criteria:\n    %s\n", strings.ReplaceAll(g.Criteria, "\n", "\n    "))
	}
}

// goalFieldFlags are the field flags create and edit share.
type goalFieldFlags struct {
	fs                         *flag.FlagSet
	title, pack, criteria      *string
	deadline, autonomy, conns  *string
	budget                     *float64
	weight                     *int
	clearDeadline, clearBudget *bool
	clearWeight                *bool
	asJSON                     *bool
}

func newGoalFieldFlags(name string, edit bool) *goalFieldFlags {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	f := &goalFieldFlags{fs: fs}
	f.title = fs.String("title", "", "one-line title")
	f.pack = fs.String("pack", "", "owning function (pack)")
	f.criteria = fs.String("criteria", "", "success criteria: a criteria script or metric reference (- reads stdin)")
	f.deadline = fs.String("deadline", "", "deadline day (YYYY-MM-DD) or RFC 3339 time")
	f.budget = fs.Float64("budget", 0, "budget in USD")
	f.weight = fs.Int("weight", 0, "share weight among active goals, 1 to 10 (unset counts as 1)")
	f.autonomy = fs.String("autonomy", "", "L0 (default), L1, L2 or L3")
	f.conns = fs.String("connections", "", "granted connections, comma-separated: name (read) or name=class (up to send_private or publish)")
	f.asJSON = fs.Bool("json", false, "output JSON")
	if edit {
		f.clearDeadline = fs.Bool("clear-deadline", false, "remove the deadline")
		f.clearBudget = fs.Bool("clear-budget", false, "remove the budget")
		f.clearWeight = fs.Bool("clear-weight", false, "remove the weight")
	}
	return f
}

func (f *goalFieldFlags) visited() map[string]bool {
	set := map[string]bool{}
	f.fs.Visit(func(fl *flag.Flag) { set[fl.Name] = true })
	return set
}

func splitConnections(s string) []string {
	out := []string{}
	for _, c := range strings.Split(s, ",") {
		if c = strings.TrimSpace(c); c != "" {
			out = append(out, c)
		}
	}
	return out
}

func readCriteria(v string, stdin io.Reader) (string, error) {
	if v != "-" {
		return v, nil
	}
	b, err := io.ReadAll(io.LimitReader(stdin, 1<<20))
	return string(b), err
}

// goalDeadline reads the --deadline flag the way the daemon stores it.
func goalDeadline(s string) (string, error) {
	t, err := goal.ParseDeadline(s)
	if err != nil {
		return "", err
	}
	return t.Format(time.RFC3339), nil
}

func cmdGoalCreate(args []string) int {
	f := newGoalFieldFlags("goal create", false)
	parent := f.fs.Int64("parent", 0, "create the goal under this goal")
	if err := f.fs.Parse(args); err != nil {
		return 2
	}
	if f.fs.NArg() > 0 {
		fmt.Fprintf(os.Stderr, "smind goal create: unexpected argument %q\n%s\n", f.fs.Arg(0), goalUsage)
		return 2
	}
	if strings.TrimSpace(*f.title) == "" {
		fmt.Fprintf(os.Stderr, "smind goal create: --title is required\n%s\n", goalUsage)
		return 2
	}
	set := f.visited()
	g := map[string]any{"title": *f.title, "pack": *f.pack, "autonomy": *f.autonomy}
	criteria, err := readCriteria(*f.criteria, os.Stdin)
	if err != nil {
		fmt.Fprintf(os.Stderr, "smind goal create: read stdin: %v\n", err)
		return 1
	}
	g["criteria"] = criteria
	if set["deadline"] {
		d, err := goalDeadline(*f.deadline)
		if err != nil {
			fmt.Fprintf(os.Stderr, "smind goal create: %v\n", err)
			return 2
		}
		g["deadline"] = d
	}
	if set["budget"] {
		g["budgetUsd"] = *f.budget
	}
	if set["weight"] {
		g["weight"] = *f.weight
	}
	if set["connections"] {
		g["connections"] = splitConnections(*f.conns)
	}
	params := map[string]any{"goal": g}
	if *parent > 0 {
		params["parentId"] = *parent
	}
	var out struct {
		Goal goalCLI `json:"goal"`
	}
	if code := goalCall("create", "goal.create", params, &out); code != 0 {
		return code
	}
	if *f.asJSON {
		return printJSON(out)
	}
	fmt.Printf("created goal %d (draft): %s\n", out.Goal.ID, out.Goal.Title)
	return 0
}

func cmdGoalEdit(args []string) int {
	f := newGoalFieldFlags("goal edit", true)
	id, code := goalID("edit", f.fs, args)
	if code != 0 {
		return code
	}
	set := f.visited()
	e := map[string]any{}
	for name, v := range map[string]*string{"title": f.title, "pack": f.pack, "autonomy": f.autonomy} {
		if set[name] {
			e[name] = *v
		}
	}
	if set["criteria"] {
		c, err := readCriteria(*f.criteria, os.Stdin)
		if err != nil {
			fmt.Fprintf(os.Stderr, "smind goal edit: read stdin: %v\n", err)
			return 1
		}
		e["criteria"] = c
	}
	if set["deadline"] {
		d, err := goalDeadline(*f.deadline)
		if err != nil {
			fmt.Fprintf(os.Stderr, "smind goal edit: %v\n", err)
			return 2
		}
		e["deadline"] = d
	}
	if set["clear-deadline"] && *f.clearDeadline {
		e["clearDeadline"] = true
	}
	if set["budget"] {
		e["budgetUsd"] = *f.budget
	}
	if set["clear-budget"] && *f.clearBudget {
		e["clearBudget"] = true
	}
	if set["weight"] {
		e["weight"] = *f.weight
	}
	if set["clear-weight"] && *f.clearWeight {
		e["clearWeight"] = true
	}
	if set["connections"] {
		e["connections"] = splitConnections(*f.conns)
	}
	if len(e) == 0 {
		fmt.Fprintf(os.Stderr, "smind goal edit: name at least one field to change\n%s\n", goalUsage)
		return 2
	}
	var out struct {
		Goal goalCLI `json:"goal"`
	}
	if code := goalCall("edit", "goal.edit", map[string]any{"id": id, "edit": e}, &out); code != 0 {
		return code
	}
	if *f.asJSON {
		return printJSON(out)
	}
	printGoal(out.Goal)
	return 0
}

func cmdGoalSetState(verb string, args []string) int {
	fs := flag.NewFlagSet("goal "+verb, flag.ContinueOnError)
	asJSON := fs.Bool("json", false, "output JSON")
	id, code := goalID(verb, fs, args)
	if code != 0 {
		return code
	}
	var out struct {
		Goal    goalCLI   `json:"goal"`
		Stopped []goalCLI `json:"stopped"`
	}
	if code := goalCall(verb, "goal.setState", map[string]any{"id": id, "state": goalStateVerbs[verb]}, &out); code != 0 {
		return code
	}
	if *asJSON {
		return printJSON(out)
	}
	fmt.Printf("goal %d is %s: %s\n", out.Goal.ID, out.Goal.State, out.Goal.Title)
	for _, s := range out.Stopped {
		fmt.Printf("  also stopped goal %d: %s\n", s.ID, s.Title)
	}
	return 0
}

func cmdGoalExport(args []string) int {
	fs := flag.NewFlagSet("goal export", flag.ContinueOnError)
	outPath := fs.String("o", "", "write the YAML to this file instead of stdout")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	params := map[string]any{}
	if fs.NArg() > 1 {
		fmt.Fprintf(os.Stderr, "smind goal export: want at most one goal id\n%s\n", goalUsage)
		return 2
	}
	if fs.NArg() == 1 {
		id, err := strconv.ParseInt(fs.Arg(0), 10, 64)
		if err != nil || id <= 0 {
			fmt.Fprintf(os.Stderr, "smind goal export: %q is not a goal id\n", fs.Arg(0))
			return 2
		}
		params["id"] = id
	}
	var out struct {
		YAML  string `json:"yaml"`
		Count int    `json:"count"`
	}
	if code := goalCall("export", "goal.export", params, &out); code != 0 {
		return code
	}
	if *outPath == "" {
		fmt.Print(out.YAML)
		return 0
	}
	if err := os.WriteFile(*outPath, []byte(out.YAML), 0o600); err != nil {
		fmt.Fprintf(os.Stderr, "smind goal export: %v\n", err)
		return 1
	}
	fmt.Printf("wrote %d goals to %s\n", out.Count, *outPath)
	return 0
}

func cmdGoalImport(args []string, stdin io.Reader) int {
	fs := flag.NewFlagSet("goal import", flag.ContinueOnError)
	parent := fs.Int64("parent", 0, "put the file's top goals under this goal")
	asJSON := fs.Bool("json", false, "output JSON")
	var pos []string
	rest := args
	for {
		if err := fs.Parse(rest); err != nil {
			return 2
		}
		if fs.NArg() == 0 {
			break
		}
		pos = append(pos, fs.Arg(0))
		rest = fs.Args()[1:]
	}
	if len(pos) != 1 {
		fmt.Fprintf(os.Stderr, "smind goal import: want one file (or - for stdin)\n%s\n", goalUsage)
		return 2
	}
	var (
		data []byte
		err  error
	)
	if pos[0] == "-" {
		data, err = io.ReadAll(io.LimitReader(stdin, 1<<20))
	} else {
		data, err = os.ReadFile(pos[0])
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "smind goal import: %v\n", err)
		return 1
	}
	params := map[string]any{"yaml": string(data)}
	if *parent > 0 {
		params["parentId"] = *parent
	}
	var out struct {
		Goals []goalCLI `json:"goals"`
	}
	if code := goalCall("import", "goal.import", params, &out); code != 0 {
		return code
	}
	if *asJSON {
		return printJSON(out)
	}
	fmt.Printf("imported %d goals as drafts\n", len(out.Goals))
	for _, g := range out.Goals {
		fmt.Printf("  %d  %s\n", g.ID, g.Title)
	}
	return 0
}
