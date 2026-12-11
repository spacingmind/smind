package main

import (
	"context"
	"fmt"
	"os"
)

const cmdTaskKeepUsage = "usage: smind task keep <taskId> [--off]"

// cmdTaskKeep marks a task as never to be garbage-collected by the worktree GC
// (--off clears the marker). Humans only: the daemon refuses an agent's
// connection and the MCP surface has no tool for it.
func cmdTaskKeep(args []string) int {
	var idArg string
	keep := true
	for _, a := range args {
		switch {
		case a == "--off":
			keep = false
		case len(a) > 0 && a[0] == '-':
			fmt.Fprintf(os.Stderr, "task keep: unknown flag %q\n", a)
			fmt.Fprintln(os.Stderr, cmdTaskKeepUsage)
			return 2
		case idArg == "":
			idArg = a
		default:
			fmt.Fprintln(os.Stderr, cmdTaskKeepUsage)
			return 2
		}
	}
	id, err := parseInt64(idArg)
	if err != nil || id <= 0 {
		fmt.Fprintf(os.Stderr, "task keep: invalid taskId %q\n", idArg)
		fmt.Fprintln(os.Stderr, cmdTaskKeepUsage)
		return 2
	}
	client, err := dialDaemon(context.Background())
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	defer client.Close()
	if err := client.Call(context.Background(), "task.setKeep", map[string]any{"taskId": id, "keep": keep}, nil); err != nil {
		fmt.Fprintf(os.Stderr, "task keep: %v\n", err)
		return 1
	}
	if keep {
		fmt.Printf("task %d is kept: the worktree GC never archives it\n", id)
	} else {
		fmt.Printf("task %d is no longer kept\n", id)
	}
	return 0
}
