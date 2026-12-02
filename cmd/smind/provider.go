package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
)

const providerUsage = `Usage:
  smind provider list [--include-inactive]
  smind provider set-secret <provider> <name> < secret-file
    Secret values are read from stdin only.
  smind provider update <id> [--models a,b] [--add-models a,b] [--disallow T,U] [--inherit-claude-config=true|false] [--allow-gateway-auto=true|false]
    --models                  replace the instance's model list ("" removes the field)
    --add-models              models added to the provider's own catalog ("" removes the field)
    --disallow                tools the instance may not call ("" removes the field)
    --inherit-claude-config   true/false: share ~/.claude instead of a private config directory
    --allow-gateway-auto      true/false: re-enable auto mode on a gateway instance (human only)
`

// providerDial is a variable so tests can stub the daemon connection.
var providerDial = cooldownDial

func cmdProvider(args []string) int {
	return runProvider(context.Background(), args, osStdout, osStderr)
}

// runProvider is cmdProvider with its environment injected. Exit codes:
// 0 the command succeeded, 1 a daemon or call error, 2 usage.
func runProvider(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	return runProviderWithInput(ctx, args, os.Stdin, stdout, stderr)
}

func runProviderWithInput(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if len(args) > 0 {
		switch args[0] {
		case "update":
			return runProviderUpdate(ctx, args[1:], stdout, stderr)
		case "list":
			return runProviderList(ctx, args[1:], stdout, stderr)
		case "set-secret":
			return runProviderSetSecret(ctx, args[1:], stdin, stdout, stderr)
		}
	}
	fmt.Fprint(stderr, providerUsage)
	return 2
}

func runProviderList(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("provider list", flag.ContinueOnError)
	fs.SetOutput(stderr)
	inactive := fs.Bool("include-inactive", false, "include inactive plugin providers")
	if err := fs.Parse(args); err != nil || fs.NArg() != 0 {
		fmt.Fprint(stderr, providerUsage)
		return 2
	}
	call, closeFn, err := providerDial(ctx)
	if err != nil {
		return cooldownDialError(err, stderr)
	}
	defer closeFn()
	var res struct {
		Providers []struct {
			ID          string `json:"id"`
			Label       string `json:"label"`
			Plugin      string `json:"plugin"`
			Inactive    bool   `json:"inactive"`
			PluginState string `json:"pluginState"`
			SecretSlots []struct {
				Name     string `json:"name"`
				Label    string `json:"label"`
				Required bool   `json:"required"`
			} `json:"secretSlots"`
			Secrets []struct {
				Name string `json:"name"`
				Set  bool   `json:"set"`
			} `json:"secrets"`
			Gate *struct {
				Reason string `json:"reason"`
				Action *struct {
					Label  string `json:"label"`
					Target string `json:"target"`
				} `json:"action"`
			} `json:"gate"`
		} `json:"providers"`
	}
	if err := call(ctx, "provider.list", map[string]any{"includeInactive": *inactive}, &res); err != nil {
		fmt.Fprintf(stderr, "smind: %v\n", err)
		return 1
	}
	for _, p := range res.Providers {
		fmt.Fprintf(stdout, "%s  %s", p.ID, p.Label)
		if p.Plugin != "" {
			fmt.Fprintf(stdout, "  (plugin %s)", p.Plugin)
		}
		if p.Inactive {
			fmt.Fprintf(stdout, "  inactive (%s)", p.PluginState)
		}
		if p.Gate != nil {
			fmt.Fprintf(stdout, "  [%s]", p.Gate.Reason)
		}
		fmt.Fprintln(stdout)
		if p.Gate != nil && p.Gate.Action != nil && p.Gate.Action.Label != "" {
			fmt.Fprintf(stdout, "  action: %s", p.Gate.Action.Label)
			if p.Gate.Action.Target != "" {
				fmt.Fprintf(stdout, " (%s)", p.Gate.Action.Target)
			}
			fmt.Fprintln(stdout)
		}
		for _, slot := range p.SecretSlots {
			requirement, state := "optional", "not set"
			if slot.Required {
				requirement = "required"
			}
			for _, secret := range p.Secrets {
				if secret.Name == slot.Name && secret.Set {
					state = "set"
					break
				}
			}
			label := slot.Name
			if slot.Label != "" {
				label = slot.Label + " (" + slot.Name + ")"
			}
			fmt.Fprintf(stdout, "  secret: %s · %s · %s\n", label, requirement, state)
		}
	}
	return 0
}

