package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"time"
)

// smind company (#1573): the Human's company profile, which every new chat's
// first prompt carries ahead of the workspace context.

const companyUsage = `usage:
  smind company show [--json] [--preview]
  smind company set [--product <text>] [--customers <text>] [--voice <text>] [--never-do <text>] [--links <text>] [--json]
  smind company clear
set changes only the fields it names; a value of - reads that field from stdin. set and clear are human-only.`

type companyCLIProfile struct {
	Product   string `json:"product"`
	Customers string `json:"customers"`
	Voice     string `json:"voice"`
	NeverDo   string `json:"neverDo"`
	Links     string `json:"links"`
}

type companyCLIView struct {
	Profile   companyCLIProfile `json:"profile"`
	Preview   string            `json:"preview"`
	UpdatedAt *time.Time        `json:"updatedAt,omitempty"`
	PromptCap int               `json:"promptCapBytes"`
}

func cmdCompany(args []string) int {
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, companyUsage)
		return 2
	}
	switch args[0] {
	case "show", "get":
		return cmdCompanyShow(args[1:])
	case "set":
		return cmdCompanySet(args[1:], os.Stdin)
	case "clear":
		return cmdCompanyClear(args[1:])
	case "-h", "--help", "help":
		fmt.Println(companyUsage)
		return 0
	}
	fmt.Fprintf(os.Stderr, "smind company: unknown subcommand %q\n%s\n", args[0], companyUsage)
	return 2
}

func companyCall(sub, method string, params any, out *companyCLIView) int {
	client, err := dialDaemon(context.Background())
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	defer client.Close()
	if err := client.Call(context.Background(), method, params, out); err != nil {
		fmt.Fprintf(os.Stderr, "smind company %s: %v\n", sub, err)
		return 1
	}
	return 0
}

func cmdCompanyShow(args []string) int {
	fs := flag.NewFlagSet("company show", flag.ContinueOnError)
	asJSON := fs.Bool("json", false, "output JSON")
	preview := fs.Bool("preview", false, "print the exact text a new chat's first prompt carries")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	var v companyCLIView
	if code := companyCall("show", "company.profile.get", map[string]any{}, &v); code != 0 {
		return code
	}
	return printCompanyView(v, *asJSON, *preview)
}

func cmdCompanySet(args []string, stdin io.Reader) int {
	fs := flag.NewFlagSet("company set", flag.ContinueOnError)
	type field struct {
		name, help string
		value      *string
		set        bool
	}
	fields := []*field{
		{name: "product", help: "what the company sells"},
		{name: "customers", help: "who its customers are"},
		{name: "voice", help: "how it speaks"},
		{name: "never-do", help: "what an agent must never do"},
		{name: "links", help: "useful links"},
	}
	for _, f := range fields {
		f.value = fs.String(f.name, "", f.help)
	}
	asJSON := fs.Bool("json", false, "output JSON")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(os.Stderr, "smind company set: unexpected argument %q\n%s\n", fs.Arg(0), companyUsage)
		return 2
	}
	fs.Visit(func(fl *flag.Flag) {
		for _, f := range fields {
			if f.name == fl.Name {
				f.set = true
			}
		}
	})
	named := false
	stdinUsed := false
	for _, f := range fields {
		if !f.set {
			continue
		}
		named = true
		if *f.value == "-" {
			if stdinUsed {
				fmt.Fprintln(os.Stderr, "smind company set: only one field can be read from stdin")
				return 2
			}
			stdinUsed = true
			b, err := io.ReadAll(stdin)
			if err != nil {
				fmt.Fprintf(os.Stderr, "smind company set: read stdin: %v\n", err)
				return 1
			}
			*f.value = string(b)
		}
	}
	if !named {
		fmt.Fprintf(os.Stderr, "smind company set: name at least one field\n%s\n", companyUsage)
		return 2
	}

	var current companyCLIView
	if code := companyCall("set", "company.profile.get", map[string]any{}, &current); code != 0 {
		return code
	}
	p := current.Profile
	for _, f := range fields {
		if !f.set {
			continue
		}
		switch f.name {
		case "product":
			p.Product = *f.value
		case "customers":
			p.Customers = *f.value
		case "voice":
			p.Voice = *f.value
		case "never-do":
			p.NeverDo = *f.value
		case "links":
			p.Links = *f.value
		}
	}
	var v companyCLIView
	if code := companyCall("set", "company.profile.set", map[string]any{"profile": p}, &v); code != 0 {
		return code
	}
	return printCompanyView(v, *asJSON, false)
}

func cmdCompanyClear(args []string) int {
	if len(args) > 0 {
		fmt.Fprintf(os.Stderr, "smind company clear: unexpected argument %q\n", args[0])
		return 2
	}
	var v companyCLIView
	if code := companyCall("clear", "company.profile.set", map[string]any{"profile": companyCLIProfile{}}, &v); code != 0 {
		return code
	}
	fmt.Println("company profile cleared")
	return 0
}

func printCompanyView(v companyCLIView, asJSON, preview bool) int {
	if asJSON {
		b, _ := json.MarshalIndent(v, "", "  ")
		fmt.Println(string(b))
		return 0
	}
	if preview {
		fmt.Print(v.Preview)
		return 0
	}
	rows := []struct{ label, value string }{
		{"Product", v.Profile.Product},
		{"Customers", v.Profile.Customers},
		{"Voice", v.Profile.Voice},
		{"Never do", v.Profile.NeverDo},
		{"Links", v.Profile.Links},
	}
	empty := true
	for _, r := range rows {
		if strings.TrimSpace(r.value) == "" {
			continue
		}
		empty = false
		fmt.Printf("%s:\n%s\n\n", r.label, r.value)
	}
	if empty {
		fmt.Println("no company profile (new chats start without one)")
		return 0
	}
	if v.UpdatedAt != nil {
		fmt.Printf("updated %s; new chats get at most %d bytes of it\n", v.UpdatedAt.Local().Format(time.RFC3339), v.PromptCap)
	}
	return 0
}
