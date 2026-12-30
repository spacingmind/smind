package main

import (
	"fmt"
	"strconv"
	"strings"
)

// subcommandArgs is a parsed subcommand command line: flags may appear before or
// after the positionals, as `--flag value` or `--flag=value`.
type subcommandArgs struct {
	pos   []string
	vals  map[string]string
	bools map[string]bool
}

func parseSubcommandArgs(args []string, valueFlags, boolFlags []string) (subcommandArgs, error) {
	a := subcommandArgs{vals: map[string]string{}, bools: map[string]bool{}}
	isIn := func(set []string, s string) bool {
		for _, v := range set {
			if v == s {
				return true
			}
		}
		return false
	}
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if !strings.HasPrefix(arg, "--") {
			a.pos = append(a.pos, arg)
			continue
		}
		name, value, hasValue := strings.Cut(arg, "=")
		switch {
		case isIn(boolFlags, name):
			a.bools[name] = true
			if hasValue {
				b, err := strconv.ParseBool(value)
				if err != nil {
					return a, fmt.Errorf("%s: %q is not a boolean", name, value)
				}
				a.bools[name] = b
			}
		case isIn(valueFlags, name):
			if !hasValue {
				if i+1 >= len(args) {
					return a, fmt.Errorf("flag %q needs a value", name)
				}
				i++
				value = args[i]
			}
			a.vals[name] = value
		default:
			return a, fmt.Errorf("unknown flag %q", name)
		}
	}
	return a, nil
}

func parsePositiveID(s, what string) (int64, error) {
	id, err := strconv.ParseInt(s, 10, 64)
	if err != nil || id <= 0 {
		return 0, fmt.Errorf("%s: %q is not a positive integer", what, s)
	}
	return id, nil
}