func runProviderSetSecret(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	// Validate before reading stdin or dialing; never echo extra arguments.
	if len(args) != 2 || args[0] == "" || args[1] == "" {
		fmt.Fprint(stderr, providerUsage)
		return 2
	}
	raw, err := io.ReadAll(stdin)
	if err != nil {
		fmt.Fprintln(stderr, "smind: could not read secret from stdin")
		return 1
	}
	// Accept a line piped by echo without stripping meaningful whitespace.
	value := strings.TrimSuffix(strings.TrimSuffix(string(raw), "\n"), "\r")
	call, closeFn, err := providerDial(ctx)
	if err != nil {
		return cooldownDialError(err, stderr)
	}
	defer closeFn()
	var res map[string]any
	if err := call(ctx, "provider.setSecret", map[string]any{"instanceId": args[0], "name": args[1], "value": value}, &res); err != nil {
		// A daemon error must never echo the submitted secret.
		fmt.Fprintln(stderr, "smind: provider.setSecret failed")
		return 1
	}
	fmt.Fprintln(stdout, "Secret saved.")
	return 0
}

func runProviderUpdate(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 || args[0] == "" {
		fmt.Fprint(stderr, providerUsage)
		return 2
	}
	id := args[0]
	fs := flag.NewFlagSet("provider update", flag.ContinueOnError)
	fs.SetOutput(stderr)
	models := fs.String("models", "", "comma-separated model ids that replace the list")
	addModels := fs.String("add-models", "", "comma-separated model ids added to the catalog")
	disallow := fs.String("disallow", "", "comma-separated tool names the instance may not call")
	inherit := fs.String("inherit-claude-config", "", "share ~/.claude instead of a private config directory")
	gatewayAuto := fs.String("allow-gateway-auto", "", "re-enable auto mode on a gateway instance (human only)")
	if err := fs.Parse(args[1:]); err != nil || fs.NArg() > 0 {
		fmt.Fprint(stderr, providerUsage)
		return 2
	}
	// fs.Visit sees only the flags given on the command line: a field is
	// sent only when its flag was named, an explicitly empty value meaning
	// "remove the field" rather than "leave it alone".
	given := map[string]bool{}
	fs.Visit(func(f *flag.Flag) { given[f.Name] = true })
	if len(given) == 0 {
		fmt.Fprint(stderr, providerUsage)
		return 2
	}
	params := map[string]any{"id": id}
	if given["models"] {
		params["models"] = providerModelList(*models)
	}
	if given["add-models"] {
		params["additionalModels"] = providerModelList(*addModels)
	}
	if given["disallow"] {
		params["disallowedTools"] = providerToolList(*disallow)
	}
	if given["inherit-claude-config"] {
		b, err := strconv.ParseBool(*inherit)
		if err != nil {
			fmt.Fprint(stderr, providerUsage)
			return 2
		}
		params["inheritClaudeConfig"] = b
	}
	if given["allow-gateway-auto"] {
		b, err := strconv.ParseBool(*gatewayAuto)
		if err != nil {
			fmt.Fprint(stderr, providerUsage)
			return 2
		}
		params["allowGatewayAuto"] = b
	}

	call, closeFn, err := providerDial(ctx)
	if err != nil {
		return cooldownDialError(err, stderr)
	}
	defer closeFn()

	var res struct {
		ID string `json:"id"`
	}
	if err := call(ctx, "provider.updateInstance", params, &res); err != nil {
		fmt.Fprintf(stderr, "smind: %v\n", err)
		return 1
	}
	fmt.Fprintf(stdout, "Updated %s.\n", id)
	return 0
}

// providerSplitList splits a comma-separated flag value, trimming spaces
// around each item and dropping the empty ones.
func providerSplitList(value string) []string {
	var out []string
	for _, part := range strings.Split(value, ",") {
		if item := strings.TrimSpace(part); item != "" {
			out = append(out, item)
		}
	}
	return out
}

// providerModelList always returns a non-nil slice, so an explicitly empty
// --models marshals to [] (remove the field), not null (absent).
func providerModelList(value string) []map[string]any {
	out := []map[string]any{}
	for _, id := range providerSplitList(value) {
		out = append(out, map[string]any{"id": id})
	}
	return out
}

func providerToolList(value string) []string {
	items := providerSplitList(value)
	if items == nil {
		return []string{}
	}
	return items
}
