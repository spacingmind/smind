package main

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/spacingmind/smind/internal/store"
)

func cmdWorkspaceRename(args []string) int {
	if len(args) != 2 || strings.TrimSpace(args[1]) == "" {
		fmt.Fprintln(os.Stderr, "usage: smind workspace rename <id> <name>")
		return 2
	}
	id, err := strconv.ParseInt(args[0], 10, 64)
	if err != nil || id <= 0 {
		fmt.Fprintln(os.Stderr, "workspace rename: expected a positive workspace id")
		return 2
	}
	client, err := dialDaemon(context.Background())
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	defer client.Close()
	var ws store.Workspace
	if err := client.Call(context.Background(), "workspace.rename", map[string]any{"id": id, "title": args[1]}, &ws); err != nil {
		fmt.Fprintf(os.Stderr, "workspace rename: %v\n", err)
		return 1
	}
	fmt.Printf("%d\t%s\t%s\t%s\n", ws.ID, ws.Title, ws.Path, ws.RoutingPolicy)
	return 0
}
