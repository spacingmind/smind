package hostwatch

import (
	"context"
	"os"
	"sync"
	"time"
)

// Status values reported on Sample, DiskSample, and VolumeSample.
const (
	StatusOK      = "ok"
	StatusUnknown = "unknown"
)

// Standard workspace root roles tracked by the hostwatch sampler.
const (
	RoleWorktrees = "worktrees"
	RoleSmindHome = "smind_home"
	RoleGoCache   = "gocache"
)

// RootSpec identifies one filesystem root whose free space is sampled.
type RootSpec struct {
	Role string
	Path string
}

// DefaultRoots builds the standard workspace root list (worktrees, smind home,
// GOCACHE), omitting any root whose path is empty. When goCache is empty, the
// GOCACHE environment variable is checked without reading ~/.smind.
func DefaultRoots(worktreesRoot, smindHome, goCache string) []RootSpec {
	if goCache == "" {
		goCache = os.Getenv("GOCACHE")
	}
	candidates := []RootSpec{
		{Role: RoleWorktrees, Path: worktreesRoot},
		{Role: RoleSmindHome, Path: smindHome},
		{Role: RoleGoCache, Path: goCache},
	}
	out := make([]RootSpec, 0, len(candidates))
	for _, r := range candidates {
		if r.Path == "" {
			continue
		}
		out = append(out, r)
	}
	return out
}

// Sample is one point-in-time host telemetry reading.
// Fields that cannot be measured on the current platform stay nil (and Status
// is StatusUnknown when no telemetry is available), never an error.
type Sample struct {
	SampledAt  time.Time      `json:"sampledAt"`
	Status     string         `json:"status"`
	LogicalCPU int            `json:"logicalCpu,omitempty"`
	Load1      *float64       `json:"load1,omitempty"`
	Load15     *float64       `json:"load15,omitempty"`
	Disks      []DiskSample   `json:"disks,omitempty"`
	Volumes    []VolumeSample `json:"volumes,omitempty"`
}

// DiskSample is one block device's throughput and IOPS over the sampling interval.
type DiskSample struct {
	Device   string   `json:"device"`
	TPS      *float64 `json:"tps,omitempty"`
	MBPerSec *float64 `json:"mbPerSec,omitempty"`
	Status   string   `json:"status"`
}

// VolumeSample is free-space (and matched disk throughput where available)
// for one configured workspace root.
type VolumeSample struct {
	Role         string   `json:"role"`
	Path         string   `json:"path"`
	MountPoint   string   `json:"mountPoint,omitempty"`
	Device       string   `json:"device,omitempty"`
	FreeBytes    *uint64  `json:"freeBytes,omitempty"`
	TotalBytes   *uint64  `json:"totalBytes,omitempty"`
	FreePct      *float64 `json:"freePct,omitempty"`
	DiskTPS      *float64 `json:"diskTps,omitempty"`
	DiskMBPerSec *float64 `json:"diskMbPerSec,omitempty"`
	Status       string   `json:"status"`
}

// Source produces host telemetry samples. Implementations must be safe for
// concurrent use and return StatusUnknown fields rather than an error when
// platform telemetry is unavailable.
type Source interface {
	Sample(ctx context.Context) (Sample, error)
}

// LoadAvg holds 1-minute and 15-minute host load averages.
type LoadAvg struct {
	Load1  float64
	Load15 float64
}

// DiskCounter is a per-device I/O reading returned by a Reader.
// When HasRates is true, TPS and MBPerSec are already rates; otherwise
// Transfers and TotalMB are cumulative counters since boot and Sampler
// computes interval rates between consecutive samples.
type DiskCounter struct {
	Device    string
	Transfers float64
	TotalMB   float64
	HasRates  bool
	TPS       float64
	MBPerSec  float64
}

// VolumeStat is the raw filesystem capacity reading for one root path.
type VolumeStat struct {
	MountPoint string
	Device     string
	FreeBytes  uint64
	TotalBytes uint64
}

// Reader is the low-level platform boundary that Sampler reads from.
// Tests stub Reader directly for deterministic sampling without touching OS APIs.
type Reader interface {
	// ReadLoadAvg returns 1m and 15m load averages. Return (LoadAvg{}, false, nil)
	// when unavailable on this platform.
	ReadLoadAvg(ctx context.Context) (LoadAvg, bool, error)
	// ReadLogicalCPU returns the logical CPU count (<= 0 when unavailable).
	ReadLogicalCPU(ctx context.Context) (int, error)
	// ReadDiskCounters returns per-disk I/O counters or rates.
	// Return (nil, false, nil) when unavailable on this platform.
	ReadDiskCounters(ctx context.Context) ([]DiskCounter, bool, error)
	// ReadVolumeStat returns free/total bytes for path.
	// Return (VolumeStat{}, false, nil) when unavailable on this platform.
	ReadVolumeStat(ctx context.Context, path string) (VolumeStat, bool, error)
}

// Option configures a Sampler.
type Option func(*Sampler)

// WithClock overrides the wall clock used to timestamp samples and compute
// interval rates from cumulative disk counters.
func WithClock(now func() time.Time) Option {
	return func(s *Sampler) {
		if now != nil {
			s.now = now
		}
	}
}

