package main

import (
	"bufio"
	"crypto/subtle"
	"fmt"
	"io"
	"os"
	"strings"
	"text/tabwriter"

	"github.com/spacingmind/smind/internal/auth"
	"github.com/spacingmind/smind/internal/config"
)

const cmdUserUsage = `usage:
  smind user list
  smind user add <name> --role <read-only|operator|admin|service-account> [--password-stdin] [--token]
  smind user remove <name>
  smind user set-role <name> <read-only|operator|admin|service-account>
  smind user token <name>`

func cmdUser(args []string) int {
	return runUser(args, os.Stdin, os.Stdout, os.Stderr)
}

func runUser(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" || args[0] == "help" {
		fmt.Fprintln(stdout, cmdUserUsage)
		return 0
	}
	switch args[0] {
	case "list", "ls":
		return runUserList(args[1:], stdout, stderr)
	case "add":
		return runUserAdd(args[1:], stdin, stdout, stderr)
	case "remove", "rm":
		return runUserRemove(args[1:], stdout, stderr)
	case "set-role":
		return runUserSetRole(args[1:], stdout, stderr)
	case "token":
		return runUserToken(args[1:], stdout, stderr)
	default:
		fmt.Fprintf(stderr, "smind user: unknown subcommand %q\n%s\n", args[0], cmdUserUsage)
		return 2
	}
}

func runUserList(args []string, stdout, stderr io.Writer) int {
	if len(args) != 0 {
		fmt.Fprintf(stderr, "smind user list: unexpected arguments\n%s\n", cmdUserUsage)
		return 2
	}
	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintf(stderr, "smind user list: %v\n", err)
		return 1
	}
	if len(cfg.Auth.Users) == 0 {
		fmt.Fprintf(stdout, "no users configured (auth.enabled=%v)\n", cfg.Auth.Enabled)
		return 0
	}
	tw := tabwriter.NewWriter(stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "NAME\tROLE\tAUTH\tSTATUS")
	for _, u := range cfg.Auth.Users {
		var methods []string
		if u.PasswordHash != "" {
			methods = append(methods, "password")
		}
		if u.TokenHash != "" {
			methods = append(methods, "token")
		}
		authStr := "-"
		if len(methods) > 0 {
			authStr = strings.Join(methods, ",")
		}
		status := "active"
		if u.Disabled {
			status = "disabled"
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", u.Name, u.Role, authStr, status)
	}
	_ = tw.Flush()
	if !cfg.Auth.Enabled {
		fmt.Fprintln(stdout, "note: auth.enabled is false (run `smind config set auth.enabled true` and restart to enforce roles)")
	}
	return 0
}

func runUserAdd(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	var name, roleStr string
	var passwordStdin, wantToken bool
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--role":
			if i+1 >= len(args) {
				fmt.Fprintf(stderr, "smind user add: --role requires a value\n%s\n", cmdUserUsage)
				return 2
			}
			i++
			roleStr = args[i]
		case strings.HasPrefix(a, "--role="):
			roleStr = strings.TrimPrefix(a, "--role=")
		case a == "--password-stdin":
			passwordStdin = true
		case a == "--token":
			wantToken = true
		case strings.HasPrefix(a, "-"):
			fmt.Fprintf(stderr, "smind user add: unknown flag %q\n%s\n", a, cmdUserUsage)
			return 2
		case name == "":
			name = a
		default:
			fmt.Fprintf(stderr, "smind user add: unexpected argument %q\n%s\n", a, cmdUserUsage)
			return 2
		}
	}
	if name == "" || roleStr == "" {
		fmt.Fprintf(stderr, "smind user add: <name> and --role are required\n%s\n", cmdUserUsage)
		return 2
	}
	if !auth.ValidUsername(name) {
		fmt.Fprintf(stderr, "smind user add: invalid username %q (use lowercase [a-z0-9._-], starting with [a-z0-9])\n", name)
		return 2
	}
	role, err := auth.ParseRole(roleStr)
	if err != nil {
		fmt.Fprintf(stderr, "smind user add: %v\n", err)
		return 2
	}
	if role == auth.RoleServiceAccount {
		if passwordStdin {
			fmt.Fprintln(stderr, "smind user add: service-account uses a bearer token, not a password")
			return 2
		}
		wantToken = true
	}
	if !passwordStdin && !wantToken {
		// Default to issuing a bearer token when no password flag is given.
		wantToken = true
	}

	u := config.AuthUserConfig{Name: name, Role: string(role)}
	if passwordStdin {
		line, err := readLine(stdin)
		if err != nil {
			fmt.Fprintf(stderr, "smind user add: read password from stdin: %v\n", err)
			return 1
		}
		hash, err := auth.HashPassword(line)
		if err != nil {
			fmt.Fprintf(stderr, "smind user add: %v\n", err)
			return 1
		}
		u.PasswordHash = hash
	}
	var rawToken string
	if wantToken {
		raw, hash, err := auth.GenerateUserToken(role)
		if err != nil {
			fmt.Fprintf(stderr, "smind user add: %v\n", err)
			return 1
		}
		rawToken = raw
		u.TokenHash = hash
	}
	if err := config.UpsertAuthUser(u); err != nil {
		fmt.Fprintf(stderr, "smind user add: %v\n", err)
		return 1
	}
	fmt.Fprintf(stdout, "saved user %s (%s) in %s\n", u.Name, u.Role, config.Path())
	if rawToken != "" {
		fmt.Fprintf(stdout, "token (shown once): %s\n", rawToken)
	}
	return 0
}

