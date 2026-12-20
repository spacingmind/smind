package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"os/signal"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/spacingmind/smind/internal/eval"
	"github.com/spacingmind/smind/internal/learning/redact"
)

const unknownCost = "Budget stop: cost unavailable"

type evalBudget struct {
	limit, spent float64
	stop         string
}

func (b *evalBudget) record(r runSummaryRow) {
	if r.Usage == nil || r.Usage.CostUSD == nil || !(*r.Usage.CostUSD >= 0) || math.IsInf(*r.Usage.CostUSD, 0) {
		b.stop = unknownCost
		return
	}
	b.spent += *r.Usage.CostUSD
	switch {
	case b.spent > b.limit:
		b.stop = "Budget stop: over budget"
	case b.spent == b.limit:
		b.stop = "Budget stop: limit reached"
	default:
		b.stop = ""
	}
}

func publishEval(ctx context.Context, repo string, issue int, body string) error {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "gh", "issue", "comment", strconv.Itoa(issue), "--repo", repo, "--body-file", "-")
	cmd.Stdin = strings.NewReader(body)
	return cmd.Run()
}

func scheduledEval(args []string, env evalIO) int {
	fail := func(msg string) int { fmt.Fprintln(env.errOut, "eval scheduled:", msg); return 1 }
	if len(args) == 0 {
		return fail("expected a set file")
	}
	fs := flag.NewFlagSet("scheduled", flag.ContinueOnError)
	fs.SetOutput(io.Discard) // flag errors include raw arguments
	workspace := fs.Int64("workspace", 0, "")
	profile := fs.Int64("profile", 0, "")
	limit := fs.Float64("budget-usd", 0, "")
	maxCases := fs.Int("max-cases", 0, "")
	issue := fs.Int("issue", 0, "")
	repo := fs.String("repo", "", "")
	dry := fs.Bool("dry-run", false, "")
	if fs.Parse(args[1:]) != nil || fs.NArg() != 0 {
		return fail("invalid flags (see smind eval)")
	}
	if *profile <= 0 {
		return fail("an explicit positive --profile is required")
	}
	if *workspace <= 0 || !(*limit > 0) || math.IsInf(*limit, 0) || *maxCases < 1 || *maxCases > eval.MaxCases {
		return fail("invalid --workspace, --budget-usd or --max-cases")
	}
	if !*dry && (*issue <= 0 || !regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9-]*/[a-zA-Z0-9_.-]+$`).MatchString(*repo)) {
		return fail("--repo owner/repo and --issue number required")
	}
	src, err := env.readFile(args[0])
	if err != nil {
		return fail("cannot read set")
	}
	set, err := eval.ParseSet(src)
	if err != nil {
		return fail("invalid set")
	}
	total := len(set.Cases)
	set.Cases = set.Cases[:min(total, *maxCases)]
	target := eval.Target{Profile: strconv.FormatInt(*profile, 10)}
	base, err := evalBaseline(env.store, set, target)
	if err != nil {
		return fail("cannot read baseline")
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	client, err := env.dial(ctx)
	if err != nil {
		return fail("cannot reach daemon")
	}
	defer client.Close()
	budget := &evalBudget{limit: *limit}
	live := &liveEval{client: client, workspaceID: *workspace, profileID: *profile, poll: env.poll, budget: budget}
	h := eval.Harness{Worktrees: live, Agent: live, Checks: env.checks, Stop: func() bool { return budget.stop != "" }}
	res, err := h.Run(ctx, set, target)
	if err != nil {
		return fail("run interrupted")
	}
	body := evalReport(base, res, total, *budget)
	fmt.Fprint(env.out, body)
	if !*dry {
		if err := env.publish(ctx, *repo, *issue, body); err != nil {
			return fail("tracking issue update failed")
		}
		if budget.stop == "" {
			if err := env.store.Save(res); err != nil {
				return fail("cannot save result")
			}
		}
	}
	if budget.stop != "" || res.Failed > 0 {
		return 1
	}
	return 0
}

// Match the ordered case prefix so changing the cap cannot manufacture removals.
func evalBaseline(store eval.Store, set eval.Set, target eval.Target) (eval.Result, error) {
	ids, err := store.List(set.Name)
	if err != nil {
		return eval.Result{}, err
	}
	var latest eval.Result
runs:
	for i := len(ids) - 1; i >= 0; i-- {
		// IDs have a random suffix. Compare timestamps within the same second.
		if latest.ID != "" && ids[i] < latest.StartedAt.UTC().Format("20060102T150405Z") {
			break
		}
		r, err := store.Load(set.Name, ids[i])
		if err != nil {
			return eval.Result{}, err
		}
		if r.Target.Profile != target.Profile || len(r.Cases) != len(set.Cases) {
			continue
		}
		for j, c := range set.Cases {
			if c.ID != r.Cases[j].ID {
				continue runs
			}
		}
		if latest.ID == "" || r.StartedAt.After(latest.StartedAt) {
			latest = r
		}
	}
	return latest, nil
}

// Only render counts and case positions. Never interpolate user labels, paths,
// provider diagnostics, check output or errors from gh.
func evalReport(base, res eval.Result, total int, b evalBudget) string {
	var out strings.Builder
	fmt.Fprintf(&out, "### Scheduled eval — %s UTC\n%d/%d cases, %d passed, %d failed. Reported USD %g / %g.\n",
		res.StartedAt.UTC().Format(time.DateTime), len(res.Cases), total, res.Passed, res.Failed, res.CostUSD, b.limit)
	if b.stop != "" {
		fmt.Fprintf(&out, "**%s**\n", b.stop)
	}
	if base.ID == "" {
		out.WriteString("No matching baseline yet.\n")
	} else {
		base.Cases = base.Cases[:len(res.Cases)]
		d := eval.Compare(base, res)
		fmt.Fprintf(&out, "Baseline %s UTC (executed cases only): %d regressed, %d fixed.\n",
			base.StartedAt.UTC().Format(time.DateTime), d.Regressed, d.Fixed)
		for _, c := range d.Cases {
			if c.Change == eval.ChangeRegressed || c.Change == eval.ChangeFixed {
				for i, r := range res.Cases {
					if r.ID == c.ID {
						fmt.Fprintf(&out, "- Case %d: **%s**\n", i+1, c.Change)
					}
				}
			}
		}
	}
	return redact.New(nil, nil).String(out.String())
}
