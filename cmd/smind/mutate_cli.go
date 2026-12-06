package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/spacingmind/smind/internal/validation"
)

const cmdMutateUsage = `usage: smind validation mutate --task <taskId> [--timeout <sec>] [<mutationId>…]
       smind validation mutate --contract <file-in-worktree> [--workdir <dir>] [<mutationId>…]   (local dry run)

Mutations and test commands come from the task's stored validation contract.
Only "go test" and the repo's vitest entry run, as argv, never through a shell.`

// loadMutateContract returns the contract to run: the task's stored contract
// (through the daemon) or, for local dry runs, a file that resolves inside wd.
func loadMutateContract(task int64, contractPath, wd string, env validationIO) (validation.Contract, error) {
	if task > 0 {
		c, err := env.dial(context.Background())
		if err != nil {
			return validation.Contract{}, err
		}
		defer c.Close()
		var res struct {
			Contract validation.Contract `json:"contract"`
		}
		if err := c.Call(context.Background(), "validation.contract.get", map[string]any{"taskId": task}, &res); err != nil {
			return validation.Contract{}, fmt.Errorf("read the stored contract of task %d: %w", task, err)
		}
		return res.Contract, nil
	}
	rel := contractPath
	if filepath.IsAbs(rel) {
		// An absolute path is fine only when it already lives in the worktree.
		root, rerr := filepath.EvalSymlinks(wd)
		if rerr != nil {
			return validation.Contract{}, rerr
		}
		abs, aerr := filepath.EvalSymlinks(rel)
		if aerr != nil {
			abs = rel
		}
		r, rerr := filepath.Rel(root, abs)
		if rerr != nil {
			return validation.Contract{}, fmt.Errorf("--contract must sit inside the worktree: %w", rerr)
		}
		rel = r
	}
	full, err := validation.ResolveInsideWorktree(wd, rel)
	if err != nil {
		return validation.Contract{}, fmt.Errorf("--contract must sit inside the worktree: %w", err)
	}
	src, err := env.readFile(full)
	if err != nil {
		return validation.Contract{}, err
	}
	parsed, err := validation.ParseDocument(src, validation.DefaultLimits)
	if err != nil {
		return validation.Contract{}, fmt.Errorf("parse contract: %w", err)
	}
	return parsed.Contract, nil
}

func runValidationMutate(args []string, env validationIO) int {
	fs := flag.NewFlagSet("validation mutate", flag.ContinueOnError)
	fs.SetOutput(env.errOut)
	taskFlag := fs.String("task", "", "task id whose stored validation contract to run")
	contractPath := fs.String("contract", "", "contract file inside the worktree (local dry run)")
	workdir := fs.String("workdir", "", "worktree root")
	timeoutSec := fs.Int("timeout", 300, "per-test timeout in seconds")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	ids := fs.Args()

	var task int64
	if t := strings.TrimSpace(*taskFlag); t != "" {
		n, err := strconv.ParseInt(t, 10, 64)
		if err != nil || n <= 0 {
			fmt.Fprintf(env.errOut, "validation mutate: invalid task id %q\n", t)
			return 2
		}
		task = n
	}
	cp := strings.TrimSpace(*contractPath)
	if (task > 0) == (cp != "") {
		fmt.Fprintln(env.errOut, cmdMutateUsage)
		return 2
	}

	wd := strings.TrimSpace(*workdir)
	if wd == "" {
		c, err := os.Getwd()
		if err != nil {
			fmt.Fprintf(env.errOut, "validation mutate: %v\n", err)
			return 1
		}
		wd = c
	}
	wd, _ = filepath.Abs(wd)

	contract, err := loadMutateContract(task, cp, wd, env)
	if err != nil {
		fmt.Fprintf(env.errOut, "validation mutate: %v\n", err)
		return 1
	}
	results := validation.RunMutationsWithOptions(context.Background(), contract, ids, validation.MutateOptions{
		Workdir: wd,
		Timeout: time.Duration(*timeoutSec) * time.Second,
	})
	for _, r := range results {
		b, _ := json.Marshal(r)
		fmt.Fprintln(env.out, string(b))
	}
	return 0
}
