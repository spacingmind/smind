package main

import (
	"context"
	"fmt"
	"os"
	"strconv"
)

const workspaceSSHUsage = `usage: smind workspace ssh <workspaceId>
       smind workspace ssh <workspaceId> set <target> [--claude <cmd>]
       smind workspace ssh <workspaceId> clear

target      [user@]host:/remote/repo or ssh://[user@]host[:port]/remote/repo
--claude    remote Claude Code executable (default: claude)

Credentials always come from your SSH agent and ~/.ssh/config; smind stores no
keys, passphrases or passwords.`

type workspaceSSHReply struct {
	WorkspaceID int64  `json:"workspaceId"`
	Enabled     bool   `json:"enabled"`
	Display     string `json:"display"`
	Target      *struct {
		User     string `json:"user"`
		Host     string `json:"host"`
		Port     int    `json:"port"`
		RepoPath string `json:"repoPath"`
		Claude   string `json:"claude"`
	} `json:"target"`
}

func cmdWorkspaceSSH(args []string) int {
	if len(args) < 1 {
		fmt.Fprintln(os.Stderr, workspaceSSHUsage)
		return 2
	}
	id, err := strconv.ParseInt(args[0], 10, 64)
	if err != nil || id <= 0 {
		fmt.Fprintf(os.Stderr, "smind workspace ssh: invalid workspaceId %q\n%s\n", args[0], workspaceSSHUsage)
		return 2
	}
	method, params := "workspace.sshTarget.get", map[string]any{"workspaceId": id}
	switch {
	case len(args) == 1:
	case len(args) == 2 && args[1] == "clear":
		method = "workspace.sshTarget.clear"
	case len(args) >= 3 && args[1] == "set":
		method = "workspace.sshTarget.set"
		params["target"] = args[2]
		rest := args[3:]
		for len(rest) > 0 {
			if len(rest) >= 2 && rest[0] == "--claude" {
				params["claude"] = rest[1]
				rest = rest[2:]
				continue
			}
			fmt.Fprintf(os.Stderr, "smind workspace ssh: unexpected argument %q\n%s\n", rest[0], workspaceSSHUsage)
			return 2
		}
	default:
		fmt.Fprintf(os.Stderr, "smind workspace ssh: expected set <target> or clear\n%s\n", workspaceSSHUsage)
		return 2
	}
	return callWorkspaceSSH(method, params)
}

func callWorkspaceSSH(method string, params map[string]any) int {
	client, err := dialDaemon(context.Background())
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	defer client.Close()
	var r workspaceSSHReply
	if err := client.Call(context.Background(), method, params, &r); err != nil {
		fmt.Fprintf(os.Stderr, "%s: %v\n", method, err)
		return 1
	}
	printWorkspaceSSH(os.Stdout, r)
	return 0
}

func printWorkspaceSSH(w *os.File, r workspaceSSHReply) {
	if !r.Enabled || r.Target == nil {
		fmt.Fprintf(w, "workspace %d\nsshTarget: local (none)\n", r.WorkspaceID)
		return
	}
	fmt.Fprintf(w, "workspace %d\nsshTarget: %s\n", r.WorkspaceID, r.Display)
	if r.Target.Port != 0 {
		fmt.Fprintf(w, "port: %d\n", r.Target.Port)
	}
	if r.Target.Claude != "" {
		fmt.Fprintf(w, "claude: %s\n", r.Target.Claude)
	}
}
