package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strconv"
	"text/tabwriter"
)

// runPermissionChatSend is `smind permission chat-send create|list|revoke`
// (Issue #1203): a human grants or revokes a supervisor's authority to send
// follow-ups to one lead chat. The whole `smind permission` group is
// human-only (permpolicy.HumanOnlyCLI) and so are the chat.sendGrant.* RPCs.
func runPermissionChatSend(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprintln(stderr, cmdPermissionUsage)
		return 2
	}
	verb := args[0]
	a, err := parseSubcommandArgs(args[1:], nil, []string{"--json"})
	if err != nil {
		fmt.Fprintf(stderr, "smind permission chat-send %s: %v\n%s\n", verb, err, cmdPermissionUsage)
		return 2
	}
	var want int
	var method string
	var names []string
	switch verb {
	case "create":
		want, method = 4, "chat.sendGrant.create"
		names = []string{"supervisorTaskId", "supervisorProfileId", "targetTaskId", "targetChatId"}
	case "list":
		want, method, names = 1, "chat.sendGrant.list", []string{"targetChatId"}
	case "revoke":
		want, method, names = 1, "chat.sendGrant.revoke", []string{"id"}
	default:
		fmt.Fprintf(stderr, "smind permission chat-send: unknown verb %q\n%s\n", verb, cmdPermissionUsage)
		return 2
	}
	if len(a.pos) != want {
		fmt.Fprintf(stderr, "smind permission chat-send %s: give %d ids (%v)\n%s\n", verb, want, names, cmdPermissionUsage)
		return 2
	}
	params := map[string]any{}
	for i, n := range names {
		id, err := strconv.ParseInt(a.pos[i], 10, 64)
		if err != nil || id <= 0 {
			fmt.Fprintf(stderr, "smind permission chat-send %s: %s must be a positive id\n", verb, n)
			return 2
		}
		params[n] = id
	}

	call, closeFn, err := policyDial(ctx)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	defer closeFn()
	var raw json.RawMessage
	if err := call(ctx, method, params, &raw); err != nil {
		fmt.Fprintf(stderr, "smind permission chat-send %s: %v\n", verb, err)
		return 1
	}
	if a.bools["--json"] {
		var buf bytes.Buffer
		if json.Indent(&buf, raw, "", "  ") != nil {
			buf.Reset()
			buf.Write(raw)
		}
		fmt.Fprintln(stdout, buf.String())
		return 0
	}
	type grant struct {
		ID                  int64  `json:"id"`
		SupervisorTaskID    int64  `json:"supervisorTaskId"`
		SupervisorProfileID int64  `json:"supervisorProfileId"`
		TargetTaskID        int64  `json:"targetTaskId"`
		TargetChatID        int64  `json:"targetChatId"`
		RevokedAt           string `json:"revokedAt"`
	}
	status := func(g grant) string {
		if g.RevokedAt != "" {
			return "revoked"
		}
		return "active"
	}
	if verb == "list" {
		var gs []grant
		if err := json.Unmarshal(raw, &gs); err != nil {
			fmt.Fprintf(stderr, "smind permission chat-send list: decode response: %v\n", err)
			return 1
		}
		if len(gs) == 0 {
			fmt.Fprintln(stdout, "no chat-send grants")
			return 0
		}
		tw := tabwriter.NewWriter(stdout, 0, 4, 2, ' ', 0)
		fmt.Fprintln(tw, "ID\tSTATUS\tSUPERVISOR TASK\tPROFILE\tTARGET TASK\tTARGET CHAT")
		for _, g := range gs {
			fmt.Fprintf(tw, "%d\t%s\t%d\t%d\t%d\t%d\n", g.ID, status(g), g.SupervisorTaskID, g.SupervisorProfileID, g.TargetTaskID, g.TargetChatID)
		}
		_ = tw.Flush()
		return 0
	}
	var g grant
	if err := json.Unmarshal(raw, &g); err != nil {
		fmt.Fprintf(stderr, "smind permission chat-send %s: decode response: %v\n", verb, err)
		return 1
	}
	if verb == "create" {
		fmt.Fprintf(stdout, "grant %d: task %d (profile %d) may send follow-ups to chat %d of task %d\n", g.ID, g.SupervisorTaskID, g.SupervisorProfileID, g.TargetChatID, g.TargetTaskID)
	} else {
		fmt.Fprintf(stdout, "grant %d %s\n", g.ID, status(g))
	}
	return 0
}
