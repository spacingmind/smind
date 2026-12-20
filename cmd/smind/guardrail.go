package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"text/tabwriter"
)

// smind guardrail (#1155): the opt-in content guardrail on prompts and on the
// results of smind's own tools. set, clear, allow and revoke are the Human's.

const guardrailUsage = `usage:
  smind guardrail show (--workspace <id> | --profile <id>)
  smind guardrail set (--workspace <id> | --profile <id>) [--prompts off|redact|block] [--tool-results off|redact|block] [--detectors secrets,pii,injection]
  smind guardrail clear (--workspace <id> | --profile <id>)
  smind guardrail hits --workspace <id> [--limit N]
  smind guardrail allow <hitId> [--reason <text>]
  smind guardrail revoke <exceptionId>

Off by default. A mode turned on with no --detectors gets the recommended
set (secrets, injection). redact replaces each match with a marker and notes
it in the run's timeline; block refuses the prompt or the tool result. A
profile's setting replaces its workspace's for runs on that profile. allow
records an audited exception for the exact string a hit matched, in that
hit's workspace; revoke ends one. set, clear, allow and revoke are for people,
not agents.`

func cmdGuardrail(args []string) int {
	return runGuardrail(context.Background(), args, os.Stdout, os.Stderr)
}

func runGuardrail(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	if len(args) < 1 {
		fmt.Fprintln(stderr, guardrailUsage)
		return 2
	}
	verb, rest := args[0], args[1:]
	fs := flag.NewFlagSet("smind guardrail "+verb, flag.ContinueOnError)
	fs.SetOutput(stderr)
	wsID := fs.Int64("workspace", 0, "workspace id")
	profID := fs.Int64("profile", 0, "profile id")
	prompts := fs.String("prompts", "", "off, redact or block")
	tools := fs.String("tool-results", "", "off, redact or block")
	dets := fs.String("detectors", "", "comma-separated: secrets, pii, injection")
	limit := fs.Int("limit", 50, "hits to show")
	reason := fs.String("reason", "", "why the hit is a false positive")
	if err := fs.Parse(rest); err != nil {
		return 2
	}
	scope := map[string]any{}
	if *wsID > 0 {
		scope["workspaceId"] = *wsID
	}
	if *profID > 0 {
		scope["profileId"] = *profID
	}
	switch verb {
	case "show", "set", "clear":
		if len(scope) != 1 {
			fmt.Fprintf(stderr, "smind guardrail %s: give --workspace or --profile (one of them)\n", verb)
			return 2
		}
	case "hits":
		if *wsID <= 0 {
			fmt.Fprintln(stderr, "smind guardrail hits: --workspace is required")
			return 2
		}
	}
	var method string
	params := map[string]any{}
	for k, v := range scope {
		params[k] = v
	}
	switch verb {
	case "show":
		method = "guardrail.get"
	case "set":
		method = "guardrail.set"
		if *prompts == "" && *tools == "" && *dets == "" {
			fmt.Fprintln(stderr, "smind guardrail set: give --prompts, --tool-results or --detectors")
			return 2
		}
		cur, code := guardrailCurrent(ctx, scope, stderr)
		if code != 0 {
			return code
		}
		params["prompts"], params["toolResults"], params["detectors"] = cur.Prompts, cur.ToolResults, cur.Detectors
		if *prompts != "" {
			params["prompts"] = *prompts
		}
		if *tools != "" {
			params["toolResults"] = *tools
		}
		if *dets != "" {
			params["detectors"] = strings.Split(*dets, ",")
		}
	case "clear":
		method = "guardrail.set"
		params["clear"] = true
	case "hits":
		method = "guardrail.hits"
		params = map[string]any{"workspaceId": *wsID, "limit": *limit}
	case "allow", "revoke":
		if fs.NArg() != 1 {
			fmt.Fprintf(stderr, "smind guardrail %s: want one id\n%s\n", verb, guardrailUsage)
			return 2
		}
		id, err := strconv.ParseInt(fs.Arg(0), 10, 64)
		if err != nil || id <= 0 {
			fmt.Fprintf(stderr, "smind guardrail %s: invalid id %q\n", verb, fs.Arg(0))
			return 2
		}
		if verb == "allow" {
			method, params = "guardrail.allow", map[string]any{"hitId": id, "reason": *reason}
		} else {
			method, params = "guardrail.revoke", map[string]any{"exceptionId": id}
		}
	default:
		fmt.Fprintf(stderr, "smind guardrail: unknown command %q\n%s\n", verb, guardrailUsage)
		return 2
	}
	client, err := dialDaemon(ctx)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	defer client.Close()
	var raw json.RawMessage
	if err := client.Call(ctx, method, params, &raw); err != nil {
		fmt.Fprintf(stderr, "%s: %v\n", method, err)
		return 1
	}
	return printGuardrail(verb, raw, stdout, stderr)
}

