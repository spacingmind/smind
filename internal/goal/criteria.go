package goal

import (
	"math"
	"regexp"
	"strconv"
	"strings"
)

// Criteria (#1576). A goal's criteria say how the daemon measures it. For now
// the runnable form is a script the Human keeps in the workspace checkout:
//
//	script:<name>   runs <workspace root>/.smind/criteria/<name>
//
// The script is read from the Human-owned checkout, never from a task
// worktree, so the agents working toward the goal cannot change how it is
// measured: a change to the script lands only when its PR merges. Metric
// criteria from a granted connection ("metric:...") come in a later phase;
// any other text is a note for the Human and is not run.

// CriteriaDir is where criteria scripts live, relative to the workspace root.
const CriteriaDir = ".smind/criteria"

// CriteriaKind is what a goal's criteria text names.
type CriteriaKind string

const (
	CriteriaNone   CriteriaKind = ""       // no criteria
	CriteriaScript CriteriaKind = "script" // a script under CriteriaDir
	CriteriaMetric CriteriaKind = "metric" // a connection metric (not run yet)
	CriteriaText   CriteriaKind = "text"   // free text, not run
)

// Criterion is a parsed criteria text.
type Criterion struct {
	Kind CriteriaKind
	// Name is the script's file name (CriteriaScript only).
	Name string
}

// Path is the script's path relative to the workspace root, with forward
// slashes; "" for a criterion that is not a script.
func (c Criterion) Path() string {
	if c.Kind != CriteriaScript {
		return ""
	}
	return CriteriaDir + "/" + c.Name
}

// criteriaScriptName is a plain file name: no directory, no "..", no leading
// dot or dash.
var criteriaScriptName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,99}$`)

// ParseCriteria reads a goal's criteria text. A script name that is not a
// plain file name is refused, so a criterion can never reach outside
// CriteriaDir.
func ParseCriteria(s string) (Criterion, error) {
	s = strings.TrimSpace(s)
	switch {
	case s == "":
		return Criterion{Kind: CriteriaNone}, nil
	case strings.HasPrefix(s, "script:"):
		name := strings.TrimSpace(strings.TrimPrefix(s, "script:"))
		if !criteriaScriptName.MatchString(name) || strings.Contains(name, "..") {
			return Criterion{}, invalid("criteria script %q must be a file name in %s (letters, digits, dot, dash, underscore)", name, CriteriaDir)
		}
		return Criterion{Kind: CriteriaScript, Name: name}, nil
	case strings.HasPrefix(s, "metric:"):
		return Criterion{Kind: CriteriaMetric}, nil
	}
	return Criterion{Kind: CriteriaText}, nil
}

// Criteria result states.
const (
	CriteriaPass         = "pass"
	CriteriaFail         = "fail"
	CriteriaInconclusive = "inconclusive"
)

// ClassifyCriteria maps a script run to a state: exit 0 passes, exit 2 or a
// timeout is inconclusive (the verify.sh convention), any other exit fails.
func ClassifyCriteria(exitCode int, timedOut bool) string {
	switch {
	case timedOut:
		return CriteriaInconclusive
	case exitCode == 0:
		return CriteriaPass
	case exitCode == 2:
		return CriteriaInconclusive
	}
	return CriteriaFail
}

// CriteriaValue is the measured value a script printed: its last non-empty
// output line, when that line is a number ("42", "0.93"). Nil otherwise.
func CriteriaValue(output string) *float64 {
	lines := strings.Split(strings.TrimSpace(output), "\n")
	last := strings.TrimSpace(lines[len(lines)-1])
	if last == "" {
		return nil
	}
	v, err := strconv.ParseFloat(last, 64)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
		return nil
	}
	return &v
}
