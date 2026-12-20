// Package workflow runs the Human's multi-step workflows (#1294, Discussion
// #1150). The data model is a graph (steps, edges with conditions, loops and
// parallel groups); this version runs linear pipelines on it and refuses the
// rest with a clear error, so a definition that loads today keeps its meaning
// when branching is added.
//
// A run owns one task. Each step is a new chat on that task with the step's
// profile and brief, so the steps share the worktree and the task tree shows
// the run. A step settles only on a handoff (a handoff_submit row or a fenced
// json handoff) or, for expect: verdict, a validation verdict (#1207). The run's
// state lives in the store, so a daemon restart continues where it stopped.
package workflow

import (
	"encoding/json"
	"fmt"
	"io"
	"regexp"
	"strings"
	"text/template"
	"unicode/utf8"

	"gopkg.in/yaml.v3"
)

// Limits on a definition.
const (
	MaxSteps      = 20
	MaxBriefBytes = 8000
	MaxNameLen    = 64
)

// Step expectations: what settles a step.
const (
	ExpectHandoff = "handoff"
	ExpectVerdict = "verdict"
)

// Failure policies (Discussion #1150 decision 4: stop on the first failure,
// with an explicit per-step override).
const (
	OnFailureStop     = "stop"
	OnFailureContinue = "continue"
)

// Definition is a workflow as the Human writes it (YAML or JSON).
type Definition struct {
	Name        string `yaml:"name" json:"name"`
	Description string `yaml:"description,omitempty" json:"description,omitempty"`
	// Worktree is the run task's worktree mode: git (default) or none.
	Worktree string `yaml:"worktree,omitempty" json:"worktree,omitempty"`
	// AgentStart lets an agent run start this workflow with the
	// workflow_start MCP tool, in its own task's workspace. Off by default:
	// the Human opts each workflow in.
	AgentStart bool   `yaml:"agentStart,omitempty" json:"agentStart,omitempty"`
	Steps      []Step `yaml:"steps" json:"steps"`
	// Edges are optional: without them the steps run in the order written.
	Edges []Edge `yaml:"edges,omitempty" json:"edges,omitempty"`
}

// Step is one node of the graph.
type Step struct {
	ID string `yaml:"id" json:"id"`
	// Profile names the agent profile the step's chat runs with.
	Profile string `yaml:"profile" json:"profile"`
	// Brief is a text/template: {{.Input}}, {{.Workflow}}, {{.Step}},
	// {{.Index}}, {{.Count}}, {{.Prev.ID}}, {{.Prev.Summary}}.
	Brief     string `yaml:"brief" json:"brief"`
	Expect    string `yaml:"expect,omitempty" json:"expect,omitempty"`
	OnFailure string `yaml:"onFailure,omitempty" json:"onFailure,omitempty"`
	// Group puts the step in a parallel group (not run yet).
	Group string `yaml:"group,omitempty" json:"group,omitempty"`
}

// Edge links two steps. When is a condition (not run yet); an edge back to
// an earlier step is a loop (not run yet).
type Edge struct {
	From string `yaml:"from" json:"from"`
	To   string `yaml:"to" json:"to"`
	When string `yaml:"when,omitempty" json:"when,omitempty"`
}

var (
	nameRe   = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9 ._-]*$`)
	stepIDRe = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,31}$`)
)

// Parse reads a definition from YAML (JSON is valid YAML), fills defaults
// and validates it.
func Parse(text string) (Definition, error) {
	var d Definition
	dec := yaml.NewDecoder(strings.NewReader(text))
	dec.KnownFields(true)
	if err := dec.Decode(&d); err != nil {
		return Definition{}, fmt.Errorf("workflow definition: %w", err)
	}
	d = d.WithDefaults()
	if err := d.Validate(); err != nil {
		return Definition{}, err
	}
	return d, nil
}

// FromJSON reads a stored definition (already validated when saved).
func FromJSON(text string) (Definition, error) {
	var d Definition
	if err := json.Unmarshal([]byte(text), &d); err != nil {
		return Definition{}, fmt.Errorf("workflow definition: %w", err)
	}
	return d.WithDefaults(), nil
}

// JSON is the stored form.
func (d Definition) JSON() string {
	b, _ := json.Marshal(d)
	return string(b)
}

// WithDefaults fills expect, onFailure and worktree.
func (d Definition) WithDefaults() Definition {
	if d.Worktree == "" {
		d.Worktree = "git"
	}
	steps := make([]Step, len(d.Steps))
	for i, s := range d.Steps {
		if s.Expect == "" {
			s.Expect = ExpectHandoff
		}
		if s.OnFailure == "" {
			s.OnFailure = OnFailureStop
		}
		steps[i] = s
	}
	d.Steps = steps
	return d
}

