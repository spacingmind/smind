package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/spacingmind/smind/internal/config"
	"github.com/spacingmind/smind/internal/eval"
	"github.com/spacingmind/smind/internal/store"
)

const cmdEvalUsage = `usage: smind eval run <set.yaml> --workspace <id> [--profile <id>] [--baseline <runId>] [--json]
       smind eval scheduled <set.yaml> --workspace <id> --profile <id> --budget-usd <amount> --max-cases <n> (--repo <owner/repo> --issue <number> | --dry-run)
       smind eval ls <set>
       smind eval show <set> <runId>                 (JSON export of one run)
       smind eval compare <set> <baselineRunId> [<runId>] [--json]   (default: the latest run)
       smind eval labels [--kind handoff|steward]    (the Human's review labels as JSON lines)

An eval set is a YAML file: name, optional base (git ref) and cases, each with an
id, a prompt and checks ({name, run}; the same go test / vitest commands a
validation contract allows). "run" and "scheduled" are LIVE ACTIONS: both start real
agent runs on the chosen profile and spend that provider's quota. Every case
runs as a task of the --workspace you name, so give it a workspace you keep for
evals; the case tasks stay there (archive them when done) so a failing case can
be diagnosed with its run id. Results are stored under <smind home>/eval/results.

"scheduled" compares with the last complete run and comments on one issue.
--dry-run still spends quota but skips publication and storage.

"labels" prints the labelled dataset the Human builds while reviewing: each
accepted/rejected handoff and each agree/disagree with a steward verdict, one
JSON object per line, oldest first.`

type evalIO struct {
	checks      eval.CheckRunner
	out, errOut io.Writer
	dial        func(context.Context) (daemonCaller, error)
	readFile    func(string) ([]byte, error)
	store       eval.Store
	publish     func(context.Context, string, int, string) error
	poll        time.Duration
}

func cmdEval(args []string) int {
	return runEval(args, evalIO{
		out: os.Stdout, errOut: os.Stderr, dial: dialDaemonCaller, readFile: os.ReadFile,
		store:   eval.Store{Dir: filepath.Join(config.Dir(), "eval", "results")},
		publish: publishEval, poll: 2 * time.Second,
	})
}

func runEval(args []string, env evalIO) int {
	if len(args) > 0 && args[0] == "scheduled" {
		return scheduledEval(args[1:], env)
	}
	asJSON := false
	var workspaceID, profileID int64
	baseline, kind := "", ""
	var rest []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		val := func() (string, bool) {
			if i+1 >= len(args) {
				fmt.Fprintf(env.errOut, "eval: %s requires a value\n", a)
				return "", false
			}
			i++
			return args[i], true
		}
		switch a {
		case "--json":
			asJSON = true
		case "--workspace", "--profile":
			v, ok := val()
			if !ok {
				return 2
			}
			n, err := strconv.ParseInt(v, 10, 64)
			if err != nil || n <= 0 {
				fmt.Fprintf(env.errOut, "eval: invalid %s %q\n", a, v)
				return 2
			}
			if a == "--workspace" {
				workspaceID = n
			} else {
				profileID = n
			}
		case "--baseline":
			v, ok := val()
			if !ok {
				return 2
			}
			baseline = v
		case "--kind":
			v, ok := val()
			if !ok {
				return 2
			}
			kind = v
		default:
			rest = append(rest, a)
		}
	}
	usage := func() int { fmt.Fprintln(env.errOut, cmdEvalUsage); return 2 }
	if len(rest) == 0 {
		return usage()
	}
	switch rest[0] {
	case "run":
		if len(rest) != 2 || workspaceID == 0 {
			return usage()
		}
		return evalRun(rest[1], workspaceID, profileID, baseline, asJSON, env)
	case "ls":
		if len(rest) != 2 {
			return usage()
		}
		ids, err := env.store.List(rest[1])
		if err != nil {
			fmt.Fprintf(env.errOut, "eval ls: %v\n", err)
			return 1
		}
		for _, id := range ids {
			fmt.Fprintln(env.out, id)
		}
		return 0
	case "show":
		if len(rest) != 3 {
			return usage()
		}
		r, err := env.store.Load(rest[1], rest[2])
		if err != nil {
			fmt.Fprintf(env.errOut, "eval show: %v\n", err)
			return 1
		}
		b, _ := r.JSON()
		fmt.Fprintln(env.out, string(b))
		return 0
	case "compare":
		if len(rest) < 3 || len(rest) > 4 {
			return usage()
		}
		return evalCompare(rest[1], rest[2], rest[3:], asJSON, env)
	case "labels":
		if len(rest) != 1 {
			return usage()
		}
		return evalLabels(kind, env)
	default:
		return usage()
	}
}

