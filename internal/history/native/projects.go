package native

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/spacingmind/smind/internal/realpath"
)

// ProjectSource identifies a native history root; discovery never launches a harness.
type ProjectSource struct{ Provider, Harness, Root string }

type DiscoverConfig struct {
	Sources         []ProjectSource
	MaxFiles        int
	Timeout         time.Duration
	MaxLinesPerFile int
	Now             func() time.Time
}

// DiscoveredProject contains only directory metadata, never conversation content.
type DiscoveredProject struct {
	Path       string
	LastUsedAt time.Time
	Sessions   int
	Providers  []string
	Exists     bool
}

// DiscoverProjects reads bounded native session metadata and returns ranked
// directories. Missing, unreadable and unsafe histories are skipped. A scan
// stopped early (its own timeout, its file cap, or a canceled context)
// returns the partial results with complete=false, so a caller can refuse to
// cache them.
func DiscoverProjects(ctx context.Context, cfg DiscoverConfig) ([]DiscoveredProject, bool, error) {
	if cfg.MaxFiles <= 0 {
		cfg.MaxFiles = 2000
	}
	if cfg.Timeout <= 0 {
		cfg.Timeout = 3 * time.Second
	}
	if cfg.MaxLinesPerFile <= 0 {
		cfg.MaxLinesPerFile = 64
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	ctx, cancel := context.WithTimeout(ctx, cfg.Timeout)
	defer cancel()
	now := cfg.Now()
	projects := map[string]*DiscoveredProject{}
	files := 0
	stopped := func() bool { return ctx.Err() != nil || files >= cfg.MaxFiles }
	for _, src := range cfg.Sources {
		if stopped() {
			break
		}
		var patterns [][]string
		switch src.Harness {
		case HarnessClaudeCode:
			patterns = [][]string{{"projects", "*", "*.jsonl"}}
		case HarnessCodex:
			patterns = [][]string{{"sessions", "*", "*", "*", "rollout-*.jsonl"}, {"archived_sessions", "rollout-*.jsonl"}}
		default:
			continue
		}
		root, err := realpath.Resolve(src.Root)
		if err != nil || !filepath.IsAbs(root) {
			continue
		}
		for _, pattern := range patterns {
			// Enumerate in small batches rather than materializing an unbounded glob.
			var walk func(string, []string)
			walk = func(dir string, parts []string) {
				if stopped() {
					return
				}
				if len(parts) == 0 {
					files++
					under := ""
					if src.Harness == HarnessClaudeCode {
						under = "projects"
					}
					real, err := resolveInside(dir, []string{root}, under, math.MaxInt64)
					if err != nil {
						return
					}
					if src.Harness == HarnessCodex && !(within(filepath.Join(root, "sessions"), real) || within(filepath.Join(root, "archived_sessions"), real)) {
						return
					}
					f, err := openRegular(real, math.MaxInt64)
					if err != nil {
						return
					}
					defer f.Close()
					st, err := f.Stat()
					if err != nil {
						return
					}
					cwd := projectCwd(ctx, f, src.Harness, cfg.MaxLinesPerFile)
					path, exists := normalizeProjectCwd(cwd)
					if path == "" {
						return
					}
					p := projects[path]
					if p == nil {
						p = &DiscoveredProject{Path: path, Exists: exists}
						projects[path] = p
					}
					p.Sessions++
					if ts := st.ModTime().UTC(); ts.After(p.LastUsedAt) {
						p.LastUsedAt = ts
					}
					for _, provider := range p.Providers {
						if provider == src.Provider {
							return
						}
					}
					p.Providers = append(p.Providers, src.Provider)
					return
				}
				if !strings.Contains(parts[0], "*") {
					next := filepath.Join(dir, parts[0])
					if resolved, err := realpath.Resolve(next); err != nil || !within(root, resolved) {
						return
					}
					walk(next, parts[1:])
					return
				}
				d, err := os.Open(dir)
				if err != nil {
					return
				}
				defer d.Close()
				for !stopped() {
					entries, err := d.ReadDir(64)
					for _, entry := range entries {
						if stopped() {
							return
						}
						if len(parts) > 1 && !entry.IsDir() {
							continue
						}
						if ok, _ := filepath.Match(parts[0], entry.Name()); ok {
							walk(filepath.Join(dir, entry.Name()), parts[1:])
						}
					}
					if err != nil {
						return
					}
				}
			}
			walk(root, pattern)
		}
	}
	out := make([]DiscoveredProject, 0, len(projects))
	for _, p := range projects {
		sort.Strings(p.Providers)
		out = append(out, *p)
	}
	// The scan stopped early whenever its own deadline or file cap tripped (a
	// canceled caller reaches the same state through the derived context).
	complete := ctx.Err() == nil && files < cfg.MaxFiles
	score := func(p DiscoveredProject) float64 {
		age := math.Max(0, now.Sub(p.LastUsedAt).Hours()/24)
		return (1 / (1 + age/7)) * (1 + math.Log2(float64(p.Sessions)))
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.Exists != b.Exists {
			return a.Exists
		}
		if sa, sb := score(a), score(b); sa != sb {
			return sa > sb
		}
		if !a.LastUsedAt.Equal(b.LastUsedAt) {
			return a.LastUsedAt.After(b.LastUsedAt)
		}
		if a.Sessions != b.Sessions {
			return a.Sessions > b.Sessions
		}
		return a.Path < b.Path
	})
	return out, complete, nil
}

var errProjectMetadataDone = errors.New("project metadata complete")

func projectCwd(ctx context.Context, f *os.File, harness string, maxLines int) string {
	var cwd string
	lines := 0
	_ = scanLines(ctx, io.LimitReader(f, 1<<20), func(line []byte) error {
		if ctx.Err() != nil || lines >= maxLines {
			return errProjectMetadataDone
		}
		lines++
		var candidate string
		if harness == HarnessClaudeCode {
			var rec struct {
				Cwd string `json:"cwd"`
			}
			if json.Unmarshal(line, &rec) == nil {
				candidate = rec.Cwd
			}
		} else {
			var rec struct {
				Type    string `json:"type"`
				Payload struct {
					Cwd string `json:"cwd"`
				} `json:"payload"`
			}
			if json.Unmarshal(line, &rec) == nil && (rec.Type == "session_meta" || rec.Type == "turn_context") {
				candidate = rec.Payload.Cwd
			}
		}
		if validProjectCwd(candidate) {
			cwd = candidate
			return errProjectMetadataDone
		}
		if lines >= maxLines {
			return errProjectMetadataDone
		}
		return nil
	})
	return cwd
}

func validProjectCwd(cwd string) bool {
	return cwd != "" && filepath.IsAbs(cwd) && !strings.ContainsFunc(cwd, unicode.IsControl)
}

func normalizeProjectCwd(cwd string) (string, bool) {
	if !validProjectCwd(cwd) {
		return "", false
	}
	clean := filepath.Clean(cwd)
	if st, err := os.Stat(clean); err == nil && st.IsDir() {
		if real, err := realpath.Resolve(clean); err == nil {
			return real, true
		}
	}
	return clean, false
}
