// Package eval is the on-demand evaluation harness (#1153): it runs a set of
// named tasks (cases) against one provider/profile, each in its own isolated
// worktree, records pass/fail, cost, duration and failure kind per case, and
// compares a run with a baseline. It never calls a provider itself: the Agent
// interface is the only seam, so tests use fakes and a live eval is a human
// action (`smind eval run`).
package eval

import (
	"errors"
	"fmt"
	"regexp"

	"gopkg.in/yaml.v3"

	"github.com/spacingmind/smind/internal/validation"
)

// MaxCases bounds one set so a typo cannot start hundreds of live runs.
const MaxCases = 50

var idRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)

// Set is an eval set file: named cases plus the checks that decide each one.
type Set struct {
	Name string `yaml:"name" json:"name"`
	// Base is the git ref every case's worktree starts from (default HEAD).
	Base  string `yaml:"base,omitempty" json:"base,omitempty"`
	Cases []Case `yaml:"cases" json:"cases"`
}

// Case is one task for the agent and the checks that must pass afterwards.
type Case struct {
	ID     string  `yaml:"id" json:"id"`
	Prompt string  `yaml:"prompt" json:"prompt"`
	Checks []Check `yaml:"checks" json:"checks"`
	// TimeoutSec bounds the agent run for this case (0 = the harness default).
	TimeoutSec int `yaml:"timeoutSec,omitempty" json:"timeoutSec,omitempty"`
}

// Check has the shape of a validation-contract test: a name and a command
// that ParseTestCommand accepts (`go test`, vitest; argv, never a shell).
type Check struct {
	Name string `yaml:"name" json:"name"`
	Run  string `yaml:"run" json:"run"`
}

// ParseSet decodes and validates an eval set.
func ParseSet(src []byte) (Set, error) {
	var s Set
	if err := yaml.Unmarshal(src, &s); err != nil {
		return Set{}, fmt.Errorf("parse eval set: %w", err)
	}
	if err := s.Validate(); err != nil {
		return Set{}, err
	}
	return s, nil
}

// Validate checks ids, prompts and that every check command is runnable.
func (s Set) Validate() error {
	if !idRe.MatchString(s.Name) {
		return fmt.Errorf("eval set name %q must match %s", s.Name, idRe)
	}
	if len(s.Cases) == 0 {
		return errors.New("eval set has no cases")
	}
	if len(s.Cases) > MaxCases {
		return fmt.Errorf("eval set has %d cases (max %d)", len(s.Cases), MaxCases)
	}
	seen := map[string]bool{}
	for _, c := range s.Cases {
		if !idRe.MatchString(c.ID) {
			return fmt.Errorf("case id %q must match %s", c.ID, idRe)
		}
		if seen[c.ID] {
			return fmt.Errorf("duplicate case id %q", c.ID)
		}
		seen[c.ID] = true
		if c.Prompt == "" {
			return fmt.Errorf("case %s: prompt is required", c.ID)
		}
		if len(c.Checks) == 0 {
			return fmt.Errorf("case %s: at least one check is required", c.ID)
		}
		for _, ck := range c.Checks {
			if ck.Name == "" {
				return fmt.Errorf("case %s: a check has no name", c.ID)
			}
			if _, _, err := validation.ParseTestCommand(ck.Run); err != nil {
				return fmt.Errorf("case %s check %s: %w", c.ID, ck.Name, err)
			}
		}
	}
	return nil
}
