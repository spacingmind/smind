// Package runhealth is the read-only health view of running runs (#1351): the
// verdicts behind `smind run health`, the run.health RPC and the run_health
// MCP tool. It judges facts the store already holds; it writes nothing and
// calls no provider.
package runhealth

import (
	"sync/atomic"
	"time"

	"github.com/spacingmind/smind/internal/config"
	"github.com/spacingmind/smind/internal/connectivity"
	"github.com/spacingmind/smind/internal/runs/failure"
	"github.com/spacingmind/smind/internal/store"
)

// Verdicts, as they appear in Row.Verdicts.
const (
	VerdictRateLimit = "RATE-LIMIT"
	VerdictStale     = "STALE"
	VerdictOverdue   = "OVERDUE"
)

// Thresholds are the limits behind the verdicts.
type Thresholds struct {
	Stale        time.Duration
	OverdueS     time.Duration
	OverdueM     time.Duration
	OverdueL     time.Duration
	OverdueValid time.Duration
}

// FromConfig converts orchestration.health to Thresholds.
func FromConfig(h config.HealthConfig) Thresholds {
	min := func(n int) time.Duration { return time.Duration(n) * time.Minute }
	return Thresholds{
		Stale: min(h.StaleMinutes), OverdueS: min(h.OverdueSMinutes), OverdueM: min(h.OverdueMMinutes),
		OverdueL: min(h.OverdueLMinutes), OverdueValid: min(h.OverdueValidatorMinutes),
	}
}

// Row is one running run in the report. The JSON field names are the stable,
// documented wire shape (docs/orchestration.md, "Run health"); the CLI, the
// RPC and the MCP tool all return exactly these rows.
type Row struct {
	RunID       string `json:"runId"`
	TaskID      int64  `json:"taskId"`
	Task        string `json:"task"`
	ProfileID   int64  `json:"profileId,omitempty"`
	ProfileName string `json:"profileName,omitempty"`
	// Kind is "validator" for a validator run, else the task's size class
	// (S, M, L, XL) or "" when the task is unscored.
	Kind string `json:"kind"`
	// AgeSeconds is the wall age since the run started.
	AgeSeconds int64 `json:"ageSeconds"`
	// IdleMinutes is the whole minutes since the run's last event.
	IdleMinutes int64 `json:"idleMinutes"`
	// RateLimitRetries counts the provider rate-limit retry events.
	RateLimitRetries int `json:"rateLimitRetries"`
	// OverdueAfterSeconds is the threshold that applied to this run.
	OverdueAfterSeconds int64 `json:"overdueAfterSeconds"`
	// Verdicts is empty when the run is healthy; never null.
	Verdicts []string `json:"verdicts"`
}

// Report is the run.health result.
type Report struct {
	Runs []Row `json:"runs"`
	// Connectivity is the daemon's provider-host reachability (#1387):
	// ok / degraded / down since <time> per known host. Omitted when the
	// daemon knows nothing about any host.
	Connectivity []connectivity.HostState `json:"connectivity,omitempty"`
	// Host is the machine's latest sampled state (#1459). Always present;
	// State is "unknown" when no sample exists or the platform cannot report.
	Host HostBlock `json:"host"`
}

// Host states.
const (
	HostOK      = "ok"
	HostUnknown = "unknown"
)

// FreeSpace is the free space of one watched path.
type FreeSpace struct {
	Path       string `json:"path"`
	FreeBytes  uint64 `json:"freeBytes"`
	TotalBytes uint64 `json:"totalBytes"`
}

// HostSample is the current host sample.
type HostSample struct {
	TakenAt    time.Time   `json:"takenAt"`
	Load1      float64     `json:"load1"`
	Load15     float64     `json:"load15"`
	LogicalCPU int         `json:"logicalCpu"`
	DiskTPS    float64     `json:"diskTps"`
	FreeSpace  []FreeSpace `json:"freeSpace"`
}

// HostBlock is the host section of the report. Sample is nil when State is
// "unknown"; unknown is a normal answer, never an error.
type HostBlock struct {
	State  string      `json:"state"`
	Sample *HostSample `json:"sample,omitempty"`
}

// Overdue returns the OVERDUE threshold for a run of the given facts: the
// validator limit for a validator run, else the task's size class (unscored
// uses M, XL uses L).
func (t Thresholds) Overdue(validator bool, size *int64) time.Duration {
	if validator {
		return t.OverdueValid
	}
	switch store.SizeClassOf(size) {
	case "S":
		return t.OverdueS
	case "L", "XL":
		return t.OverdueL
	}
	return t.OverdueM
}

// Build judges the facts at now. names maps a profile id to its name (a
// missing id leaves the name empty). Rows keep the order of facts.
func Build(facts []store.RunHealthRow, names map[int64]string, now time.Time, t Thresholds) []Row {
	out := make([]Row, 0, len(facts))
	for _, f := range facts {
		age := now.Sub(f.StartedAt)
		if age < 0 {
			age = 0
		}
		idle := now.Sub(f.LastEventAt)
		if idle < 0 {
			idle = 0
		}
		retries := 0
		for _, data := range f.RetryCandidates {
			if _, ok := failure.ParseRetryMeta([]byte(data)); ok {
				retries++
			}
		}
		limit := t.Overdue(f.Validator, f.TaskSize)
		verdicts := []string{}
		if retries > 0 {
			verdicts = append(verdicts, VerdictRateLimit)
		}
		if t.Stale > 0 && idle >= t.Stale {
			verdicts = append(verdicts, VerdictStale)
		}
		if limit > 0 && age > limit {
			verdicts = append(verdicts, VerdictOverdue)
		}
		kind := store.SizeClassOf(f.TaskSize)
		if f.Validator {
			kind = "validator"
		}
		out = append(out, Row{
			RunID: f.RunID, TaskID: f.TaskID, Task: f.TaskTitle,
			ProfileID: f.ProfileID, ProfileName: names[f.ProfileID], Kind: kind,
			AgeSeconds: int64(age / time.Second), IdleMinutes: int64(idle / time.Minute),
			RateLimitRetries: retries, OverdueAfterSeconds: int64(limit / time.Second), Verdicts: verdicts,
		})
	}
	return out
}

// Limits holds the live thresholds: the daemon seeds it from config at start
// and config.reload replaces them, so a change applies without a restart.
type Limits struct{ p atomic.Pointer[Thresholds] }

// NewLimits returns Limits holding t.
func NewLimits(t Thresholds) *Limits {
	l := &Limits{}
	l.p.Store(&t)
	return l
}

// Get returns the current thresholds.
func (l *Limits) Get() Thresholds { return *l.p.Load() }

// Set replaces the thresholds.
func (l *Limits) Set(t Thresholds) { l.p.Store(&t) }
