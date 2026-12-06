package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/spacingmind/smind/internal/validation"
)

func runValidationMutate(args []string, env validationIO) int {
	fs := flag.NewFlagSet("validation mutate", flag.ContinueOnError)
	fs.SetOutput(env.errOut)
	contractPath := fs.String("contract", "", "path to contract file")
	workdir := fs.String("workdir", "", "worktree root")
	timeoutSec := fs.Int("timeout", 300, "per-test timeout in seconds")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	ids := fs.Args()

	wd := strings.TrimSpace(*workdir)
	if wd == "" {
		if c, err := os.Getwd(); err == nil {
			wd = c
		}
	}
	wd, _ = filepath.Abs(wd)

	cp := strings.TrimSpace(*contractPath)
	if cp == "" {
		for _, cand := range []string{"contract.md", "validation.contract.md", "contract.yml", "validation.contract.yml"} {
			p := filepath.Join(wd, cand)
			if st, err := os.Stat(p); err == nil && !st.IsDir() {
				cp = p
				break
			}
		}
	}
	if cp == "" {
		fmt.Fprintln(env.errOut, "validation mutate: --contract is required (or place contract.md in the worktree)")
		return 2
	}
	src, err := env.readFile(cp)
	if err != nil {
		fmt.Fprintf(env.errOut, "validation mutate: %v\n", err)
		return 1
	}
	parsed, err := validation.ParseDocument(src, validation.DefaultLimits)
	if err != nil {
		fmt.Fprintf(env.errOut, "validation mutate: parse contract: %v\n", err)
		return 1
	}

	timeout := time.Duration(*timeoutSec) * time.Second
	results := validation.RunMutationsWithOptions(context.Background(), parsed.Contract, ids, validation.MutateOptions{
		Workdir: wd,
		Timeout: timeout,
	})
	for _, r := range results {
		b, _ := json.Marshal(r)
		fmt.Fprintln(env.out, string(b))
	}
	return 0
}
