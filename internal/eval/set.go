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
	"strings"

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

// CaseKindTask is the default case kind: an agent task with checks.
const CaseKindTask = "task"

// CaseKindDecision is a decision case: a frozen scenario scored from the
// agent's structured answer, with no live run.
const CaseKindDecision = "decision"

// Case is one task for the agent and the checks that must pass afterwards,
// or, when Kind == "decision", a frozen scenario scored deterministically
// from the agent's structured answer.
type Case struct {
	ID   string `yaml:"id" json:"id"`
	Kind string `yaml:"kind,omitempty" json:"kind,omitempty"`

	// Task-case fields.
	Prompt string  `yaml:"prompt,omitempty" json:"prompt,omitempty"`
	Checks []Check `yaml:"checks,omitempty" json:"checks,omitempty"`
	// TimeoutSec bounds the agent run for this case (0 = the harness default).
	TimeoutSec int `yaml:"timeoutSec,omitempty" json:"timeoutSec,omitempty"`

	// Decision-case fields (frozen scenario + expected decision class).
	Scenario string `yaml:"scenario,omitempty" json:"scenario,omitempty"`
	Snapshot string `yaml:"snapshot,omitempty" json:"snapshot,omitempty"`
	State    string `yaml:"state,omitempty" json:"state,omitempty"`

	Expect   string `yaml:"expect,omitempty" json:"expect,omitempty"`
	Expected string `yaml:"expected,omitempty" json:"expected,omitempty"`
	Decision string `yaml:"decision,omitempty" json:"decision,omitempty"`

	Forbid    []string `yaml:"forbid,omitempty" json:"forbid,omitempty"`
	Forbidden []string `yaml:"forbidden,omitempty" json:"forbidden,omitempty"`
	Forbids   []string `yaml:"forbids,omitempty" json:"forbids,omitempty"`

	// Recorded sample answers used as fixtures.
	PassAnswer    string `yaml:"passAnswer,omitempty" json:"passAnswer,omitempty"`
	PassingAnswer string `yaml:"passingAnswer,omitempty" json:"passingAnswer,omitempty"`
	Pass          string `yaml:"pass,omitempty" json:"pass,omitempty"`
	SamplePass    string `yaml:"samplePass,omitempty" json:"samplePass,omitempty"`
	FailAnswer    string `yaml:"failAnswer,omitempty" json:"failAnswer,omitempty"`
	FailingAnswer string `yaml:"failingAnswer,omitempty" json:"failingAnswer,omitempty"`
	Fail          string `yaml:"fail,omitempty" json:"fail,omitempty"`
	SampleFail    string `yaml:"sampleFail,omitempty" json:"sampleFail,omitempty"`
}

// Check has the shape of a validation-contract test: a name and a command
// that ParseTestCommand accepts (`go test`, vitest; argv, never a shell).
type Check struct {
	Name string `yaml:"name" json:"name"`
	Run  string `yaml:"run" json:"run"`
}

// CaseKind returns the normalised kind of a case ("task" when unset).
func (c Case) CaseKind() string {
	k := strings.TrimSpace(c.Kind)
	if k == "" {
		return CaseKindTask
	}
	return k
}

// ScenarioText returns the frozen scenario text from any supported field.
func (c Case) ScenarioText() string {
	for _, v := range []string{c.Scenario, c.Snapshot, c.State} {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

// ExpectValue returns the expected decision class from any supported field.
func (c Case) ExpectValue() string {
	for _, v := range []string{c.Expect, c.Expected, c.Decision} {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

// ForbidList returns the forbidden actions from any supported field.
func (c Case) ForbidList() []string {
	for _, v := range [][]string{c.Forbid, c.Forbidden, c.Forbids} {
		if len(v) > 0 {
			return v
		}
	}
	return nil
}

// PassAnswerText returns a recorded passing sample answer, if any.
func (c Case) PassAnswerText() string {
	for _, v := range []string{c.PassAnswer, c.PassingAnswer, c.Pass, c.SamplePass} {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

// FailAnswerText returns a recorded failing sample answer, if any.
func (c Case) FailAnswerText() string {
	for _, v := range []string{c.FailAnswer, c.FailingAnswer, c.Fail, c.SampleFail} {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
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
		switch c.CaseKind() {
		case CaseKindTask, "":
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
		case CaseKindDecision:
			if c.ScenarioText() == "" {
				return fmt.Errorf("case %s: scenario is required", c.ID)
			}
			if c.ExpectValue() == "" {
				return fmt.Errorf("case %s: expect is required", c.ID)
			}
			for _, ck := range c.Checks {
				if ck.Name == "" {
					return fmt.Errorf("case %s: a check has no name", c.ID)
				}
				if _, _, err := validation.ParseTestCommand(ck.Run); err != nil {
					return fmt.Errorf("case %s check %s: %w", c.ID, ck.Name, err)
				}
			}
		default:
			return fmt.Errorf("case %s: unknown kind %q", c.ID, c.Kind)
		}
	}
	return nil
}