type guardrailCfg struct {
	Prompts     string   `json:"prompts"`
	ToolResults string   `json:"toolResults"`
	Detectors   []string `json:"detectors"`
}

type guardrailSettingReply struct {
	Setting struct {
		Config    guardrailCfg `json:"config"`
		Set       bool         `json:"set"`
		UpdatedBy string       `json:"updatedBy"`
	} `json:"setting"`
	Exceptions []struct {
		ID        int64   `json:"id"`
		Kind      string  `json:"kind"`
		HitID     int64   `json:"hitId"`
		Reason    string  `json:"reason"`
		CreatedBy string  `json:"createdBy"`
		RevokedAt *string `json:"revokedAt"`
	} `json:"exceptions"`
}

// guardrailCurrent reads the scope's stored config, so set changes only the
// flags given.
func guardrailCurrent(ctx context.Context, scope map[string]any, stderr io.Writer) (guardrailCfg, int) {
	client, err := dialDaemon(ctx)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return guardrailCfg{}, 1
	}
	defer client.Close()
	var r guardrailSettingReply
	if err := client.Call(ctx, "guardrail.get", scope, &r); err != nil {
		fmt.Fprintf(stderr, "guardrail.get: %v\n", err)
		return guardrailCfg{}, 1
	}
	if !r.Setting.Set {
		return guardrailCfg{}, 0
	}
	return r.Setting.Config, 0
}

func printGuardrail(verb string, raw json.RawMessage, stdout, stderr io.Writer) int {
	switch verb {
	case "show", "set", "clear":
		var r guardrailSettingReply
		if err := json.Unmarshal(raw, &r); err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
		c := r.Setting.Config
		src := "unset (off; a profile follows its workspace)"
		if r.Setting.Set {
			src = "set by " + r.Setting.UpdatedBy
		}
		dets := strings.Join(c.Detectors, ", ")
		if dets == "" {
			dets = "none"
		}
		fmt.Fprintf(stdout, "prompts: %s\ntool results: %s\ndetectors: %s\nsetting: %s\n", c.Prompts, c.ToolResults, dets, src)
		if len(r.Exceptions) > 0 {
			fmt.Fprintln(stdout, "exceptions:")
			tw := tabwriter.NewWriter(stdout, 0, 2, 2, ' ', 0)
			for _, e := range r.Exceptions {
				state := "active"
				if e.RevokedAt != nil {
					state = "revoked"
				}
				fmt.Fprintf(tw, "  %d\t%s\thit %d\t%s\tby %s\t%s\n", e.ID, e.Kind, e.HitID, state, e.CreatedBy, e.Reason)
			}
			_ = tw.Flush()
		}
	case "hits":
		var r struct {
			Hits []struct {
				ID        int64  `json:"id"`
				RunID     string `json:"runId"`
				Direction string `json:"direction"`
				Source    string `json:"source"`
				Detector  string `json:"detector"`
				Kind      string `json:"kind"`
				Location  string `json:"location"`
				Action    string `json:"action"`
				CreatedAt string `json:"createdAt"`
			} `json:"hits"`
		}
		if err := json.Unmarshal(raw, &r); err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
		if len(r.Hits) == 0 {
			fmt.Fprintln(stdout, "no guardrail hits")
			return 0
		}
		tw := tabwriter.NewWriter(stdout, 0, 2, 2, ' ', 0)
		fmt.Fprintln(tw, "ID\tWHEN\tACTION\tDIRECTION\tSOURCE\tDETECTOR\tKIND\tLOCATION")
		for _, h := range r.Hits {
			fmt.Fprintf(tw, "%d\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n", h.ID, h.CreatedAt, h.Action, h.Direction, h.Source, h.Detector, h.Kind, h.Location)
		}
		_ = tw.Flush()
	case "allow", "revoke":
		var r struct {
			Exception struct {
				ID    int64  `json:"id"`
				Kind  string `json:"kind"`
				HitID int64  `json:"hitId"`
			} `json:"exception"`
		}
		if err := json.Unmarshal(raw, &r); err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
		if verb == "allow" {
			fmt.Fprintf(stdout, "exception %d: the string hit %d matched (%s) is allowed in its workspace\n", r.Exception.ID, r.Exception.HitID, r.Exception.Kind)
		} else {
			fmt.Fprintf(stdout, "exception %d revoked\n", r.Exception.ID)
		}
	}
	return 0
}
