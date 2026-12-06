package quota

import (
	"context"
	"encoding/json"
	"os/exec"
	"time"
)

// agyGroup is one group of models in `agy usage --json`.
type agyGroup struct {
	Name    string      `json:"name"`
	Buckets []agyBucket `json:"buckets"`
}

type agyBucket struct {
	ID                string  `json:"id"`
	Name              string  `json:"name"`
	Window            string  `json:"window"`
	RemainingFraction float64 `json:"remaining_fraction"`
	ResetTime         string  `json:"reset_time"`
	Disabled          bool    `json:"disabled"`
}

// ParseAgyUsage parses the JSON output of `agy usage --json` into a Report.
// ok is false when the body is not a usable response.
func ParseAgyUsage(body []byte, now time.Time) (Report, bool) {
	var top struct {
		Command struct {
			Data struct {
				Groups []agyGroup `json:"groups"`
			} `json:"data"`
		} `json:"command"`
	}
	// Accept either the wrapped form or a bare {groups:[...]} form.
	if err := json.Unmarshal(body, &top); err != nil {
		return Report{}, false
	}
	groups := top.Command.Data.Groups
	if len(groups) == 0 {
		var bare struct {
			Groups []agyGroup `json:"groups"`
		}
		if err := json.Unmarshal(body, &bare); err == nil {
			groups = bare.Groups
		}
	}
	if len(groups) == 0 {
		return Report{}, false
	}

	rep := Report{Status: StatusAvailable, FetchedAt: now.UTC()}
	for _, g := range groups {
		for _, b := range g.Buckets {
			if b.Disabled {
				continue
			}
			used := (1 - b.RemainingFraction) * 100
			if used < 0 {
				used = 0
			}
			if used > 100 {
				used = 100
			}
			u := used
			var resets *time.Time
			if b.ResetTime != "" {
				if t, err := time.Parse(time.RFC3339, b.ResetTime); err == nil {
					rt := t.UTC()
					resets = &rt
				}
			}
			id := b.ID
			if id == "" {
				id = b.Window
			}
			label := b.Name
			if label == "" {
				label = g.Name
			}
			w := newWindow(id, label, "", false, &u, resets)
			rep.Windows = append(rep.Windows, w)
		}
	}
	if len(rep.Windows) == 0 {
		return Report{}, false
	}
	return rep, true
}

// AgyUsageProbe runs `agy usage --json` and parses the result.
type AgyUsageProbe struct {
	Command string // defaults to "agy"
	Now     func() time.Time
}

func (p *AgyUsageProbe) Run(ctx context.Context) ([]byte, error) {
	cmd := "agy"
	if p != nil && p.Command != "" {
		cmd = p.Command
	}
	c := exec.CommandContext(ctx, cmd, "usage", "--json")
	return c.Output()
}

// FetchAgy runs the agy usage probe and parses its output.
func FetchAgy(ctx context.Context, run func(context.Context) ([]byte, error)) (Report, error) {
	now := time.Now()
	if run == nil {
		probe := &AgyUsageProbe{}
		run = probe.Run
	}
	out, err := run(ctx)
	if err != nil {
		return errorReport("error", now), NewFetchError(err.Error())
	}
	rep, ok := ParseAgyUsage(out, now)
	if !ok {
		return ErrorReport("error", now), NewFetchError("agy usage returned no windows")
	}
	rep.FetchedAt = now.UTC()
	return rep, nil
}

// agyInstanceFetcher implements InstanceFetcher for agy.
type agyInstanceFetcher struct {
	run func(context.Context) ([]byte, error)
	now func() time.Time
}

func NewAgyInstanceFetcher(run func(context.Context) ([]byte, error)) InstanceFetcher {
	if run == nil {
		probe := &AgyUsageProbe{}
		run = probe.Run
	}
	return &agyInstanceFetcher{run: run, now: time.Now}
}

func (f *agyInstanceFetcher) Fetch(ctx context.Context, instanceID string) (Report, error) {
	now := f.now()
	if f.run == nil {
		probe := &AgyUsageProbe{}
		f.run = probe.Run
	}
	out, err := f.run(ctx)
	if err != nil {
		return errorReport("error", now), NewFetchError(err.Error())
	}
	rep, ok := ParseAgyUsage(out, now)
	if !ok {
		return ErrorReport("error", now), NewFetchError("agy usage returned no windows")
	}
	rep.FetchedAt = now.UTC()
	return rep, nil
}
