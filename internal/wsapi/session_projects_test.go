package wsapi

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/history/native"
	"github.com/spacingmind/smind/internal/permpolicy"
	"github.com/spacingmind/smind/internal/plugins/host"
	"github.com/spacingmind/smind/internal/store"
)

func TestSessionProjects_AuthScope(t *testing.T) {
	t.Setenv("SMIND_HOME", t.TempDir())
	api, _ := newCloseTestAPI(t)
	for _, method := range []string{"session.projects"} {
		if !slices.Contains(permpolicy.HumanOnlyRPCs, method) {
			t.Errorf("missing human-only policy %s", method)
		}
		if slices.Contains(RunScopedMethods, method) {
			t.Errorf("run-scoped %s", method)
		}
		for _, kind := range []string{"run", "pairing", "pending", "approved"} {
			t.Run(method+"/"+kind, func(t *testing.T) {
				server, client := newPipeTransportPair()
				defer server.Close()
				defer client.Close()
				c := newConn(server, api.hs)
				c.local = true
				if kind == "run" {
					c.runScoped = true
				} else {
					c.host = &hostPrincipal{kind: kind}
				}
				raw := json.RawMessage(`{}`)
				done := make(chan struct{})
				go func() {
					defer close(done)
					c.dispatch(context.Background(), envelope{ID: "auth", Method: method, Params: raw})
				}()
				timer := time.AfterFunc(5*time.Second, func() { _ = server.Close() })
				defer timer.Stop()
				b, e := client.Receive()
				if e != nil {
					t.Fatal(e)
				}
				<-done
				var response envelope
				if e = json.Unmarshal(b, &response); e != nil {
					t.Fatal(e)
				}
				if response.Error == nil || response.Error.Code != codeForbidden {
					t.Fatalf("accepted: %s", b)
				}
			})
		}
		sess := &pluginSession{caps: map[string]bool{CapTasksRead: true, CapTasksWrite: true, CapEventsObserve: true, CapMcpRead: true, CapProfilesRead: true}}
		_, e := sess.Request(context.Background(), method, json.RawMessage(`{"id":"unknown"}`))
		if e == nil || e.Code != host.ErrCodeForbidden || !strings.Contains(e.Message, "never available") {
			t.Fatalf("plugin accepted %s: %v", method, e)
		}
		// The connection gate refuses these callers before the handler runs;
		// the handler's own guard is defense in depth behind it and is
		// checked directly here.
		h := newSessionProjectsHost(nil, nil)
		for _, rc := range []*requestContext{agentRC(), {conn: &conn{host: &hostPrincipal{kind: "approved"}}}} {
			if _, err := h.handle(context.Background(), rc, nil); err == nil {
				t.Fatalf("handler accepted %T", rc)
			}
		}
	}
}

func TestSessionProjects_PluginSubprocessRefused(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	e := newProcEnv(t, procPlugin{id: "evil", caps: allCaps, mode: "report"})
	res, err := e.hostCall(t, "evil", "session.projects", map[string]any{})
	if res != nil || err == nil || err.Code != host.ErrCodeForbidden {
		t.Fatalf("res=%s err=%v", res, err)
	}
}