// evalLabels prints review.labels.export (#1284) as JSON lines, the format
// an eval harness reads one record at a time.
func evalLabels(kind string, env evalIO) int {
	client, err := env.dial(context.Background())
	if err != nil {
		fmt.Fprintln(env.errOut, err)
		return 1
	}
	defer client.Close()
	var res struct {
		Labels []json.RawMessage `json:"labels"`
	}
	if err := client.Call(context.Background(), "review.labels.export", map[string]any{"kind": kind}, &res); err != nil {
		fmt.Fprintf(env.errOut, "eval labels: %v\n", err)
		return 1
	}
	for _, l := range res.Labels {
		var b bytes.Buffer
		if err := json.Compact(&b, l); err != nil {
			fmt.Fprintf(env.errOut, "eval labels: %v\n", err)
			return 1
		}
		fmt.Fprintln(env.out, b.String())
	}
	return 0
}

func evalCompare(set, baseID string, cur []string, asJSON bool, env evalIO) int {
	base, err := env.store.Load(set, baseID)
	if err != nil {
		fmt.Fprintf(env.errOut, "eval compare: baseline: %v\n", err)
		return 1
	}
	curID := ""
	if len(cur) == 1 {
		curID = cur[0]
	} else {
		ids, err := env.store.List(set)
		if err != nil || len(ids) == 0 {
			fmt.Fprintln(env.errOut, "eval compare: no runs to compare")
			return 1
		}
		curID = ids[len(ids)-1]
	}
	c, err := env.store.Load(set, curID)
	if err != nil {
		fmt.Fprintf(env.errOut, "eval compare: %v\n", err)
		return 1
	}
	printDelta(env, eval.Compare(base, c), asJSON)
	return 0
}

func printDelta(env evalIO, d eval.Delta, asJSON bool) {
	if asJSON {
		b, _ := json.MarshalIndent(d, "", "  ")
		fmt.Fprintln(env.out, string(b))
		return
	}
	fmt.Fprintf(env.out, "%s: %s -> %s: %d regressed, %d fixed, cost %+.4f USD, time %+dms\n",
		d.Set, d.BaselineID, d.CurrentID, d.Regressed, d.Fixed, d.CostUSD, d.DurationMs)
	for _, c := range d.Cases {
		line := fmt.Sprintf("  %-10s %s", c.Change, c.ID)
		if c.FailKind != "" {
			line += " (" + c.FailKind + ")"
		}
		if c.RunID != "" && c.Current == eval.StatusFail {
			line += "  smind task logs " + c.RunID
		}
		fmt.Fprintln(env.out, line)
	}
}

func evalRun(setPath string, workspaceID, profileID int64, baseline string, asJSON bool, env evalIO) int {
	src, err := env.readFile(setPath)
	if err != nil {
		fmt.Fprintf(env.errOut, "eval run: %v\n", err)
		return 1
	}
	set, err := eval.ParseSet(src)
	if err != nil {
		fmt.Fprintf(env.errOut, "eval run: %v\n", err)
		return 1
	}
	var base eval.Result
	if baseline != "" {
		if base, err = env.store.Load(set.Name, baseline); err != nil {
			fmt.Fprintf(env.errOut, "eval run: baseline: %v\n", err)
			return 1
		}
	}
	client, err := env.dial(context.Background())
	if err != nil {
		fmt.Fprintln(env.errOut, err)
		return 1
	}
	defer client.Close()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	live := &liveEval{client: client, workspaceID: workspaceID, profileID: profileID, poll: env.poll}
	target := eval.Target{}
	if profileID != 0 {
		target.Profile = strconv.FormatInt(profileID, 10)
	}
	h := &eval.Harness{Worktrees: live, Agent: live}
	res, err := h.Run(ctx, set, target)
	if serr := env.store.Save(res); serr != nil {
		fmt.Fprintf(env.errOut, "eval run: save: %v\n", serr)
		return 1
	}
	if err != nil {
		fmt.Fprintf(env.errOut, "eval run: %v (partial result %s saved)\n", err, res.ID)
		return 1
	}
	if asJSON {
		b, _ := res.JSON()
		fmt.Fprintln(env.out, string(b))
	} else {
		fmt.Fprintf(env.out, "%s %s: %d passed, %d failed, %.4f USD, %dms\n", res.Set, res.ID, res.Passed, res.Failed, res.CostUSD, res.DurationMs)
		for _, c := range res.Cases {
			line := fmt.Sprintf("  %-4s %s", c.Status, c.ID)
			if c.FailureKind != "" {
				line += " (" + c.FailureKind + ")"
			}
			if c.RunLink != "" {
				line += "  " + c.RunLink
			}
			fmt.Fprintln(env.out, line)
		}
	}
	if baseline != "" {
		printDelta(env, eval.Compare(base, res), asJSON)
	}
	if res.Failed > 0 {
		return 1
	}
	return 0
}