func runUserRemove(args []string, stdout, stderr io.Writer) int {
	if len(args) != 1 || strings.HasPrefix(args[0], "-") {
		fmt.Fprintf(stderr, "smind user remove: <name> is required\n%s\n", cmdUserUsage)
		return 2
	}
	if err := config.RemoveAuthUser(args[0]); err != nil {
		fmt.Fprintf(stderr, "smind user remove: %v\n", err)
		return 1
	}
	fmt.Fprintf(stdout, "removed user %s from %s (restart the daemon to apply)\n", args[0], config.Path())
	return 0
}

func runUserSetRole(args []string, stdout, stderr io.Writer) int {
	if len(args) != 2 {
		fmt.Fprintf(stderr, "smind user set-role: <name> and <role> are required\n%s\n", cmdUserUsage)
		return 2
	}
	name := args[0]
	role, err := auth.ParseRole(args[1])
	if err != nil {
		fmt.Fprintf(stderr, "smind user set-role: %v\n", err)
		return 2
	}
	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintf(stderr, "smind user set-role: %v\n", err)
		return 1
	}
	for _, u := range cfg.Auth.Users {
		if u.Name == name {
			if role == auth.RoleServiceAccount && u.PasswordHash != "" {
				fmt.Fprintf(stderr, "smind user set-role: %s has a passwordHash; service-account cannot use password login\n", name)
				return 1
			}
			u.Role = string(role)
			if err := config.UpsertAuthUser(u); err != nil {
				fmt.Fprintf(stderr, "smind user set-role: %v\n", err)
				return 1
			}
			fmt.Fprintf(stdout, "updated %s role to %s in %s (restart the daemon to apply)\n", name, role, config.Path())
			return 0
		}
	}
	fmt.Fprintf(stderr, "smind user set-role: user %q not found\n", name)
	return 1
}

func runUserToken(args []string, stdout, stderr io.Writer) int {
	if len(args) != 1 || strings.HasPrefix(args[0], "-") {
		fmt.Fprintf(stderr, "smind user token: <name> is required\n%s\n", cmdUserUsage)
		return 2
	}
	name := args[0]
	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintf(stderr, "smind user token: %v\n", err)
		return 1
	}
	for _, u := range cfg.Auth.Users {
		if u.Name == name {
			raw, hash, err := auth.GenerateUserToken(auth.Role(u.Role))
			if err != nil {
				fmt.Fprintf(stderr, "smind user token: %v\n", err)
				return 1
			}
			u.TokenHash = hash
			if err := config.UpsertAuthUser(u); err != nil {
				fmt.Fprintf(stderr, "smind user token: %v\n", err)
				return 1
			}
			fmt.Fprintf(stdout, "rotated token for %s in %s (restart the daemon to apply)\n", name, config.Path())
			fmt.Fprintf(stdout, "token (shown once): %s\n", raw)
			return 0
		}
	}
	fmt.Fprintf(stderr, "smind user token: user %q not found\n", name)
	return 1
}

func readLine(r io.Reader) (string, error) {
	sc := bufio.NewScanner(r)
	if !sc.Scan() {
		if err := sc.Err(); err != nil {
			return "", err
		}
		return "", fmt.Errorf("empty input")
	}
	return sc.Text(), nil
}

// checkCLIRole enforces optional role checks for local-only CLI subcommands
// when SMIND_TOKEN is set and auth.enabled is true (Issue #1299). Daemon-backed
// RPC commands are also enforced server-side over /ws with the same token.
// When auth.enabled is false or SMIND_TOKEN is unset, this is a no-op so
// single-user CLI behaviour is unchanged.
func checkCLIRole(args []string, stderr io.Writer) (int, bool) {
	tok := strings.TrimSpace(os.Getenv(envToken))
	if tok == "" {
		return 0, false
	}
	cfg, err := config.Load()
	if err != nil || !cfg.Auth.Enabled {
		return 0, false
	}
	p, ok := cfg.Auth.Directory().AuthenticateToken(tok)
	if !ok {
		// Allow daemon standing token if someone explicitly passed it.
		if daemonTok, err := auth.LoadOrCreateToken(config.Dir()); err == nil && daemonTok != "" && subtle.ConstantTimeCompare([]byte(tok), []byte(daemonTok)) == 1 {
			return 0, false
		}
		fmt.Fprintln(stderr, "smind: invalid SMIND_TOKEN")
		return 1, true
	}
	words := nonFlagWords(args, 2)
	if len(words) == 0 {
		return 0, false
	}
	// Check local-only admin commands that edit config.yaml or daemon state directly.
	needsAdmin := false
	switch words[0] {
	case "set-password", "service", "update", "serve":
		needsAdmin = true
	case "config":
		if len(words) >= 2 && (words[1] == "set" || words[1] == "unset") {
			needsAdmin = true
		}
	case "user":
		if len(words) >= 2 && words[1] != "list" && words[1] != "ls" && words[1] != "help" {
			needsAdmin = true
		}
	case "identity":
		if len(words) >= 2 && words[1] == "reset" {
			needsAdmin = true
		}
	}
	if needsAdmin && p.Role != auth.RoleAdmin {
		fmt.Fprintf(stderr, "smind %s: role %q is not permitted (requires admin)\n", strings.Join(words, " "), p.Role)
		return 1, true
	}
	return 0, false
}
