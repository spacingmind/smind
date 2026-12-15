package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"
)

// smind workflow (#1294): the Human's resumable workflows.

const workflowUsage = `usage:
  smind workflow save --workspace <id> --file <workflow.yaml>   create or replace (by name)
  smind workflow list [--workspace <id>] [--json]
  smind workflow show <id> [--json]                             the stored definition
  smind workflow delete <id>                                    runs stay
  smind workflow start <id> [--input <text>] [--json]            start a run
  smind workflow runs [--workspace <id>] [--workflow <id>] [--status running|done|failed|stopped] [--json]
  smind workflow run <runId> [--json]                           current step and step history
  smind workflow retry <runId>                                  run the failed step again, alone
  smind workflow stop <runId> [--reason <text>]
A workflow is a list of steps (id, profile, brief, expect: handoff|verdict,
onFailure: stop|continue); each step is a chat on the run's task.`

type workflowCLIStep struct {
	StepIndex  int        `json:"stepIndex"`
	StepID     string     `json:"stepId"`
	Attempt    int        `json:"attempt"`
	Status     string     `json:"status"`
	ChatID     int64      `json:"chatId"`
	AgentRunID string     `json:"agentRunId"`
	Summary    string     `json:"summary"`
	Note       string     `json:"note"`
	StartedAt  time.Time  `json:"startedAt"`
	EndedAt    *time.Time `json:"endedAt"`
}

type workflowCLIRun struct {
	ID          int64      `json:"id"`
	WorkflowID  *int64     `json:"workflowId"`
	WorkspaceID int64      `json:"workspaceId"`
	Name        string     `json:"name"`
	Status      string     `json:"status"`
	CurrentStep int        `json:"currentStep"`
	TaskID      int64      `json:"taskId"`
	Origin      string     `json:"origin"`
	Error       string     `json:"error"`
	StartedAt   time.Time  `json:"startedAt"`
	EndedAt     *time.Time `json:"endedAt"`
	Definition  string     `json:"definition"`
}

type workflowCLIRunView struct {
	Run   workflowCLIRun    `json:"run"`
	Steps []workflowCLIStep `json:"steps"`
}

type workflowCLIDef struct {
	ID          int64     `json:"id"`
	WorkspaceID int64     `json:"workspaceId"`
	Name        string    `json:"name"`
	Definition  string    `json:"definition"`
	Steps       int       `json:"steps"`
	UpdatedAt   time.Time `json:"updatedAt"`
}

func cmdWorkflow(args []string) int {
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, workflowUsage)
		return 2
	}
	sub, rest := args[0], args[1:]
	switch sub {
	case "save":
		return cmdWorkflowSave(rest)
	case "list", "ls":
		return cmdWorkflowList(rest)
	case "show", "get":
		return cmdWorkflowShow(rest)
	case "delete", "rm":
		return cmdWorkflowDelete(rest)
	case "start":
		return cmdWorkflowStart(rest)
	case "runs":
		return cmdWorkflowRuns(rest)
	case "run":
		return cmdWorkflowRun(rest)
	case "retry":
		return cmdWorkflowRunAct("retry", "workflow.retry", rest)
	case "stop":
		return cmdWorkflowRunAct("stop", "workflow.stop", rest)
	case "-h", "--help", "help":
		fmt.Println(workflowUsage)
		return 0
	}
	fmt.Fprintf(os.Stderr, "smind workflow: unknown subcommand %q\n%s\n", sub, workflowUsage)
	return 2
}

func workflowCall(sub, method string, params, out any) int {
	client, err := dialDaemon(context.Background())
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	defer client.Close()
	if err := client.Call(context.Background(), method, params, out); err != nil {
		fmt.Fprintf(os.Stderr, "workflow %s: %v\n", sub, err)
		return 1
	}
	return 0
}

// workflowFlags parses fs allowing flags anywhere; it returns the positional
// arguments, or prints the error and returns ok=false.
func workflowFlags(sub string, fs *flag.FlagSet, args []string) ([]string, bool) {
	fs.SetOutput(ioDiscard{})
	var pos []string
	for {
		if err := fs.Parse(args); err != nil {
			fmt.Fprintf(os.Stderr, "workflow %s: %v\n%s\n", sub, err, workflowUsage)
			return nil, false
		}
		args = fs.Args()
		if len(args) == 0 {
			return pos, true
		}
		pos = append(pos, args[0])
		args = args[1:]
	}
}

