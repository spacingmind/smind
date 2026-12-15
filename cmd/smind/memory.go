package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

// smind memory (#1293): the Human's review of the scoped agent memory.

const memoryUsage = `usage:
  smind memory list --workspace <id> [--task <id>] [--scope workspace|task] [--kind <kind>] [--status active|pending] [--query <words>] [--json]
  smind memory show <id> [--json]
  smind memory add --workspace <id> [--task <id>] --kind <kind> <text...>
  smind memory edit <id> --version <n> [--kind <kind>] <text...>
  smind memory approve <id> --version <n>
  smind memory delete <id>
kinds: fact, preference, decision, open_question`

type memoryCLIEntry struct {
	ID          int64     `json:"id"`
	WorkspaceID int64     `json:"workspaceId"`
	TaskID      *int64    `json:"taskId,omitempty"`
	Scope       string    `json:"scope"`
	Kind        string    `json:"kind"`
	Body        string    `json:"body"`
	Status      string    `json:"status"`
	Version     int       `json:"version"`
	Author      string    `json:"author"`
	SourceRunID string    `json:"sourceRunId,omitempty"`
	UpdatedAt   time.Time `json:"updatedAt"`
}

type memoryCLIRevision struct {
	Version int       `json:"version"`
	Kind    string    `json:"kind"`
	Body    string    `json:"body"`
	Status  string    `json:"status"`
	Author  string    `json:"author"`
	At      time.Time `json:"at"`
}

func cmdMemory(args []string) int {
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, memoryUsage)
		return 2
	}
	switch args[0] {
	case "list", "ls":
		return cmdMemoryList(args[1:])
	case "show", "get":
		return cmdMemoryShow(args[1:])
	case "add":
		return cmdMemoryAdd(args[1:])
	case "edit":
		return cmdMemoryEdit(args[1:])
	case "approve":
		return cmdMemoryApprove(args[1:])
	case "delete", "rm":
		return cmdMemoryDelete(args[1:])
	case "-h", "--help", "help":
		fmt.Println(memoryUsage)
		return 0
	}
	fmt.Fprintf(os.Stderr, "smind memory: unknown subcommand %q\n%s\n", args[0], memoryUsage)
	return 2
}

// memoryCall dials the daemon and makes one call; it prints the error.
func memoryCall(sub, method string, params, out any) int {
	client, err := dialDaemon(context.Background())
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	defer client.Close()
	if err := client.Call(context.Background(), method, params, out); err != nil {
		fmt.Fprintf(os.Stderr, "memory %s: %v\n", sub, err)
		return 1
	}
	return 0
}

// memoryFlags parses fs with the flags allowed anywhere among the
// positional arguments, which it returns.
func memoryFlags(fs *flag.FlagSet, args []string) ([]string, error) {
	fs.SetOutput(ioDiscard{})
	var pos []string
	for {
		if err := fs.Parse(args); err != nil {
			return nil, err
		}
		args = fs.Args()
		if len(args) == 0 {
			return pos, nil
		}
		pos = append(pos, args[0])
		args = args[1:]
	}
}

func memoryEntryID(pos []string) (int64, []string, error) {
	if len(pos) == 0 {
		return 0, nil, fmt.Errorf("an entry id is required")
	}
	id, err := strconv.ParseInt(pos[0], 10, 64)
	if err != nil || id <= 0 {
		return 0, nil, fmt.Errorf("%q is not an entry id", pos[0])
	}
	return id, pos[1:], nil
}

func printMemoryEntry(e memoryCLIEntry) {
	scope := "workspace " + strconv.FormatInt(e.WorkspaceID, 10)
	if e.TaskID != nil {
		scope = "task " + strconv.FormatInt(*e.TaskID, 10)
	}
	status := ""
	if e.Status != "active" {
		status = " [" + strings.ToUpper(e.Status) + "]"
	}
	fmt.Printf("#%d v%d %s (%s, by %s, %s)%s\n", e.ID, e.Version, e.Kind, scope, e.Author, e.UpdatedAt.Local().Format("2006-01-02 15:04"), status)
	for _, l := range strings.Split(e.Body, "\n") {
		fmt.Printf("    %s\n", l)
	}
}

func cmdMemoryList(args []string) int {
	fs := flag.NewFlagSet("memory list", flag.ContinueOnError)
	ws := fs.Int64("workspace", 0, "")
	task := fs.Int64("task", 0, "")
	scope := fs.String("scope", "", "")
	kind := fs.String("kind", "", "")
	status := fs.String("status", "", "")
	query := fs.String("query", "", "")
	asJSON := fs.Bool("json", false, "")
	if _, err := memoryFlags(fs, args); err != nil || (*ws <= 0 && *task <= 0) {
		fmt.Fprintln(os.Stderr, memoryUsage)
		return 2
	}
	var out struct {
		Entries []memoryCLIEntry `json:"entries"`
	}
	params := map[string]any{"workspaceId": *ws, "taskId": *task, "scope": *scope, "kind": *kind, "status": *status, "query": *query}
	if code := memoryCall("list", "memory.list", params, &out); code != 0 {
		return code
	}
	if *asJSON {
		return printJSONValue(out)
	}
	if len(out.Entries) == 0 {
		fmt.Println("no memory entries")
		return 0
	}
	for _, e := range out.Entries {
		printMemoryEntry(e)
	}
	return 0
}