// Validate checks the definition and that it is a linear pipeline, the one
// shape this version runs.
func (d Definition) Validate() error {
	if len(d.Name) == 0 || len(d.Name) > MaxNameLen || !nameRe.MatchString(d.Name) {
		return fmt.Errorf("name must be 1-%d chars of letters, digits, space, '.', '_' or '-'", MaxNameLen)
	}
	if d.Worktree != "git" && d.Worktree != "none" {
		return fmt.Errorf("worktree must be git or none, got %q", d.Worktree)
	}
	if len(d.Steps) == 0 || len(d.Steps) > MaxSteps {
		return fmt.Errorf("a workflow needs 1-%d steps, got %d", MaxSteps, len(d.Steps))
	}
	seen := map[string]int{}
	for i, s := range d.Steps {
		where := fmt.Sprintf("step %d", i+1)
		if !stepIDRe.MatchString(s.ID) {
			return fmt.Errorf("%s: id %q must be 1-32 chars of a-z, 0-9, '_' or '-'", where, s.ID)
		}
		where = fmt.Sprintf("step %q", s.ID)
		if _, dup := seen[s.ID]; dup {
			return fmt.Errorf("%s: id is used twice", where)
		}
		seen[s.ID] = i
		if strings.TrimSpace(s.Profile) == "" {
			return fmt.Errorf("%s: profile is required", where)
		}
		if strings.TrimSpace(s.Brief) == "" || len(s.Brief) > MaxBriefBytes || !utf8.ValidString(s.Brief) {
			return fmt.Errorf("%s: brief is required (UTF-8, %d bytes max)", where, MaxBriefBytes)
		}
		t, err := template.New(s.ID).Option("missingkey=error").Parse(s.Brief)
		if err != nil {
			return fmt.Errorf("%s: brief: %w", where, err)
		}
		if err := t.Execute(io.Discard, BriefData{}); err != nil {
			return fmt.Errorf("%s: brief: %w", where, err)
		}
		switch s.Expect {
		case ExpectHandoff, ExpectVerdict:
		default:
			return fmt.Errorf("%s: expect must be handoff or verdict, got %q", where, s.Expect)
		}
		switch s.OnFailure {
		case OnFailureStop, OnFailureContinue:
		default:
			return fmt.Errorf("%s: onFailure must be stop or continue, got %q", where, s.OnFailure)
		}
		if s.Group != "" {
			return fmt.Errorf("%s: parallel groups are not supported yet (this version runs linear pipelines)", where)
		}
	}
	if len(d.Edges) == 0 {
		return nil
	}
	// Explicit edges must spell out the chain step 1 -> 2 -> ... -> n.
	if len(d.Edges) != len(d.Steps)-1 {
		return fmt.Errorf("edges: a linear pipeline has exactly %d edges (one from each step to the next), got %d", len(d.Steps)-1, len(d.Edges))
	}
	for i, e := range d.Edges {
		from, okFrom := seen[e.From]
		to, okTo := seen[e.To]
		switch {
		case !okFrom || !okTo:
			return fmt.Errorf("edge %d: %q -> %q names an unknown step", i+1, e.From, e.To)
		case e.When != "":
			return fmt.Errorf("edge %d: conditions are not supported yet (this version runs linear pipelines)", i+1)
		case to <= from:
			return fmt.Errorf("edge %d: %q -> %q goes back to an earlier step; loops are not supported yet", i+1, e.From, e.To)
		case from != i || to != i+1:
			return fmt.Errorf("edge %d: %q -> %q is not step %d -> step %d; list the steps in the order they run", i+1, e.From, e.To, i+1, i+2)
		}
	}
	return nil
}

// BriefData is what a step's brief template sees.
type BriefData struct {
	Workflow string
	Input    string
	Step     string
	Index    int
	Count    int
	Prev     PrevStep
}

// PrevStep is the step before, "" for the first.
type PrevStep struct {
	ID      string
	Summary string
}

// RenderBrief renders step i's brief.
func (d Definition) RenderBrief(i int, data BriefData) (string, error) {
	t, err := template.New(d.Steps[i].ID).Option("missingkey=error").Parse(d.Steps[i].Brief)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	if err := t.Execute(&b, data); err != nil {
		return "", fmt.Errorf("step %q: brief: %w", d.Steps[i].ID, err)
	}
	return b.String(), nil
}
