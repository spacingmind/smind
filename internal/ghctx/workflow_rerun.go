package ghctx

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/spacingmind/smind/internal/forge"
)

type ghRunJobsJSON struct {
	Jobs []struct {
		DatabaseID int64  `json:"databaseId"`
		Name       string `json:"name"`
		Status     string `json:"status"`
		Conclusion string `json:"conclusion"`
		Steps      []struct {
			Number     int    `json:"number"`
			Name       string `json:"name"`
			Status     string `json:"status"`
			Conclusion string `json:"conclusion"`
		} `json:"steps"`
	} `json:"jobs"`
}

// RunJobs runs `gh run view <runID> --json jobs` and returns the jobs and
// steps of the workflow run (#1421). Only the integer runID reaches argv.
func (c *Client) RunJobs(ctx context.Context, dir string, runID int64) ([]forge.WorkflowJob, error) {
	if runID <= 0 {
		return nil, fmt.Errorf("invalid arguments")
	}
	ctx, cancel := context.WithTimeout(ctx, prTimeout)
	defer cancel()
	out, err := c.run(ctx, dir, "run", "view", strconv.FormatInt(runID, 10), "--json", "jobs")
	if err != nil {
		return nil, c.mapRunError(ctx, err)
	}
	var parsed ghRunJobsJSON
	if err := json.Unmarshal([]byte(out), &parsed); err != nil {
		return nil, forge.NewError(forge.CodeError, "parse gh run view jobs output: "+err.Error())
	}
	jobs := make([]forge.WorkflowJob, 0, len(parsed.Jobs))
	for _, j := range parsed.Jobs {
		steps := make([]forge.WorkflowStep, 0, len(j.Steps))
		for _, s := range j.Steps {
			steps = append(steps, forge.WorkflowStep{
				Number:     s.Number,
				Name:       clipField(s.Name, 256),
				Status:     strings.ToLower(strings.TrimSpace(s.Status)),
				Conclusion: strings.ToLower(strings.TrimSpace(s.Conclusion)),
			})
		}
		jobs = append(jobs, forge.WorkflowJob{
			ID:         j.DatabaseID,
			Name:       clipField(j.Name, 256),
			Status:     strings.ToLower(strings.TrimSpace(j.Status)),
			Conclusion: strings.ToLower(strings.TrimSpace(j.Conclusion)),
			Steps:      steps,
		})
	}
	return jobs, nil
}

// RerunFailed runs `gh run rerun <runID> --failed` (#1421). Only the integer
// runID reaches argv.
func (c *Client) RerunFailed(ctx context.Context, dir string, runID int64) error {
	if runID <= 0 {
		return fmt.Errorf("invalid arguments")
	}
	ctx, cancel := context.WithTimeout(ctx, prTimeout)
	defer cancel()
	_, err := c.run(ctx, dir, "run", "rerun", strconv.FormatInt(runID, 10), "--failed")
	if err != nil {
		return c.mapRunError(ctx, err)
	}
	return nil
}