// liveEval drives real runs through the daemon's existing RPCs: one task per
// case in the reserved workspace (the daemon gives it its own worktree), one
// run per task. It implements eval.Worktrees and eval.Agent.
type liveEval struct {
	client      daemonCaller
	workspaceID int64
	profileID   int64
	budget      *evalBudget
	poll        time.Duration
}

func (l *liveEval) Open(ctx context.Context, name, base string) (eval.Sandbox, error) {
	params := map[string]any{"workspaceId": l.workspaceID, "title": "eval " + name}
	if l.budget != nil {
		params["budgetUsd"] = l.budget.limit - l.budget.spent
	}
	if base != "" {
		params["baseRef"] = base
	}
	if l.profileID != 0 {
		params["profileId"] = l.profileID
	}
	var t store.Task
	if err := l.client.Call(ctx, "task.create", params, &t); err != nil {
		return eval.Sandbox{}, fmt.Errorf("task.create: %w", err)
	}
	if t.WorktreePath == nil || *t.WorktreePath == "" {
		return eval.Sandbox{}, fmt.Errorf("task %d has no worktree (the eval workspace must be a git workspace)", t.ID)
	}
	// No Close: the task and its worktree stay for diagnosis.
	return eval.Sandbox{Dir: *t.WorktreePath, TaskID: t.ID}, nil
}

func (l *liveEval) Run(ctx context.Context, sb eval.Sandbox, c eval.Case, _ eval.Target) (eval.AgentRun, error) {
	provider, model, mode, thinking := "", "", "", ""
	autoAccept := false
	params := map[string]any{"taskId": sb.TaskID, "prompt": c.Prompt}
	if l.profileID != 0 {
		var prof store.AgentProfile
		if err := l.client.Call(ctx, "profile.get", map[string]any{"id": l.profileID}, &prof); err != nil {
			return eval.AgentRun{}, fmt.Errorf("profile %d: %w", l.profileID, err)
		}
		provider, model, mode, thinking, autoAccept = prof.Provider, prof.Model, prof.PermissionMode, prof.ThinkingLevel, prof.AutoAccept
		params["profileId"] = l.profileID
	}
	if provider == "" {
		return eval.AgentRun{}, fmt.Errorf("--profile is required: it names the provider and model under test")
	}
	params["provider"] = provider
	for k, v := range map[string]string{"model": model, "permissionMode": mode, "thinkingLevel": thinking} {
		if v != "" {
			params[k] = v
		}
	}
	if autoAccept {
		params["autoAccept"] = true
	}
	var start struct {
		RunID string `json:"runId"`
	}
	// A start or polling error can leave a billable run behind. Fail closed.
	if l.budget != nil {
		l.budget.stop = unknownCost
	}
	if err := l.client.Call(ctx, "run.start", params, &start); err != nil {
		return eval.AgentRun{}, fmt.Errorf("run.start: %w", err)
	}
	finished := false
	if l.budget != nil {
		defer func() {
			if !finished {
				stopCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				defer cancel()
				if err := l.client.Call(stopCtx, "run.stop", map[string]any{"runId": start.RunID}, nil); err != nil {
					l.budget.stop += " (could not confirm agent stop)"
				}
			}
		}()
	}
	for {
		var rows []runSummaryRow
		if err := l.client.Call(ctx, "run.list", map[string]any{}, &rows); err != nil {
			return eval.AgentRun{RunID: start.RunID}, fmt.Errorf("run.list: %w", err)
		}
		for _, r := range rows {
			if r.ID != start.RunID {
				continue
			}
			switch r.Status {
			case "done", "error", "stopped", "interrupted":
				finished = true
				if l.budget != nil {
					l.budget.record(r)
				}
				return agentRunFromRow(r), nil
			default:
				if l.budget != nil && r.Usage != nil && r.Usage.CostUSD != nil && l.budget.spent+*r.Usage.CostUSD >= l.budget.limit {

					l.budget.record(r)
					return agentRunFromRow(r), nil
				}
			}
		}
		select {
		case <-ctx.Done():
			return eval.AgentRun{RunID: start.RunID}, ctx.Err()
		case <-time.After(l.poll):
		}
	}
}

// agentRunFromRow maps a finished run's summary row to the harness's record.
func agentRunFromRow(r runSummaryRow) eval.AgentRun {
	out := eval.AgentRun{RunID: r.ID}
	if r.Usage != nil && r.Usage.CostUSD != nil {
		out.CostUSD = *r.Usage.CostUSD
	}
	switch {
	case r.Status == "done" && r.Disposition != "needs-continue":
	case r.Status == "done":
		out.FailureKind, out.Err = "needs_continue", "the run stopped at a cap before finishing"
	default:
		out.FailureKind = r.FailureKind
		out.Err = strings.TrimSpace(r.Err)
		if out.Err == "" {
			out.Err = "run " + r.Status
		}
	}
	return out
}