func workflowID(sub string, pos []string, what string) (int64, bool) {
	if len(pos) != 1 {
		fmt.Fprintf(os.Stderr, "workflow %s: one %s id is required\n", sub, what)
		return 0, false
	}
	id, err := strconv.ParseInt(pos[0], 10, 64)
	if err != nil || id <= 0 {
		fmt.Fprintf(os.Stderr, "workflow %s: %q is not a %s id\n", sub, pos[0], what)
		return 0, false
	}
	return id, true
}

func cmdWorkflowSave(args []string) int {
	fs := flag.NewFlagSet("workflow save", flag.ContinueOnError)
	ws := fs.Int64("workspace", 0, "")
	file := fs.String("file", "", "")
	if _, ok := workflowFlags("save", fs, args); !ok {
		return 2
	}
	if *ws <= 0 || *file == "" {
		fmt.Fprintln(os.Stderr, "workflow save: --workspace and --file are required")
		return 2
	}
	b, err := os.ReadFile(*file)
	if err != nil {
		fmt.Fprintf(os.Stderr, "workflow save: %v\n", err)
		return 1
	}
	var out struct {
		Workflow workflowCLIDef `json:"workflow"`
		Created  bool           `json:"created"`
	}
	if code := workflowCall("save", "workflow.save", map[string]any{"workspaceId": *ws, "definition": string(b)}, &out); code != 0 {
		return code
	}
	verb := "updated"
	if out.Created {
		verb = "created"
	}
	fmt.Printf("workflow %d %q %s (%d steps)\n", out.Workflow.ID, out.Workflow.Name, verb, out.Workflow.Steps)
	return 0
}

func cmdWorkflowList(args []string) int {
	fs := flag.NewFlagSet("workflow list", flag.ContinueOnError)
	ws := fs.Int64("workspace", 0, "")
	asJSON := fs.Bool("json", false, "")
	if _, ok := workflowFlags("list", fs, args); !ok {
		return 2
	}
	var out struct {
		Workflows []workflowCLIDef `json:"workflows"`
	}
	if code := workflowCall("list", "workflow.list", map[string]any{"workspaceId": *ws}, &out); code != 0 {
		return code
	}
	if *asJSON {
		return printJSON(out)
	}
	if len(out.Workflows) == 0 {
		fmt.Println("no workflows")
		return 0
	}
	tw := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
	fmt.Fprintln(tw, "ID\tWORKSPACE\tNAME\tSTEPS\tUPDATED")
	for _, w := range out.Workflows {
		fmt.Fprintf(tw, "%d\t%d\t%s\t%d\t%s\n", w.ID, w.WorkspaceID, w.Name, w.Steps, w.UpdatedAt.Local().Format("2006-01-02 15:04"))
	}
	_ = tw.Flush()
	return 0
}

func cmdWorkflowShow(args []string) int {
	fs := flag.NewFlagSet("workflow show", flag.ContinueOnError)
	asJSON := fs.Bool("json", false, "")
	pos, ok := workflowFlags("show", fs, args)
	if !ok {
		return 2
	}
	id, ok := workflowID("show", pos, "workflow")
	if !ok {
		return 2
	}
	var out workflowCLIDef
	if code := workflowCall("show", "workflow.get", map[string]any{"id": id}, &out); code != 0 {
		return code
	}
	if *asJSON {
		return printJSON(out)
	}
	fmt.Printf("workflow %d %q (workspace %d, %d steps)\n", out.ID, out.Name, out.WorkspaceID, out.Steps)
	var def any
	if json.Unmarshal([]byte(out.Definition), &def) == nil {
		b, _ := json.MarshalIndent(def, "", "  ")
		fmt.Println(string(b))
	}
	return 0
}

func cmdWorkflowDelete(args []string) int {
	fs := flag.NewFlagSet("workflow delete", flag.ContinueOnError)
	pos, ok := workflowFlags("delete", fs, args)
	if !ok {
		return 2
	}
	id, ok := workflowID("delete", pos, "workflow")
	if !ok {
		return 2
	}
	var out map[string]any
	if code := workflowCall("delete", "workflow.delete", map[string]any{"id": id}, &out); code != 0 {
		return code
	}
	fmt.Printf("workflow %d deleted (its runs stay)\n", id)
	return 0
}

