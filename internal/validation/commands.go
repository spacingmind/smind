package validation

import (
	"fmt"
	"strings"
)

// MutateCommand is the one command line the validator runs a mutation with
// (the prompt names it); taskID is the lead's task, whose contract it reads.
func MutateCommand(taskID int64, mutationID string) string {
	return fmt.Sprintf("smind validation mutate --task %d %s", taskID, mutationID)
}

// ContractCommands (#1211) is every command line c tells the validator to run,
// trimmed: each test, each command, and each mutation through MutateCommand.
// The validator may run exactly these in its own worktree without asking.
func ContractCommands(c Contract, taskID int64) []string {
	var out []string
	add := func(s string) {
		if s = strings.TrimSpace(s); s != "" {
			out = append(out, s)
		}
	}
	for _, t := range c.Tests {
		add(t.Run)
	}
	for _, cm := range c.Commands {
		add(cm.Run)
	}
	for _, m := range c.Mutations {
		if m.ID != "" {
			add(MutateCommand(taskID, m.ID))
		}
	}
	return out
}
