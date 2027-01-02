package main

import (
	"context"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"

	"github.com/spacingmind/smind/internal/store"
)

const scriptUsage = `usage: smind script ls <task>
       smind script set <task> <name> [--service] <command>
       smind script rm <task> <name>
       smind script start|stop <task> <name>
Scripts are stored on the task's workspace; start and stop act in the task's worktree.
A --service script gets a free port in SMIND_PORT.`

// cmdScript manages a workspace's dev scripts (#1776). set and rm are for a
// person only, like the setup and teardown scripts.
func cmdScript(args []string) int {
	usage := func() int {
		fmt.Fprintln(os.Stderr, scriptUsage)
		return 2
	}
	if len(args) < 2 {
		return usage()
	}
	verb := args[0]
	taskID, err := strconv.ParseInt(args[1], 10, 64)
	if err != nil || taskID <= 0 {
		return usage()
	}
	rest := args[2:]
	service := verb == "set" && len(rest) > 1 && rest[1] == "--service"
	if service {
		rest = slices.Delete(slices.Clone(rest), 1, 2)
	}
	want := map[string]int{"ls": 0, "set": 2, "rm": 1, "start": 1, "stop": 1}
	if n, ok := want[verb]; !ok || len(rest) != n {
		return usage()
	}
	fail := func(err error) int {
		fmt.Fprintf(os.Stderr, "smind script %s: %v\n", verb, err)
		return 1
	}

	ctx := context.Background()
	client, err := dialDaemon(ctx)
	if err != nil {
		return fail(err)
	}
	defer client.Close()

	switch verb {
	case "ls":
		var out struct {
			Scripts []struct {
				Name             string
				Service, Running bool
				Port             int
			}
		}
		if err := client.Call(ctx, "agentScript.list", map[string]any{"taskId": taskID}, &out); err != nil {
			return fail(err)
		}
		for _, s := range out.Scripts {
			kind, state := "command", "off"
			if s.Service {
				kind = "service"
			}
			if s.Running {
				state = "on"
			}
			if s.Port != 0 {
				state += fmt.Sprintf(", port %d", s.Port)
			}
			fmt.Printf("%s\t%s\t%s\n", s.Name, kind, state)
		}
	case "start", "stop":
		var out struct {
			Port    int
			Stopped bool
		}
		if err := client.Call(ctx, "agentScript."+verb, map[string]any{"taskId": taskID, "name": rest[0]}, &out); err != nil {
			return fail(err)
		}
		switch {
		case verb == "stop" && !out.Stopped:
			fmt.Printf("%s was not running\n", rest[0])
		case verb == "stop":
			fmt.Printf("%s stopped\n", rest[0])
		case out.Port != 0:
			fmt.Printf("%s running on port %d\n", rest[0], out.Port)
		default:
			fmt.Printf("%s running\n", rest[0])
		}
	case "set", "rm":
		var task store.Task
		if err := client.Call(ctx, "task.get", map[string]any{"id": taskID}, &task); err != nil {
			return fail(err)
		}
		var ws struct{ DevScripts []store.DevScript }
		if err := client.Call(ctx, "workspace.get", map[string]any{"id": task.WorkspaceID}, &ws); err != nil {
			return fail(err)
		}
		list := ws.DevScripts
		i := slices.IndexFunc(list, func(s store.DevScript) bool { return s.Name == rest[0] })
		switch {
		case verb == "rm" && i < 0:
			return fail(fmt.Errorf("no script %q", rest[0]))
		case verb == "rm":
			list = slices.Delete(list, i, i+1)
		default:
			s := store.DevScript{Name: rest[0], Command: strings.TrimSpace(rest[1]), Service: service}
			if i < 0 {
				list = append(list, s)
			} else {
				list[i] = s
			}
		}
		if err := client.Call(ctx, "workspace.setScripts", map[string]any{"workspaceId": task.WorkspaceID, "devScripts": list}, &store.Workspace{}); err != nil {
			return fail(err)
		}
		fmt.Printf("workspace %d: %d dev scripts\n", task.WorkspaceID, len(list))
	}
	return 0
}