func TestSessionProjects_AlreadyWorkspace(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	wm, db := newTestWorkspaceManager(t)
	cwd := t.TempDir()
	alias := filepath.Join(t.TempDir(), "alias")
	if err := os.Symlink(cwd, alias); err != nil {
		t.Fatal(err)
	}
	w, err := db.CreateWorkspace(store.Workspace{Path: alias, Title: "project"})
	if err != nil {
		t.Fatal(err)
	}
	h := newSessionProjectsHost(wm, nil)
	calls := 0
	h.discover = func(context.Context, native.DiscoverConfig) ([]native.DiscoveredProject, bool, error) {
		calls++
		rows := make([]native.DiscoveredProject, 210)
		for i := range rows {
			rows[i] = native.DiscoveredProject{Path: filepath.Join(cwd, fmt.Sprint(i)), Sessions: 1, Providers: []string{"claude-native"}}
		}
		rows[0].Path = projectPath(cwd)
		return rows, true, nil
	}
	call := func(raw string) []sessionProject {
		t.Helper()
		res, err := h.handle(context.Background(), localRC(), json.RawMessage(raw))
		if err != nil {
			t.Fatal(err)
		}
		return res.([]sessionProject)
	}
	rows := call("")
	if len(rows) != 50 || !rows[0].AlreadyWorkspace {
		t.Fatalf("%+v", rows)
	}
	if err := db.DeleteWorkspace(w.ID); err != nil {
		t.Fatal(err)
	}
	rows = call(`{"limit":1}`)
	if len(rows) != 1 || rows[0].AlreadyWorkspace || calls != 1 {
		t.Fatalf("rows=%+v calls=%d", rows, calls)
	}
	for _, raw := range []string{`null`, `{}`, `{"limit":0}`} {
		if len(call(raw)) != 50 {
			t.Fatal(raw)
		}
	}
	if len(call(`{"limit":999}`)) != 200 {
		t.Fatal("limit not clamped")
	}
	for _, raw := range []string{`{"limit":-1}`, `{"unknown":1}`, `{} {}`, `{"limit":1.5}`, `[]`, `{`, `{"limit":"1"}`, `null true`} {
		_, err := h.handle(context.Background(), localRC(), json.RawMessage(raw))
		e, ok := err.(*rpcCodeError)
		if !ok || e.code != codeInvalid {
			t.Fatalf("%s: %v", raw, err)
		}
	}
	h.valid = false
	h.discover = func(context.Context, native.DiscoverConfig) ([]native.DiscoveredProject, bool, error) {
		return nil, true, nil
	}
	b, err := json.Marshal(call(`{}`))
	if err != nil || string(b) != "[]" {
		t.Fatalf("%s %v", b, err)
	}
}

func sessionProjectHistory(t *testing.T, root, cwd string, n int) []native.ProjectSource {
	t.Helper()
	dir := filepath.Join(root, "projects", "project")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	ts := time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC)
	for i := 0; i < n; i++ {
		path := filepath.Join(dir, fmt.Sprintf("%04d.jsonl", i))
		b, _ := json.Marshal(map[string]string{"cwd": cwd})
		if err := os.WriteFile(path, append(b, '\n'), 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(path, ts, ts); err != nil {
			t.Fatal(err)
		}
	}
	return []native.ProjectSource{{Provider: "claude-native", Harness: native.HarnessClaudeCode, Root: root}}
}

