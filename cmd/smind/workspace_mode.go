package main

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"strings"
)

const workspaceModeUsage = `usage: smind workspace mode <workspaceId> [supervised|steward]
       smind workspace mode <workspaceId> override <requestId>
       smind workspace preset <workspaceId> solo|team|managed

supervised  a request no rule allows waits for you (the default)
steward     the Steward seat answers asks that stay inside the task worktree; floors and
            Human-only scopes (installs, network, other worktrees, force push, release,
            merges, money, infra) still go to you. The change is live, no restart.
override    you disagree with a Steward decision: that exact request asks you from now on
preset      solo and team default to supervised, managed to steward (and sets up the
            Supervisor's child allowlist and a disabled Sentinel automation)`

// modeReply is the part of the workspace.mode.* replies the CLI prints.
type modeReply struct {
	WorkspaceID int64  `json:"workspaceId"`
	Mode        string `json:"mode"`
	Preset      string `json:"preset"`
	MergeRule   string `json:"mergeRule"`
	Decisions   []struct {
		RequestID  string `json:"requestId"`
		Decision   string `json:"decision"`
		Target     string `json:"target"`
		Reason     string `json:"reason"`
		Overridden bool   `json:"overridden"`
	} `json:"decisions"`
	Applied *struct {
		SupervisorProfileID  int64    `json:"supervisorProfileId"`
		ChildProfileIDs      []int64  `json:"childProfileIds"`
		SentinelAutomationID int64    `json:"sentinelAutomationId"`
		Missing              []string `json:"missing"`
	} `json:"applied"`
}

func cmdWorkspaceMode(args []string) int {
	if len(args) < 1 {
		fmt.Fprintln(os.Stderr, workspaceModeUsage)
		return 2
	}
	id, err := strconv.ParseInt(args[0], 10, 64)
	if err != nil || id <= 0 {
		fmt.Fprintf(os.Stderr, "smind workspace mode: invalid workspaceId %q\n%s\n", args[0], workspaceModeUsage)
		return 2
	}
	method, params := "workspace.mode.get", map[string]any{"workspaceId": id}
	switch {
	case len(args) == 1:
	case len(args) == 2 && (args[1] == "supervised" || args[1] == "steward"):
		method, params["mode"] = "workspace.mode.set", args[1]
	case len(args) == 3 && args[1] == "override":
		method, params["requestId"] = "workspace.mode.override", args[2]
	default:
		fmt.Fprintf(os.Stderr, "smind workspace mode: expected supervised, steward or override <requestId>\n%s\n", workspaceModeUsage)
		return 2
	}
	return callWorkspaceMode(method, params)
}

func cmdWorkspacePreset(args []string) int {
	if len(args) != 2 || (args[1] != "solo" && args[1] != "team" && args[1] != "managed") {
		fmt.Fprintln(os.Stderr, workspaceModeUsage)
		return 2
	}
	id, err := strconv.ParseInt(args[0], 10, 64)
	if err != nil || id <= 0 {
		fmt.Fprintf(os.Stderr, "smind workspace preset: invalid workspaceId %q\n%s\n", args[0], workspaceModeUsage)
		return 2
	}
	return callWorkspaceMode("workspace.mode.applyPreset", map[string]any{"workspaceId": id, "preset": args[1]})
}

func callWorkspaceMode(method string, params map[string]any) int {
	client, err := dialDaemon(context.Background())
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	defer client.Close()
	var r modeReply
	if err := client.Call(context.Background(), method, params, &r); err != nil {
		fmt.Fprintf(os.Stderr, "%s: %v\n", method, err)
		return 1
	}
	printWorkspaceMode(os.Stdout, r)
	return 0
}

func printWorkspaceMode(w *os.File, r modeReply) {
	fmt.Fprintf(w, "workspace %d\nmode: %s\n", r.WorkspaceID, r.Mode)
	if r.Preset != "" {
		fmt.Fprintf(w, "preset: %s\n", r.Preset)
	}
	fmt.Fprintf(w, "mergeRule: %s\n", r.MergeRule)
	if a := r.Applied; a != nil {
		if a.SupervisorProfileID != 0 {
			ids := make([]string, len(a.ChildProfileIDs))
			for i, c := range a.ChildProfileIDs {
				ids[i] = strconv.FormatInt(c, 10)
			}
			fmt.Fprintf(w, "supervisor: profile %d, children: %s\n", a.SupervisorProfileID, strings.Join(ids, ","))
		}
		if a.SentinelAutomationID != 0 {
			fmt.Fprintf(w, "sentinel: automation %d (created disabled; enable it with: smind automation enable %d)\n", a.SentinelAutomationID, a.SentinelAutomationID)
		}
		for _, m := range a.Missing {
			fmt.Fprintf(w, "missing: %s\n", m)
		}
	}
	for _, d := range r.Decisions {
		if d.Overridden {
			continue
		}
		fmt.Fprintf(w, "steward %s %s: %s (%s)\n", d.RequestID, d.Decision, d.Target, d.Reason)
	}
}