func cmdMemoryShow(args []string) int {
	fs := flag.NewFlagSet("memory show", flag.ContinueOnError)
	asJSON := fs.Bool("json", false, "")
	pos, err := memoryFlags(fs, args)
	if err != nil {
		fmt.Fprintln(os.Stderr, memoryUsage)
		return 2
	}
	id, _, err := memoryEntryID(pos)
	if err != nil {
		fmt.Fprintf(os.Stderr, "memory show: %v\n", err)
		return 2
	}
	var out struct {
		Entry   memoryCLIEntry      `json:"entry"`
		History []memoryCLIRevision `json:"history"`
	}
	if code := memoryCall("show", "memory.get", map[string]any{"id": id}, &out); code != 0 {
		return code
	}
	if *asJSON {
		return printJSONValue(out)
	}
	printMemoryEntry(out.Entry)
	if len(out.History) > 1 {
		fmt.Println("history:")
		for _, r := range out.History {
			fmt.Printf("  v%d %s %s by %s (%s): %s\n", r.Version, r.Kind, r.Status, r.Author, r.At.Local().Format("2006-01-02 15:04"), oneLine(r.Body, 80))
		}
	}
	return 0
}

func oneLine(s string, max int) string {
	s = strings.Join(strings.Fields(s), " ")
	if len(s) > max {
		return s[:max] + "..."
	}
	return s
}

func cmdMemoryAdd(args []string) int {
	fs := flag.NewFlagSet("memory add", flag.ContinueOnError)
	ws := fs.Int64("workspace", 0, "")
	task := fs.Int64("task", 0, "")
	kind := fs.String("kind", "", "")
	pos, err := memoryFlags(fs, args)
	body := strings.TrimSpace(strings.Join(pos, " "))
	if err != nil || (*ws <= 0 && *task <= 0) || *kind == "" || body == "" {
		fmt.Fprintln(os.Stderr, memoryUsage)
		return 2
	}
	params := map[string]any{"workspaceId": *ws, "taskId": *task, "kind": *kind, "body": body}
	var out struct {
		Entry memoryCLIEntry `json:"entry"`
	}
	if code := memoryCall("add", "memory.set", params, &out); code != 0 {
		return code
	}
	printMemoryEntry(out.Entry)
	return 0
}

func cmdMemoryEdit(args []string) int {
	fs := flag.NewFlagSet("memory edit", flag.ContinueOnError)
	version := fs.Int("version", 0, "")
	kind := fs.String("kind", "", "")
	pos, err := memoryFlags(fs, args)
	if err != nil {
		fmt.Fprintln(os.Stderr, memoryUsage)
		return 2
	}
	id, rest, err := memoryEntryID(pos)
	body := strings.TrimSpace(strings.Join(rest, " "))
	if err != nil || *version <= 0 || body == "" {
		fmt.Fprintln(os.Stderr, memoryUsage)
		return 2
	}
	if *kind == "" {
		var cur struct {
			Entry memoryCLIEntry `json:"entry"`
		}
		if code := memoryCall("edit", "memory.get", map[string]any{"id": id}, &cur); code != 0 {
			return code
		}
		*kind = cur.Entry.Kind
	}
	var out struct {
		Entry memoryCLIEntry `json:"entry"`
	}
	if code := memoryCall("edit", "memory.set", map[string]any{"id": id, "version": *version, "kind": *kind, "body": body}, &out); code != 0 {
		return code
	}
	printMemoryEntry(out.Entry)
	return 0
}

func cmdMemoryApprove(args []string) int {
	fs := flag.NewFlagSet("memory approve", flag.ContinueOnError)
	version := fs.Int("version", 0, "")
	pos, err := memoryFlags(fs, args)
	if err != nil {
		fmt.Fprintln(os.Stderr, memoryUsage)
		return 2
	}
	id, _, err := memoryEntryID(pos)
	if err != nil || *version <= 0 {
		fmt.Fprintln(os.Stderr, "usage: smind memory approve <id> --version <n> (the version shown by smind memory show)")
		return 2
	}
	var out struct {
		Entry memoryCLIEntry `json:"entry"`
	}
	if code := memoryCall("approve", "memory.activate", map[string]any{"id": id, "version": *version}, &out); code != 0 {
		return code
	}
	printMemoryEntry(out.Entry)
	return 0
}

func cmdMemoryDelete(args []string) int {
	fs := flag.NewFlagSet("memory delete", flag.ContinueOnError)
	pos, err := memoryFlags(fs, args)
	if err != nil {
		fmt.Fprintln(os.Stderr, memoryUsage)
		return 2
	}
	id, _, err := memoryEntryID(pos)
	if err != nil {
		fmt.Fprintf(os.Stderr, "memory delete: %v\n", err)
		return 2
	}
	var out map[string]any
	if code := memoryCall("delete", "memory.delete", map[string]any{"id": id}, &out); code != 0 {
		return code
	}
	fmt.Printf("deleted memory entry %d\n", id)
	return 0
}

func printJSONValue(v any) int {
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	return 0
}