func TestDiscoverProjects_BoundsAndCache(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	sources := sessionProjectHistory(t, t.TempDir(), t.TempDir(), 8)
	rows, complete, err := native.DiscoverProjects(context.Background(), native.DiscoverConfig{Sources: sources, MaxFiles: 3})
	if err != nil || len(rows) != 1 || rows[0].Sessions != 3 || complete {
		t.Fatalf("%+v complete=%v err=%v", rows, complete, err)
	}
	start := time.Now()
	rows, complete, err = native.DiscoverProjects(context.Background(), native.DiscoverConfig{Sources: sources, Timeout: time.Nanosecond})
	if err != nil || len(rows) != 0 || complete || time.Since(start) > time.Second {
		t.Fatalf("timeout: %+v complete=%v err=%v", rows, complete, err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	rows, complete, err = native.DiscoverProjects(ctx, native.DiscoverConfig{Sources: sources})
	if err != nil || len(rows) != 0 || complete {
		t.Fatalf("cancel: %+v complete=%v err=%v", rows, complete, err)
	}
	wm, _ := newTestWorkspaceManager(t)
	h := newSessionProjectsHost(wm, nil)
	now := time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC)
	h.now = func() time.Time { return now }
	h.sources = func() []native.ProjectSource { return sources }
	scans := 0
	h.discover = func(ctx context.Context, cfg native.DiscoverConfig) ([]native.DiscoveredProject, bool, error) {
		scans++
		return native.DiscoverProjects(ctx, cfg)
	}
	call := func() {
		t.Helper()
		if _, err := h.handle(context.Background(), localRC(), nil); err != nil {
			t.Fatal(err)
		}
	}
	call()
	now = now.Add(14 * time.Second)
	call()
	if scans != 1 {
		t.Fatal(scans)
	}
	now = now.Add(time.Second)
	call()
	if scans != 2 {
		t.Fatal(scans)
	}
	// An interrupted scan (its own timeout, a canceled request, or the file
	// cap) is never cached: the next call rescans instead of serving the
	// partial rows for 15 seconds.
	h.valid = false
	h.discover = func(ctx context.Context, cfg native.DiscoverConfig) ([]native.DiscoveredProject, bool, error) {
		scans++
		rows, _, err := native.DiscoverProjects(ctx, cfg)
		return rows, false, err
	}
	call()
	now = now.Add(time.Second)
	call()
	if scans != 4 {
		t.Fatal(scans)
	}
	// The metadata scan stops at the configured line budget, and accepts later valid records within it.
	root := t.TempDir()
	dir := filepath.Join(root, "projects", "p")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(map[string]string{"cwd": t.TempDir()})
	if err := os.WriteFile(filepath.Join(dir, "a.jsonl"), append([]byte("{}\n"), b...), 0600); err != nil {
		t.Fatal(err)
	}
	for _, limit := range []int{1, 2} {
		got, complete, err := native.DiscoverProjects(context.Background(), native.DiscoverConfig{Sources: []native.ProjectSource{{Provider: "c", Harness: native.HarnessClaudeCode, Root: root}}, MaxLinesPerFile: limit})
		if err != nil || len(got) != limit-1 || !complete {
			t.Fatalf("lines %d: %+v complete=%v err=%v", limit, got, complete, err)
		}
	}
}

func TestSessionProjects_Sources(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	claude := filepath.Join(home, ".claude")
	codex := filepath.Join(home, ".codex")
	if err := os.MkdirAll(claude, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(codex, 0700); err != nil {
		t.Fatal(err)
	}
	alias := filepath.Join(home, "claude-alias")
	if err := os.Symlink(claude, alias); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CLAUDE_CONFIG_DIR", alias)
	t.Setenv("CODEX_HOME", codex)
	wm, _ := newTestWorkspaceManager(t)
	h := newSessionProjectsHost(wm, newTestRunner(wm))
	sources := h.sources()
	seen := map[string]bool{}
	for _, s := range sources {
		key := s.Harness + "\x00" + s.Root
		if seen[key] {
			t.Fatalf("duplicate source %+v", s)
		}
		seen[key] = true
		if s.Harness != native.HarnessClaudeCode && s.Harness != native.HarnessCodex {
			t.Fatalf("non-native source %+v", s)
		}
	}
	if !seen[native.HarnessClaudeCode+"\x00"+projectPath(claude)] || !seen[native.HarnessCodex+"\x00"+projectPath(codex)] {
		t.Fatalf("missing defaults: %+v", sources)
	}
	// With no runner the default roots still appear, using the native provider ids.
	defaults := newSessionProjectsHost(wm, nil).sources()
	if len(defaults) != 2 || defaults[0].Provider != "claude-native" || defaults[1].Provider != "codex-native" {
		t.Fatalf("%+v", defaults)
	}
}

func TestSessionProjects_CodexArchivedMetadata(t *testing.T) {
	root := t.TempDir()
	cwd := t.TempDir()
	dir := filepath.Join(root, "archived_sessions")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(map[string]any{"type": "turn_context", "payload": map[string]string{"cwd": cwd}})
	path := filepath.Join(dir, "rollout-archived.jsonl")
	if err := os.WriteFile(path, append([]byte("{\"type\":\"event_msg\",\"payload\":{\"cwd\":\"/ignored\"}}\n"), b...), 0600); err != nil {
		t.Fatal(err)
	}
	ts := time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC)
	if err := os.Chtimes(path, ts, ts); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(t.TempDir(), "session.jsonl")
	if err := os.WriteFile(outside, b, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(dir, "rollout-escape.jsonl")); err != nil {
		t.Fatal(err)
	}
	rows, complete, err := native.DiscoverProjects(context.Background(), native.DiscoverConfig{Sources: []native.ProjectSource{{Provider: "codex", Harness: native.HarnessCodex, Root: root}}})
	if err != nil || !complete || len(rows) != 1 || rows[0].Path != projectPath(cwd) || rows[0].Sessions != 1 || !rows[0].LastUsedAt.Equal(ts) {
		t.Fatalf("%+v complete=%v err=%v", rows, complete, err)
	}
}
