package qaframes

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/spacingmind/smind/internal/testutil"
	"github.com/spacingmind/smind/internal/validation"
)

func prepareRealBrowserTest(t *testing.T) (root string, env Env, bin string) {
	t.Helper()
	_, file, _, _ := runtime.Caller(0)
	root = filepath.Clean(filepath.Join(filepath.Dir(file), "..", ".."))
	env = OSEnv(root)
	if _, err := DetectBrowser(env, "", ""); err != nil {
		t.Skipf("no real browser here (%v): the E2E did not run", err)
	}
	if _, err := os.Stat(filepath.Join(root, "internal", "server", "dist", "index.html")); err != nil {
		t.Skip("the web UI is not built (task build:web): the E2E did not run")
	}
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go is not on PATH")
	}
	bin = filepath.Join(t.TempDir(), "smind")
	build := exec.Command("go", "build", "-o", bin, "./cmd/smind")
	build.Dir = root
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("go build: %v\n%s", err, out)
	}
	return root, env, bin
}

// A real browser against a real isolated daemon. It needs node, a playwright
// module, a Chromium and a built web UI (internal/server/dist/index.html);
// without them it SKIPS with the reason, it does not pass silently.
func TestFramesRun_E2E_RealBrowser(t *testing.T) {
	testutil.Integration(t)
	root, env, bin := prepareRealBrowserTest(t)
	evRoot := t.TempDir()
	l := &RealLauncher{Bin: bin, RepoRoot: root, Log: os.Stderr}
	tmpRoot := t.TempDir()
	rep, err := Run(context.Background(), Options{
		Frames:   []validation.Frame{{ID: "F1", Surface: "web /", State: "shell at rest", Viewport: []int{1280, 390}, Theme: []string{"light", "dark"}}},
		RepoRoot: evRoot, Env: env, Launcher: l, TempRoot: tmpRoot,
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if rep.Status != StatusCaptured || len(rep.Frames) != 1 || len(rep.Frames[0].Variants) != 4 {
		t.Fatalf("report = %+v", rep)
	}
	for _, v := range rep.Frames[0].Variants {
		if v.Error != "" || len(v.Files) < 2 || len(v.Sheets) == 0 {
			t.Errorf("variant %s %v: %+v", v.Theme, v.Viewport, v)
		}
		for _, s := range v.Sheets {
			if len(s.Cells) > MaxFramesPerSheet {
				t.Errorf("sheet over %d", MaxFramesPerSheet)
			}
			if st, err := os.Stat(filepath.Join(evRoot, s.File)); err != nil || st.Size() < 1000 {
				t.Errorf("sheet %s not written: %v", s.File, err)
			}
		}
	}
	if left, _ := filepath.Glob(filepath.Join(tmpRoot, "smind-qa-frames-*")); len(left) != 0 {
		t.Errorf("temp home left behind: %v", left)
	}
}

// TestQaframesMocks_RenderValidationCard verifies #1215: the 1174 scenarios
// with mockRpc render the validation card (data-testid="validation-card") on
// both the task view and the PR panel, in light and dark themes.
func TestQaframesMocks_RenderValidationCard(t *testing.T) {
	testutil.Integration(t)
	root, env, bin := prepareRealBrowserTest(t)
	raw, err := os.ReadFile(filepath.Join(root, "docs", "validation", "1174-validation-verdicts.scenarios.json"))
	if err != nil {
		t.Fatalf("read scenarios: %v", err)
	}
	var scenarios map[string][]Step
	if err := json.Unmarshal(raw, &scenarios); err != nil {
		t.Fatalf("parse scenarios: %v", err)
	}
	evRoot := t.TempDir()
	l := &RealLauncher{Bin: bin, RepoRoot: root, Log: os.Stderr}
	rep, err := Run(context.Background(), Options{
		Frames: []validation.Frame{
			{ID: "validation-card-task-1280", Surface: "web #/workspace/1/task/1/chat/1", State: "task view with pass verdict", Viewport: []int{1280}, Theme: []string{"light", "dark"}},
			{ID: "validation-card-pr-1280", Surface: "web #/workspace/1/task/1/pr", State: "pr panel with pass verdict", Viewport: []int{1280}, Theme: []string{"light", "dark"}},
		},
		Scenarios: scenarios,
		RepoRoot:  evRoot,
		Env:       env,
		Launcher:  l,
		TempRoot:  t.TempDir(),
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if rep.Status != StatusCaptured {
		t.Fatalf("status = %s (%s), frames = %+v", rep.Status, rep.BlockedReason, rep.Frames)
	}
	for _, fr := range rep.Frames {
		if fr.Status != StatusCaptured || len(fr.Variants) != 2 {
			t.Errorf("frame %s = %s (%s), variants = %d", fr.ID, fr.Status, fr.BlockedReason, len(fr.Variants))
		}
		for _, v := range fr.Variants {
			if v.Error != "" || len(v.Files) == 0 {
				t.Errorf("frame %s %s %v: error=%q files=%d", fr.ID, v.Theme, v.Viewport, v.Error, len(v.Files))
			}
		}
	}
}

// TestQaframes_FailsOnUnexpectedEmptyState verifies #1215: a frame that lands
// on "Task 1 not found", falls back to the home screen on a non-root route, or
// trips expectNotText fails the frame and makes the qaframes CLI exit non-zero.
func TestQaframes_FailsOnUnexpectedEmptyState(t *testing.T) {
	testutil.Integration(t)
	root, env, bin := prepareRealBrowserTest(t)
	l := &RealLauncher{Bin: bin, RepoRoot: root, Log: os.Stderr}

	t.Run("task_not_found_and_cli_exit_nonzero", func(t *testing.T) {
		scen := map[string][]Step{
			"missing-task": {
				{
					Do: "mockRpc",
					Mocks: map[string]json.RawMessage{
						"daemon.info":      json.RawMessage(`{"version":"test","pid":1}`),
						"events.subscribe": json.RawMessage(`{"ok":true}`),
						"workspace.list":   json.RawMessage(`[{"ID":1,"Name":"Workspace","Path":"/tmp/w"}]`),
					},
				},
				{Do: "goto", Route: "#/workspace/1/task/1/pr"},
				{Do: "waitFor", Sel: `[data-testid="task-not-found"]`, TimeoutMs: 10000},
				{Do: "shot", Name: "idle"},
			},
		}
		frames := []validation.Frame{
			{ID: "missing-task", Surface: "web #/workspace/1/task/1/pr", State: "pr panel", Viewport: []int{1280}, Theme: []string{"light"}},
		}
		rep, err := Run(context.Background(), Options{
			Frames: frames, Scenarios: scen, RepoRoot: t.TempDir(), Env: env, Launcher: l, TempRoot: t.TempDir(),
		})
		if err != nil {
			t.Fatalf("Run: %v", err)
		}
		if rep.Status != StatusBlocked || rep.BlockedReason != ReasonRunFailed {
			t.Fatalf("expected blocked/run_failed, got %s/%s", rep.Status, rep.BlockedReason)
		}
		gotErr := rep.Frames[0].Variants[0].Error
		if !strings.Contains(gotErr, "unexpected empty state") || !strings.Contains(gotErr, "Task 1 not found") {
			t.Fatalf("variant error = %q, want unexpected empty state / Task 1 not found", gotErr)
		}

		// Also verify the qaframes CLI exits non-zero on this exact scenario.
		cliDir := t.TempDir()
		framesPath := filepath.Join(cliDir, "frames.json")
		scenPath := filepath.Join(cliDir, "scenarios.json")
		fb, _ := json.Marshal(frames)
		sb, _ := json.Marshal(scen)
		if err := os.WriteFile(framesPath, fb, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(scenPath, sb, 0o600); err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command("go", "run", "./internal/qaframes/cmd/qaframes",
			"--bin", bin,
			"--repo", cliDir,
			"--playwright-dir", filepath.Join(root, "web", "node_modules"),
			"--frames", framesPath,
			"--scenarios", scenPath,
		)
		cmd.Dir = root
		out, err := cmd.CombinedOutput()
		if err == nil {
			t.Fatalf("expected qaframes CLI to exit non-zero on Task 1 not found, got exit 0:\n%s", out)
		}
	})

	t.Run("unexpected_home_screen_on_non_root_route", func(t *testing.T) {
		scen := map[string][]Step{
			"bad-route": {
				{Do: "goto", Route: "#/workspace/1/task/1"},
				{Do: "waitFor", Sel: `[data-testid="app-empty-state"]`, TimeoutMs: 10000},
				{Do: "shot", Name: "idle"},
			},
		}
		rep, err := Run(context.Background(), Options{
			Frames:    []validation.Frame{{ID: "bad-route", Surface: "web #/workspace/1/task/1", State: "task view", Viewport: []int{1280}, Theme: []string{"light"}}},
			Scenarios: scen, RepoRoot: t.TempDir(), Env: env, Launcher: l, TempRoot: t.TempDir(),
		})
		if err != nil {
			t.Fatalf("Run: %v", err)
		}
		if rep.Status != StatusBlocked || rep.BlockedReason != ReasonRunFailed {
			t.Fatalf("expected blocked/run_failed, got %s/%s", rep.Status, rep.BlockedReason)
		}
		if gotErr := rep.Frames[0].Variants[0].Error; !strings.Contains(gotErr, "unexpected empty state") {
			t.Fatalf("variant error = %q, want unexpected empty state", gotErr)
		}
	})

	t.Run("expectNotText_fails_when_text_present", func(t *testing.T) {
		scen := map[string][]Step{
			"forbid-text": {
				{
					Do: "mockRpc",
					Mocks: map[string]json.RawMessage{
						"daemon.info":      json.RawMessage(`{"version":"test","pid":1}`),
						"events.subscribe": json.RawMessage(`{"ok":true}`),
						"workspace.list":   json.RawMessage(`[{"ID":1,"Name":"Workspace","Path":"/tmp/w"}]`),
					},
				},
				{Do: "goto", Route: "#/workspace/1/task/1/pr"},
				{Do: "waitFor", Sel: `[data-testid="task-not-found"]`, TimeoutMs: 10000},
				{Do: "expectNotText", Text: "not found"},
				{Do: "shot", Name: "idle"},
			},
		}
		rep, err := Run(context.Background(), Options{
			Frames:    []validation.Frame{{ID: "forbid-text", Surface: "web #/workspace/1/task/1/pr", State: "pr panel", Viewport: []int{1280}, Theme: []string{"light"}}},
			Scenarios: scen, RepoRoot: t.TempDir(), Env: env, Launcher: l, TempRoot: t.TempDir(),
		})
		if err != nil {
			t.Fatalf("Run: %v", err)
		}
		if rep.Status != StatusBlocked || rep.BlockedReason != ReasonRunFailed {
			t.Fatalf("expected blocked/run_failed, got %s/%s", rep.Status, rep.BlockedReason)
		}
		if gotErr := rep.Frames[0].Variants[0].Error; !strings.Contains(gotErr, "unexpected text on page") {
			t.Fatalf("variant error = %q, want unexpected text on page", gotErr)
		}
	})
}
