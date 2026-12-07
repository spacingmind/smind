package eval

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"time"
)

// Case statuses.
const (
	StatusPass = "pass"
	StatusFail = "fail"
)

// Result is one eval run: the unit that is stored, compared and exported.
type Result struct {
	ID         string       `json:"id"`
	Set        string       `json:"set"`
	Target     Target       `json:"target"`
	StartedAt  time.Time    `json:"startedAt"`
	DurationMs int64        `json:"durationMs"`
	Passed     int          `json:"passed"`
	Failed     int          `json:"failed"`
	CostUSD    float64      `json:"costUsd"`
	Cases      []CaseResult `json:"cases"`
}

// CaseResult records one case. RunID/RunLink point a failing case at the run
// to diagnose.
type CaseResult struct {
	ID            string        `json:"id"`
	Status        string        `json:"status"`
	FailureKind   string        `json:"failureKind,omitempty"`
	FailureDetail string        `json:"failureDetail,omitempty"`
	DurationMs    int64         `json:"durationMs"`
	CostUSD       float64       `json:"costUsd"`
	RunID         string        `json:"runId,omitempty"`
	TaskID        int64         `json:"taskId,omitempty"`
	RunLink       string        `json:"runLink,omitempty"`
	Worktree      string        `json:"worktree,omitempty"`
	Checks        []CheckResult `json:"checks,omitempty"`
}

// CheckResult is one check's outcome.
type CheckResult struct {
	Name     string `json:"name"`
	Pass     bool   `json:"pass"`
	ExitCode int    `json:"exitCode"`
	Output   string `json:"output,omitempty"`
}

func (r *Result) finish(end time.Time) {
	r.DurationMs = end.Sub(r.StartedAt).Milliseconds()
	for _, c := range r.Cases {
		r.CostUSD += c.CostUSD
		if c.Status == StatusPass {
			r.Passed++
		} else {
			r.Failed++
		}
	}
}

// JSON is the export form of a result.
func (r Result) JSON() ([]byte, error) { return json.MarshalIndent(r, "", "  ") }

// Store keeps results as one JSON file per run: <Dir>/<set>/<runId>.json.
type Store struct{ Dir string }

// Save writes r. The set name and run id are already restricted to a safe
// character set by Validate/newRunID, but they are re-checked here.
func (s Store) Save(r Result) error {
	if !idRe.MatchString(r.Set) || !idRe.MatchString(r.ID) {
		return fmt.Errorf("unsafe result key %q/%q", r.Set, r.ID)
	}
	b, err := r.JSON()
	if err != nil {
		return err
	}
	dir := filepath.Join(s.Dir, r.Set)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, r.ID+".json"), b, 0o600)
}

// Load reads one stored run.
func (s Store) Load(set, id string) (Result, error) {
	if !idRe.MatchString(set) || !idRe.MatchString(id) {
		return Result{}, fmt.Errorf("unsafe result key %q/%q", set, id)
	}
	b, err := os.ReadFile(filepath.Join(s.Dir, set, id+".json"))
	if err != nil {
		return Result{}, err
	}
	var r Result
	if err := json.Unmarshal(b, &r); err != nil {
		return Result{}, fmt.Errorf("decode %s/%s: %w", set, id, err)
	}
	return r, nil
}

// List returns the run ids of a set, oldest first (ids sort by time).
func (s Store) List(set string) ([]string, error) {
	if !idRe.MatchString(set) {
		return nil, fmt.Errorf("unsafe set name %q", set)
	}
	ents, err := os.ReadDir(filepath.Join(s.Dir, set))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var ids []string
	for _, e := range ents {
		if n := e.Name(); filepath.Ext(n) == ".json" {
			ids = append(ids, n[:len(n)-len(".json")])
		}
	}
	sort.Strings(ids)
	return ids, nil
}
