package wsapi

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/store"
)

// builder_gate_test.go -- the builder gate (#1431): a delivered handoff's
// candidate is judged by the workspace verify command before it is stored.

type gateEnvT struct {
	*identEnv
	head  string
	calls atomic.Int32
	rc    *requestContext
}

// newGateEnv wires an identEnv whose handoff.submit uses a builderGate with
// a fake runner returning res, and (when cfg != "") a gate.json in the
// workspace root.
func newGateEnv(t *testing.T, cfg string, res gateRunResult) *gateEnvT {
	t.Helper()
	e := &gateEnvT{identEnv: newIdentEnv(t, "hang")}
	wt := *e.seatTask.WorktreePath
	waitForFile(t, filepath.Join(wt, "session-init-method"))
	gitIn(t, wt, "add", "-f", "scenario")
	gitIn(t, wt, "commit", "-qm", "scenario")
	e.head = gitIn(t, wt, "rev-parse", "HEAD")
	ws, err := e.wm.GetWorkspace(e.seatTask.WorkspaceID)
	if err != nil {
		t.Fatal(err)
	}
	if cfg != "" {
		if err := os.MkdirAll(filepath.Join(ws.Path, ".smind"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(ws.Path, ".smind", "gate.json"), []byte(cfg), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	g := newBuilderGate(e.wm, e.db)
	g.run = func(ctx context.Context, dir, command string, timeout time.Duration) (gateRunResult, error) {
		e.calls.Add(1)
		return res, nil
	}
	e.api.hs["handoff.submit"] = handleHandoffSubmit(e.wm, e.api.Runs, g)
	e.rc = &requestContext{runScoped: true, ident: runIdentity{runID: e.runID, taskID: e.seatTask.ID, chatID: e.chatID}}
	return e
}

func (e *gateEnvT) submit(t *testing.T) (string, error) {
	t.Helper()
	p := handoffParams(e.runID, "delivered")
	p["candidate"] = map[string]any{"commit": e.head}
	out, err := budgetCall(t, e.api, e.rc, "handoff.submit", p)
	return string(out), err
}

const gateCfg = `{"command":"sh scripts/verify.sh","timeoutSec":900}`

func TestBuilderGate_FailRefusesHandoff(t *testing.T) {
	e := newGateEnv(t, gateCfg, gateRunResult{ExitCode: 1, Output: "lint: boom\nFAIL internal/x"})
	_, err := e.submit(t)
	if err == nil {
		t.Fatal("a failing gate must refuse the handoff")
	}
	if !strings.Contains(err.Error(), "builder gate FAILED") || !strings.Contains(err.Error(), "FAIL internal/x") {
		t.Fatalf("refusal must name the gate and carry the output tail, got %v", err)
	}
	if ok, _ := e.db.RunHandoffExists(e.runID); ok {
		t.Fatal("a refused handoff must not be stored")
	}
}

func TestBuilderGate_PassAttachesResult(t *testing.T) {
	e := newGateEnv(t, gateCfg, gateRunResult{ExitCode: 0, Output: "VERIFY: PASS"})
	out, err := e.submit(t)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, `"state":"PASS"`) {
		t.Fatalf("result must carry the gate summary, got %s", out)
	}
	h, err := e.db.GetRunHandoff(e.runID)
	if err != nil {
		t.Fatal(err)
	}
	var found bool
	for _, v := range h.Verify.Verified {
		if strings.Contains(v, "builder gate") && strings.Contains(v, "PASS") && strings.Contains(v, e.head) {
			found = true
		}
	}
	if !found {
		t.Fatalf("stored verification must carry the gate result, got %+v", h.Verify)
	}
	ev := gateEvidence(e.db, e.seatTask.ID, e.head)
	if !strings.Contains(ev, "Builder gate") || !strings.Contains(ev, "PASS") || !strings.Contains(ev, "VERIFY: PASS") {
		t.Fatalf("validator evidence must cite the gate, got %q", ev)
	}
}

func TestBuilderGate_InconclusiveIsNotPass(t *testing.T) {
	e := newGateEnv(t, gateCfg, gateRunResult{ExitCode: 2, Output: "VERIFY: INCONCLUSIVE (no network)"})
	out, err := e.submit(t)
	if err != nil {
		t.Fatalf("an inconclusive gate accepts the handoff, got %v", err)
	}
	if !strings.Contains(out, `"validatorRequired":true`) {
		t.Fatalf("result must require a validator, got %s", out)
	}
	h, err := e.db.GetRunHandoff(e.runID)
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range h.Verify.Verified {
		if strings.Contains(v, "builder gate") {
			t.Fatalf("INCONCLUSIVE must never be recorded as verified, got %q", v)
		}
	}
	if len(h.Verify.Unknown) == 0 || !strings.Contains(h.Verify.Unknown[0], "INCONCLUSIVE") {
		t.Fatalf("INCONCLUSIVE must be recorded as unknown, got %+v", h.Verify)
	}
}

func TestBuilderGate_SameShaCached(t *testing.T) {
	e := newGateEnv(t, gateCfg, gateRunResult{ExitCode: 0, Output: "ok"})
	for i := 0; i < 2; i++ {
		if _, err := e.submit(t); err != nil {
			t.Fatal(err)
		}
	}
	if n := e.calls.Load(); n != 1 {
		t.Fatalf("the gate ran %d times for one SHA, want 1", n)
	}
	// A cached FAIL still refuses without running again.
	e2 := newGateEnv(t, gateCfg, gateRunResult{ExitCode: 1, Output: "bad"})
	for i := 0; i < 2; i++ {
		if _, err := e2.submit(t); err == nil {
			t.Fatal("cached FAIL must still refuse")
		}
	}
	if n := e2.calls.Load(); n != 1 {
		t.Fatalf("the failing gate ran %d times for one SHA, want 1", n)
	}
}

func TestBuilderGate_Unconfigured_NoChange(t *testing.T) {
	e := newGateEnv(t, "", gateRunResult{ExitCode: 1, Output: "must not run"})
	out, err := e.submit(t)
	if err != nil {
		t.Fatalf("no gate configured: handoff must be accepted, got %v", err)
	}
	if e.calls.Load() != 0 || strings.Contains(out, `"gate"`) {
		t.Fatalf("no gate configured: nothing runs and no gate is reported, got calls=%d %s", e.calls.Load(), out)
	}
}

func TestBuilderGate_Timeout(t *testing.T) {
	e := newIdentEnv(t, "hang")
	wt := *e.seatTask.WorktreePath
	waitForFile(t, filepath.Join(wt, "session-init-method"))
	gitIn(t, wt, "add", "-f", "scenario")
	gitIn(t, wt, "commit", "-qm", "scenario")
	head := gitIn(t, wt, "rev-parse", "HEAD")
	ws, err := e.wm.GetWorkspace(e.seatTask.WorkspaceID)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(ws.Path, ".smind"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ws.Path, ".smind", "gate.json"), []byte(`{"command":"sleep 30","timeoutSec":1}`), 0o644); err != nil {
		t.Fatal(err)
	}
	g := newBuilderGate(e.wm, e.db) // the real runner
	start := time.Now()
	res, err := g.check(context.Background(), e.seatTask.ID, head)
	if err != nil {
		t.Fatalf("a timeout is inconclusive, not a refusal: %v", err)
	}
	if res == nil || res.State != store.GateInconclusive {
		t.Fatalf("timeout must be INCONCLUSIVE, got %+v", res)
	}
	if !strings.Contains(res.OutputTail, "timed out") {
		t.Fatalf("tail must say it timed out, got %q", res.OutputTail)
	}
	if time.Since(start) > 15*time.Second {
		t.Fatalf("the timeout did not stop the command promptly: %v", time.Since(start))
	}
}

func TestBuilderGate_RefusesWrongHead(t *testing.T) {
	e := newGateEnv(t, gateCfg, gateRunResult{})
	e.head = strings.Repeat("a", 40)
	if _, err := e.submit(t); err == nil {
		t.Fatal("a candidate that is not the worktree HEAD must be refused")
	}
	if e.calls.Load() != 0 {
		t.Fatal("the gate must not run on a SHA that is not checked out")
	}
}

func TestBuilderGate_GateEnvScrubbed(t *testing.T) {
	base := []string{"PATH=/usr/bin", "HOME=/h", "SMIND_HOME=/h/.smind", "GH_TOKEN=x", "GITHUB_TOKEN=y",
		"SSH_AUTH_SOCK=/s", "MY_API_KEY=z", "TMPDIR=/h/.smind/tmp", "XDG_CONFIG_HOME=/h/.smind/cfg", "GOPATH=/gp"}
	env := gateEnv(base, "/w/.scratch/tmp", "/w/.scratch/gate-home-1")
	got := strings.Join(env, "\n")
	for _, bad := range []string{"SMIND_HOME", "GH_TOKEN", "GITHUB_TOKEN", "SSH_AUTH_SOCK", "MY_API_KEY", "/h/.smind", "XDG_CONFIG_HOME", "HOME=/h\n"} {
		if strings.Contains(got+"\n", bad) {
			t.Fatalf("gate env leaks %s: %s", bad, got)
		}
	}
	for _, want := range []string{"PATH=/usr/bin", "HOME=/w/.scratch/gate-home-1", "TMPDIR=/w/.scratch/tmp", "GOTMPDIR=/w/.scratch/tmp",
		// The caches are built with filepath.Join, so the separators are the host's.
		"GOMODCACHE=" + filepath.Join("/gp", "pkg", "mod"), "GOCACHE=" + filepath.Clean("/h") + string(filepath.Separator), "GIT_TERMINAL_PROMPT=0",
		"GIT_CONFIG_KEY_0=credential.helper", "GIT_CONFIG_VALUE_0="} {
		if !strings.Contains(got, want) {
			t.Fatalf("gate env lacks %s: %s", want, got)
		}
	}
	n := 0
	for _, kv := range env {
		if strings.HasPrefix(kv, "HOME=") {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("want exactly one HOME, got %d: %s", n, got)
	}
}

func TestBuilderGate_RunsWithIsolatedHome(t *testing.T) {
	dir := t.TempDir()
	// Git for Windows' sh shows $HOME in its POSIX form (/tmp/...): cygpath
	// prints the Windows path the process was given; elsewhere there is none.
	res, err := runGateCommand(context.Background(), dir, `if command -v cygpath >/dev/null 2>&1; then cygpath -w "$HOME"; else printf '%s' "$HOME"; fi`, 10*time.Second)
	if err != nil || res.ExitCode != 0 {
		t.Fatalf("run: %v %+v", err, res)
	}
	real, _ := os.UserHomeDir()
	gotHome, _, _ := strings.Cut(res.Output, "\n")
	if gotHome == real || !strings.HasPrefix(gotHome, filepath.Join(dir, ".scratch")) {
		t.Fatalf("gate HOME must be a temp dir under the worktree scratch, got %q (real %q)", gotHome, real)
	}
	if _, err := os.Stat(gotHome); !os.IsNotExist(err) {
		t.Fatalf("the isolated HOME must be removed after the run, stat err=%v", err)
	}
}
