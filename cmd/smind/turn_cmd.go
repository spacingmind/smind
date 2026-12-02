package main

import (
	"fmt"
	"os"
)

func cmdTurn(args []string) int {
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "usage: smind turn undo <runId> [--dry-run] [--confirm-shared]")
		return 2
	}
	switch args[0] {
	case "undo":
		return cmdTurnUndo(args[1:])
	default:
		fmt.Fprintf(os.Stderr, "turn: unknown command %q\nusage: smind turn undo <runId> [--dry-run] [--confirm-shared]\n", args[0])
		return 2
	}
}
