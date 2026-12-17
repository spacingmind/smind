package main

import (
	"context"
	"fmt"
	"os"
	"strconv"
)

// smind workspace auto-enqueue (#1420): whether the daemon enqueues a
// workspace's merge-ready pull requests into the merge queue by itself. On
// by default; turning it on or off is human-only.

const workspaceAutoEnqueueUsage = `usage: smind workspace auto-enqueue <workspaceId> [on|off]

With no on/off it shows the setting. When on (the default), the daemon
enqueues a pull request into the merge queue once its task's validation
passed on the exact head, CI is green and the base is the integration branch.
When off, the Inbox keeps a one-click enqueue for you.`

type workspaceAutoEnqueueReply struct {
	Setting struct {
		Enabled   bool   `json:"enabled"`
		Set       bool   `json:"set"`
		UpdatedBy string `json:"updatedBy"`
	} `json:"setting"`
	IntegrationBranch string `json:"integrationBranch"`
}

func cmdWorkspaceAutoEnqueue(args []string) int {
	if len(args) < 1 || len(args) > 2 {
		fmt.Fprintln(os.Stderr, workspaceAutoEnqueueUsage)
		return 2
	}
	id, err := strconv.ParseInt(args[0], 10, 64)
	if err != nil || id <= 0 {
		fmt.Fprintf(os.Stderr, "smind workspace auto-enqueue: invalid workspaceId %q\n%s\n", args[0], workspaceAutoEnqueueUsage)
		return 2
	}
	method, params := "workspace.autoEnqueue.get", map[string]any{"workspaceId": id}
	if len(args) == 2 {
		switch args[1] {
		case "on":
			params["enabled"] = true
		case "off":
			params["enabled"] = false
		default:
			fmt.Fprintf(os.Stderr, "smind workspace auto-enqueue: want on or off, got %q\n%s\n", args[1], workspaceAutoEnqueueUsage)
			return 2
		}
		method = "workspace.autoEnqueue.set"
	}
	client, err := dialDaemon(context.Background())
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	defer client.Close()
	var r workspaceAutoEnqueueReply
	if err := client.Call(context.Background(), method, params, &r); err != nil {
		fmt.Fprintf(os.Stderr, "%s: %v\n", method, err)
		return 1
	}
	state := "off"
	if r.Setting.Enabled {
		state = "on"
	}
	if !r.Setting.Set {
		state += " (default)"
	}
	branch := r.IntegrationBranch
	if branch == "" {
		branch = "unknown"
	}
	fmt.Printf("auto-enqueue: %s\nintegration branch: %s\n", state, branch)
	return 0
}