type diskSnapshot struct {
	at        time.Time
	transfers float64
	totalMB   float64
}

// Sampler implements Source on top of a Reader.
type Sampler struct {
	reader Reader
	roots  []RootSpec
	now    func() time.Time

	mu        sync.Mutex
	prevDisks map[string]diskSnapshot
}

// NewSampler creates a Sampler backed by reader for the given workspace roots.
func NewSampler(reader Reader, roots []RootSpec, opts ...Option) *Sampler {
	copied := make([]RootSpec, len(roots))
	copy(copied, roots)
	s := &Sampler{
		reader:    reader,
		roots:     copied,
		now:       time.Now,
		prevDisks: make(map[string]diskSnapshot),
	}
	for _, opt := range opts {
		if opt != nil {
			opt(s)
		}
	}
	return s
}

// NewPlatformSource returns a Source using the current OS's platform reader
// (Darwin sysctl/statfs/iostat on darwin; unknown stub on other platforms).
func NewPlatformSource(roots []RootSpec, opts ...Option) Source {
	return NewSampler(newPlatformReader(), roots, opts...)
}

// Sample reads a single host telemetry snapshot from the underlying Reader.
// Platform unavailability degrades individual fields (or the whole sample) to
// StatusUnknown rather than returning an error.
func (s *Sampler) Sample(ctx context.Context) (Sample, error) {
	now := s.now().UTC()
	out := Sample{
		SampledAt: now,
		Status:    StatusUnknown,
	}
	if s.reader == nil {
		return out, nil
	}

	anyKnown := false

	if la, ok, err := s.reader.ReadLoadAvg(ctx); err == nil && ok {
		l1 := la.Load1
		l15 := la.Load15
		out.Load1 = &l1
		out.Load15 = &l15
		anyKnown = true
	}

	if cpus, err := s.reader.ReadLogicalCPU(ctx); err == nil && cpus > 0 {
		out.LogicalCPU = cpus
		anyKnown = true
	}

	diskByDev := make(map[string]DiskSample)
	if counters, ok, err := s.reader.ReadDiskCounters(ctx); err == nil && ok && len(counters) > 0 {
		disks := s.computeDiskSamples(now, counters)
		if len(disks) > 0 {
			out.Disks = disks
			for _, d := range disks {
				diskByDev[d.Device] = d
				if d.Status == StatusOK {
					anyKnown = true
				}
			}
		}
	}

	if len(s.roots) > 0 {
		vols := make([]VolumeSample, 0, len(s.roots))
		for _, root := range s.roots {
			vs := VolumeSample{
				Role:   root.Role,
				Path:   root.Path,
				Status: StatusUnknown,
			}
			if st, ok, err := s.reader.ReadVolumeStat(ctx, root.Path); err == nil && ok {
				free := st.FreeBytes
				total := st.TotalBytes
				vs.MountPoint = st.MountPoint
				vs.Device = st.Device
				vs.FreeBytes = &free
				vs.TotalBytes = &total
				if total > 0 {
					pct := (float64(free) / float64(total)) * 100.0
					vs.FreePct = &pct
				}
				vs.Status = StatusOK
				anyKnown = true

				if base := BaseDiskName(st.Device); base != "" {
					if d, matched := diskByDev[base]; matched {
						vs.DiskTPS = d.TPS
						vs.DiskMBPerSec = d.MBPerSec
					}
				}
			}
			vols = append(vols, vs)
		}
		out.Volumes = vols
	}

	if anyKnown {
		out.Status = StatusOK
	}
	return out, nil
}

func (s *Sampler) computeDiskSamples(now time.Time, counters []DiskCounter) []DiskSample {
	s.mu.Lock()
	defer s.mu.Unlock()

	out := make([]DiskSample, 0, len(counters))
	for _, c := range counters {
		if c.Device == "" {
			continue
		}
		if c.HasRates {
			tps := c.TPS
			mb := c.MBPerSec
			out = append(out, DiskSample{
				Device:   c.Device,
				TPS:      &tps,
				MBPerSec: &mb,
				Status:   StatusOK,
			})
			continue
		}

		prev, hasPrev := s.prevDisks[c.Device]
		s.prevDisks[c.Device] = diskSnapshot{
			at:        now,
			transfers: c.Transfers,
			totalMB:   c.TotalMB,
		}
		if !hasPrev {
			out = append(out, DiskSample{
				Device: c.Device,
				Status: StatusUnknown,
			})
			continue
		}
		dt := now.Sub(prev.at).Seconds()
		dXfrs := c.Transfers - prev.transfers
		dMB := c.TotalMB - prev.totalMB
		if dt <= 0 || dXfrs < 0 || dMB < 0 {
			out = append(out, DiskSample{
				Device: c.Device,
				Status: StatusUnknown,
			})
			continue
		}
		tps := dXfrs / dt
		mb := dMB / dt
		out = append(out, DiskSample{
			Device:   c.Device,
			TPS:      &tps,
			MBPerSec: &mb,
			Status:   StatusOK,
		})
	}
	return out
}