func cmdWorkflowStart(args []string) int {
	fs := flag.NewFlagSet("workflow start", flag.ContinueOnError)
	input := fs.String("input", "", "")
	asJSON := fs.Bool("json", false, "")
	pos, ok := workflowFlags("start", fs, args)
	if !ok {
		return 2
	}
	id, ok := workflowID("start", pos, "workflow")
	if !ok {
		return 2
	}
	var out workflowCLIRunView
	if code := workflowCall("start", "workflow.start", map[string]any{"id": id, "input": *input}, &out); code != 0 {
		return code
	}
	if *asJSON {
		return printJSON(out)
	}
	printWorkflowRun(out)
	return 0
}

func cmdWorkflowRuns(args []string) int {
	fs := flag.NewFlagSet("workflow runs", flag.ContinueOnError)
	ws := fs.Int64("workspace", 0, "")
	wf := fs.Int64("workflow", 0, "")
	status := fs.String("status", "", "")
	asJSON := fs.Bool("json", false, "")
	if _, ok := workflowFlags("runs", fs, args); !ok {
		return 2
	}
	var out struct {
		Runs []workflowCLIRun `json:"runs"`
	}
	if code := workflowCall("runs", "workflow.runs", map[string]any{"workspaceId": *ws, "workflowId": *wf, "status": *status}, &out); code != 0 {
		return code
	}
	if *asJSON {
		return printJSON(out)
	}
	if len(out.Runs) == 0 {
		fmt.Println("no workflow runs")
		return 0
	}
	tw := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
	fmt.Fprintln(tw, "RUN\tWORKFLOW\tSTATUS\tSTEP\tTASK\tSTARTED")
	for _, r := range out.Runs {
		fmt.Fprintf(tw, "%d\t%s\t%s\t%d\t%d\t%s\n", r.ID, r.Name, r.Status, r.CurrentStep+1, r.TaskID, r.StartedAt.Local().Format("2006-01-02 15:04"))
	}
	_ = tw.Flush()
	return 0
}

func cmdWorkflowRun(args []string) int {
	fs := flag.NewFlagSet("workflow run", flag.ContinueOnError)
	asJSON := fs.Bool("json", false, "")
	pos, ok := workflowFlags("run", fs, args)
	if !ok {
		return 2
	}
	id, ok := workflowID("run", pos, "run")
	if !ok {
		return 2
	}
	var out workflowCLIRunView
	if code := workflowCall("run", "workflow.run", map[string]any{"id": id}, &out); code != 0 {
		return code
	}
	if *asJSON {
		return printJSON(out)
	}
	printWorkflowRun(out)
	return 0
}

func cmdWorkflowRunAct(sub, method string, args []string) int {
	fs := flag.NewFlagSet("workflow "+sub, flag.ContinueOnError)
	reason := fs.String("reason", "", "")
	pos, ok := workflowFlags(sub, fs, args)
	if !ok {
		return 2
	}
	id, ok := workflowID(sub, pos, "run")
	if !ok {
		return 2
	}
	var out workflowCLIRunView
	if code := workflowCall(sub, method, map[string]any{"id": id, "reason": *reason}, &out); code != 0 {
		return code
	}
	printWorkflowRun(out)
	return 0
}

func printWorkflowRun(v workflowCLIRunView) {
	r := v.Run
	var def struct {
		Steps []json.RawMessage `json:"steps"`
	}
	_ = json.Unmarshal([]byte(r.Definition), &def)
	line := fmt.Sprintf("workflow run %d %q: %s, step %d of %d", r.ID, r.Name, r.Status, r.CurrentStep+1, len(def.Steps))
	if r.TaskID > 0 {
		line += fmt.Sprintf(" (task %d)", r.TaskID)
	}
	fmt.Println(line)
	if r.Error != "" {
		fmt.Printf("  %s\n", r.Error)
	}
	for _, s := range v.Steps {
		detail := s.Summary
		if s.Note != "" {
			detail = s.Note
		}
		if detail != "" {
			detail = ": " + strings.Join(strings.Fields(detail), " ")
		}
		fmt.Printf("  %d. %s #%d %s (chat %d)%s\n", s.StepIndex+1, s.StepID, s.Attempt, s.Status, s.ChatID, detail)
	}
}
