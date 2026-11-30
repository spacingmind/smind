package wsapi

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/spacingmind/smind/internal/history/native"
	"github.com/spacingmind/smind/internal/realpath"
	"github.com/spacingmind/smind/internal/taskrunner"
	"github.com/spacingmind/smind/internal/workspace"
)

type sessionProject struct {
	Path             string    `json:"path"`
	LastUsedAt       time.Time `json:"lastUsedAt"`
	Sessions         int       `json:"sessions"`
	Providers        []string  `json:"providers"`
	Exists           bool      `json:"exists"`
	AlreadyWorkspace bool      `json:"alreadyWorkspace"`
}

// sessionProjectsHost caches only discovery metadata. Workspace membership is live.
type sessionProjectsHost struct {
	wm       *workspace.Manager
	sources  func() []native.ProjectSource
	now      func() time.Time
	discover func(context.Context, native.DiscoverConfig) ([]native.DiscoveredProject, bool, error)
	mu       sync.Mutex
	cached   []native.DiscoveredProject
	cachedAt time.Time
	valid    bool
}

func newSessionProjectsHost(wm *workspace.Manager, runner *taskrunner.Runner) *sessionProjectsHost {
	return &sessionProjectsHost{wm: wm, now: time.Now, discover: native.DiscoverProjects, sources: func() []native.ProjectSource {
		var sources []native.ProjectSource
		seen := map[string]bool{}
		add := func(provider, harness, root string) {
			if root == "" {
				return
			}
			root = projectPath(root)
			key := harness + "\x00" + root
			if seen[key] {
				return
			}
			seen[key] = true
			sources = append(sources, native.ProjectSource{Provider: provider, Harness: harness, Root: root})
		}
		if runner != nil {
			for _, spec := range runner.Providers().List() {
				harness := string(spec.Harness())
				if harness != native.HarnessClaudeCode && harness != native.HarnessCodex {
					continue
				}
				for _, root := range runner.SessionRoots(spec.ID, harness) {
					add(spec.ID, harness, root)
				}
			}
		}
		if home, err := os.UserHomeDir(); err == nil {
			add("claude-native", native.HarnessClaudeCode, filepath.Join(home, ".claude"))
			add("codex-native", native.HarnessCodex, filepath.Join(home, ".codex"))
		}
		return sources
	}}
}

func projectPath(path string) string {
	if resolved, err := realpath.Resolve(path); err == nil {
		return resolved
	}
	return filepath.Clean(path)
}

func (h *sessionProjectsHost) handle(ctx context.Context, rc *requestContext, raw json.RawMessage) (any, error) {
	if rc != nil && (rc.runScoped || (rc.conn != nil && rc.conn.host != nil)) {
		return nil, forbidden("session.projects is human-only")
	}
	var p struct {
		Limit int `json:"limit"`
	}
	invalid := func() (any, error) {
		return nil, &rpcCodeError{code: codeInvalid, msg: "invalid session.projects params"}
	}
	if len(bytes.TrimSpace(raw)) != 0 {
		dec := json.NewDecoder(bytes.NewReader(raw))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&p); err != nil {
			return invalid()
		}
		if err := dec.Decode(new(any)); err != io.EOF {
			return invalid()
		}
	}
	if p.Limit < 0 {
		return invalid()
	}
	if p.Limit == 0 {
		p.Limit = 50
	}
	if p.Limit > 200 {
		p.Limit = 200
	}
	rows, err := h.projects(ctx)
	if err != nil {
		return nil, err
	}
	workspaces, err := h.wm.ListWorkspaces()
	if err != nil {
		return nil, err
	}
	registered := map[string]bool{}
	for _, w := range workspaces {
		registered[projectPath(w.Path)] = true
	}
	out := make([]sessionProject, 0, min(p.Limit, len(rows)))
	for _, r := range rows {
		if len(out) >= p.Limit {
			break
		}
		out = append(out, sessionProject{Path: r.Path, LastUsedAt: r.LastUsedAt, Sessions: r.Sessions, Providers: r.Providers, Exists: r.Exists, AlreadyWorkspace: registered[projectPath(r.Path)]})
	}
	return out, nil
}

func (h *sessionProjectsHost) projects(ctx context.Context) ([]native.DiscoveredProject, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	now := h.now()
	if h.valid && now.Sub(h.cachedAt) >= 0 && now.Sub(h.cachedAt) < 15*time.Second {
		return h.cached, nil
	}
	rows, complete, err := h.discover(ctx, native.DiscoverConfig{Sources: h.sources(), Now: h.now})
	if err != nil {
		return nil, err
	}
	// Only a scan that ran to its end is cached: one stopped by its own
	// timeout or file cap (or a canceled request) must not speak for the
	// next 15 seconds.
	if complete {
		h.cached = rows
		h.cachedAt = h.now()
		h.valid = true
	}
	return rows, nil
}
