//go:build ignore

// read-worktree-root prints the configured worktrees.root from a smind
// config.yaml, or an empty line when unset. Used by test-isolation-proof.py.
package main

import (
	"fmt"
	"os"

	"gopkg.in/yaml.v3"
)

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: go run scripts/read-worktree-root.go <config.yaml>")
		os.Exit(2)
	}
	data, err := os.ReadFile(os.Args[1])
	if err != nil {
		if os.IsNotExist(err) {
			return
		}
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	var p struct {
		Worktrees struct {
			Root string `yaml:"root"`
		} `yaml:"worktrees"`
	}
	if err := yaml.Unmarshal(data, &p); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if p.Worktrees.Root != "" {
		fmt.Println(p.Worktrees.Root)
	}
}
