package wsapi

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/plugins/host"
	"github.com/spacingmind/smind/internal/toolcache"
)

// cacheHarness is a minimal API with a fake Go build cache and module cache
// attached through AttachCache.
type cacheHarness struct {
	api   *API
	build string
	mod   string
}

func newCacheHarness(t *testing.T) *cacheHarness {
	t.Helper()
	wm, db := newTestWorkspaceManager(t)
	api, err := New(wm, newTestAccountsRegistry(t), newTestRunner(wm), db, "tok")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(api.Close)
	root := t.TempDir()
	h := &cacheHarness{api: api, build: filepath.Join(root, "go-build"), mod: filepath.Join(root, "mod")}
	if err := os.MkdirAll(h.build, 0o755); err != nil {
		t.Fatal(err)
	}
	readme := "This directory holds cached build artifacts from the Go build system.\n"
	if err := os.WriteFile(filepath.Join(h.build, "README"), []byte(readme), 0o644); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-48 * time.Hour)
	for i, name := range []string{"0a", "0b"} {
		p := filepath.Join(h.build, name, "entry-a")
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, make([]byte, 100), 0o644); err != nil {
			t.Fatal(err)
		}
		mt := old.Add(time.Duration(i) * time.Hour)
		if err := os.Chtimes(p, mt, mt); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(filepath.Join(h.mod, "cache"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(h.mod, "cache", "m.zip"), make([]byte, 40), 0o644); err != nil {
		t.Fatal(err)
	}
	api.AttachCache(func() []toolcache.Root {
		return []toolcache.Root{
			{Name: toolcache.GoBuild, Path: h.build, Trimmable: true},
			{Name: toolcache.GoMod, Path: h.mod},
		}
	})
	return h
}

func (h *cacheHarness) call(t *testing.T, method string, rc *requestContext, params any) (any, error) {
	t.Helper()
	raw, _ := json.Marshal(params)
	return h.api.hs[method](context.Background(), rc, raw)
}

// TestCacheRPC_RefusedForRunScoped: an agent caller is refused on both
// methods and nothing is removed (#1452 AC3).
func TestCacheRPC_RefusedForRunScoped(t *testing.T) {
	h := newCacheHarness(t)
	agent := &requestContext{runScoped: true}
	for _, m := range []string{"cache.usage", "cache.trim"} {
		_, err := h.call(t, m, agent, map[string]any{"apply": true, "budgetBytes": 0})
		if err == nil || codedError(err).Code != codeForbidden {
			t.Errorf("%s: err = %v, want forbidden", m, err)
		}
	}
	if _, err := os.Stat(filepath.Join(h.build, "0a", "entry-a")); err != nil {
		t.Fatalf("a refused trim removed an entry: %v", err)
	}
	for _, m := range RunScopedMethods {
		if strings.HasPrefix(m, "cache.") {
			t.Fatalf("%s is on the run-scoped allowlist", m)
		}
	}
}

// TestCacheRPC_RefusedForPlugin: plugin sessions are denied by the never-list.
func TestCacheRPC_RefusedForPlugin(t *testing.T) {
	h := newCacheHarness(t)
	reg := newPluginRegistry()
	reg.bind(h.api.hs, h.api.bus)
	sess := reg.Open(host.Plugin{ID: "spy", Capabilities: []string{CapTasksRead, CapEventsObserve, CapMcpRead, CapProfilesRead, "tasks.write"}}, func(string, any) error { return nil })
	defer sess.Close()
	for _, m := range []string{"cache.usage", "cache.trim"} {
		res, rerr := sess.Request(context.Background(), m, json.RawMessage(`{}`))
		if rerr == nil || res != nil {
			t.Errorf("%s answered a plugin session: %v", m, res)
			continue
		}
		if rerr.Code != host.ErrCodeForbidden || !strings.Contains(rerr.Message, "never available to plugins") {
			t.Errorf("%s: code %d %q, want the never-list refusal", m, rerr.Code, rerr.Message)
		}
	}
}

// TestCacheRPC_UsageAndTrim: usage sizes both roots without paths by
// default; trim is a dry run unless apply, evicts the oldest entry first and
// never touches the module cache.
func TestCacheRPC_UsageAndTrim(t *testing.T) {
	h := newCacheHarness(t)
	res, err := h.call(t, "cache.usage", &requestContext{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	u := res.(cacheUsageResult)
	if len(u.Roots) != 2 || u.Warn || u.Budget != toolcache.DefaultBudget || u.WarnBytes != toolcache.WarnBytes {
		t.Fatalf("usage = %+v", u)
	}
	if u.Roots[0].Total.Bytes != 100*2+int64(len("This directory holds cached build artifacts from the Go build system.\n")) || u.Roots[1].Total.Bytes != 40 {
		t.Fatalf("usage sizes = %+v", u.Roots)
	}
	for _, r := range u.Roots {
		if r.Path != "" {
			t.Fatalf("usage leaked a path without paths: %+v", r)
		}
	}
	res, err = h.call(t, "cache.usage", &requestContext{}, map[string]any{"paths": true})
	if err != nil || res.(cacheUsageResult).Roots[0].Path != h.build {
		t.Fatalf("usage with paths = %+v, %v", res, err)
	}

	res, err = h.call(t, "cache.trim", &requestContext{}, map[string]any{"budgetBytes": 150})
	if err != nil {
		t.Fatal(err)
	}
	if plan := res.(toolcache.TrimResult); plan.Applied || plan.Evict.Files != 1 {
		t.Fatalf("dry run = %+v", plan)
	}
	if _, err := os.Stat(filepath.Join(h.build, "0a", "entry-a")); err != nil {
		t.Fatalf("dry run removed an entry: %v", err)
	}
	res, err = h.call(t, "cache.trim", &requestContext{}, map[string]any{"budgetBytes": 150, "apply": true})
	if err != nil {
		t.Fatal(err)
	}
	if done := res.(toolcache.TrimResult); !done.Applied || done.After.Bytes != 100 {
		t.Fatalf("trim = %+v", done)
	}
	if _, err := os.Stat(filepath.Join(h.build, "0a", "entry-a")); !os.IsNotExist(err) {
		t.Fatalf("oldest entry kept: %v", err)
	}
	if _, err := os.Stat(filepath.Join(h.mod, "cache", "m.zip")); err != nil {
		t.Fatalf("module cache touched: %v", err)
	}
	if _, err := h.call(t, "cache.trim", &requestContext{}, map[string]any{"budgetBytes": -1}); err == nil || codedError(err).Code != codeInvalid {
		t.Fatalf("negative budget: err = %v, want invalid", err)
	}
}
