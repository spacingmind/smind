package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"strconv"
	"text/tabwriter"
)

const workspacePermissionsUsage = `usage: smind workspace permissions <workspaceId>                 print the scope table
       smind workspace permissions <workspaceId> --rules         also print the generated policy rules
       smind workspace permissions <workspaceId> <scope> <allow|ask|deny>   set one scope

scopes: read, write, run, git-local, git-remote, network, packages, host
The floors and money/infra are fixed: they are listed, never settable. Only you
set a scope (agents are refused).`

// permissionsReply is the part of workspace.permissions.* the CLI prints.
type permissionsReply struct {
	WorkspaceID int64  `json:"workspaceId"`
	Mode        string `json:"mode"`
	Preset      string `json:"preset"`
	Configured  bool   `json:"configured"`
	Scopes      []struct {
		ID       string            `json:"id"`
		Title    string            `json:"title"`
		Covers   string            `json:"covers"`
		Values   []string          `json:"values"`
		Defaults map[string]string `json:"defaults"`
		Value    string            `json:"value"`
		Stored   bool              `json:"stored"`
	} `json:"scopes"`
	Floors []struct {
		ID     string `json:"id"`
		Covers string `json:"covers"`
		Level  string `json:"level"`
	} `json:"floors"`
	Rules     string `json:"rules"`
	RuleCount int    `json:"ruleCount"`
}

func cmdWorkspacePermissions(args []string) int {
	showRules := false
	var pos []string
	for _, a := range args {
		if a == "--rules" {
			showRules = true
			continue
		}
		pos = append(pos, a)
	}
	if len(pos) != 1 && len(pos) != 3 {
		fmt.Fprintln(os.Stderr, workspacePermissionsUsage)
		return 2
	}
	id, err := strconv.ParseInt(pos[0], 10, 64)
	if err != nil || id <= 0 {
		fmt.Fprintf(os.Stderr, "smind workspace permissions: invalid workspaceId %q\n%s\n", pos[0], workspacePermissionsUsage)
		return 2
	}
	method, params := "workspace.permissions.get", map[string]any{"workspaceId": id}
	if len(pos) == 3 {
		method, params["scopes"] = "workspace.permissions.apply", map[string]string{pos[1]: pos[2]}
	}
	client, err := dialDaemon(context.Background())
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	defer client.Close()
	var r permissionsReply
	if err := client.Call(context.Background(), method, params, &r); err != nil {
		fmt.Fprintf(os.Stderr, "%s: %v\n", method, err)
		return 1
	}
	printPermissions(os.Stdout, r, showRules)
	return 0
}

func printPermissions(w io.Writer, r permissionsReply, showRules bool) {
	fmt.Fprintf(w, "workspace %d  mode: %s", r.WorkspaceID, r.Mode)
	if r.Preset != "" {
		fmt.Fprintf(w, "  preset: %s", r.Preset)
	}
	if !r.Configured {
		fmt.Fprint(w, "\nonboarding has not run: no generated rules are in force (values below are the defaults)")
	}
	fmt.Fprintln(w)
	tw := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
	fmt.Fprintln(tw, "SCOPE\tVALUE\tDEFAULT\tCOVERS")
	for _, s := range r.Scopes {
		v := s.Value
		if !s.Stored {
			v += " (default)"
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", s.ID, v, s.Defaults[r.Mode], s.Covers)
	}
	fmt.Fprintln(tw, "\t\t\t")
	for _, f := range r.Floors {
		fmt.Fprintf(tw, "%s\t%s\t(fixed)\t%s\n", f.ID, f.Level, f.Covers)
	}
	_ = tw.Flush()
	fmt.Fprintf(w, "\n%d generated rules\n", r.RuleCount)
	if showRules {
		fmt.Fprint(w, r.Rules)
	}
}
