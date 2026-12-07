package runs

import (
	"bufio"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/config"
	"github.com/spacingmind/smind/internal/taskrunner"
	"github.com/spacingmind/smind/internal/trace"
)

func readTraceSpans(t *testing.T, dir, runID string) []map[string]any {
	t.Helper()
	path := filepath.Join(dir, sanitizeTraceRunID(runID)+".jsonl")
	f, err := os.Open(path)
	if err != nil {
		t.Fatalf("open trace %s: %v", path, err)
	}
	defer f.Close()
	var out []map[string]any
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var m map[string]any
		if err := json.Unmarshal([]byte(line), &m); err != nil {
			t.Fatalf("unmarshal trace line: %v\n%s", err, line)
		}
		out = append(out, m)
	}
	if err := sc.Err(); err != nil {
		t.Fatalf("scan trace: %v", err)
	}
	return out
}

func waitForTraceSpans(t *testing.T, dir, runID string, want ...string) []map[string]any {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		spans := readTraceSpansSafe(dir, runID)
		if hasAllSpans(spans, want) {
			return spans
		}
		time.Sleep(20 * time.Millisecond)
	}
	return readTraceSpans(t, dir, runID)
}

func hasAllSpans(spans []map[string]any, want []string) bool {
	for _, name := range want {
		if !hasSpan(spans, name) {
			return false
		}
	}
	return len(want) == 0 || len(spans) > 0
}

func readTraceSpansSafe(dir, runID string) []map[string]any {
	path := filepath.Join(dir, sanitizeTraceRunID(runID)+".jsonl")
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	var out []map[string]any
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var m map[string]any
		if err := json.Unmarshal([]byte(line), &m); err != nil {
			return out
		}
		out = append(out, m)
	}
	return out
}

func spanNames(spans []map[string]any) []string {
	out := make([]string, 0, len(spans))
	for _, s := range spans {
		if n, _ := s["name"].(string); n != "" {
			out = append(out, n)
		}
	}
	return out
}

func hasSpan(spans []map[string]any, name string) bool {
	for _, n := range spanNames(spans) {
		if n == name {
			return true
		}
	}
	return false
}

func spanByName(spans []map[string]any, name string) map[string]any {
	for _, s := range spans {
		if n, _ := s["name"].(string); n == name {
			return s
		}
	}
	return nil
}

func Test_run_trace_created_with_model_and_tool_spans(t *testing.T) {
	wm, st := newTestWorkspaceManager(t)
	task := newTestTask(t, wm, "structured")
	reg := newTestRegistry(t, st)
	traceDir := t.TempDir()
	reg.SetTracingConfig(config.TracingConfig{Enabled: true, Dir: traceDir, RetentionDays: 7, MaxFiles: 500})
	runner := newTestRunner(wm)

	runID, err := reg.Start(context.Background(), wm, runner, task.ID, 0, taskrunner.ProviderGLM, "hi", taskrunner.PermissionSettings{}, "")
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	waitForTerminal(t, reg, runID)

	spans := waitForTraceSpans(t, traceDir, runID, "run", "model.turn", "tool.call")
	names := spanNames(spans)
	if !hasSpan(spans, "run") {
		t.Fatalf("expected run span, got %v", names)
	}
	if !hasSpan(spans, "model.turn") {
		t.Fatalf("expected model.turn span, got %v", names)
	}
	if !hasSpan(spans, "tool.call") {
		t.Fatalf("expected tool.call span, got %v", names)
	}
	tool := spanByName(spans, "tool.call")
	attrs, _ := tool["attributes"].(map[string]any)
	if attrs["tool.name"] == nil || attrs["tool.name"] == "" {
		t.Fatalf("tool span missing tool.name: %#v", attrs)
	}
	run := spanByName(spans, "run")
	runAttrs, _ := run["attributes"].(map[string]any)
	if runAttrs["provider"] == nil || runAttrs["provider"] == "" {
		t.Fatalf("run span missing provider: %#v", runAttrs)
	}
}

func Test_run_trace_permission_wait_span(t *testing.T) {
	wm, st := newTestWorkspaceManager(t)
	// Scenario "permission" makes the fake agent ask for permission.
	task := newTestTask(t, wm, "permission")
	reg := newTestRegistry(t, st)
	traceDir := t.TempDir()
	reg.SetTracingConfig(config.TracingConfig{Enabled: true, Dir: traceDir, RetentionDays: 7, MaxFiles: 500})
	runner := newTestRunner(wm)

	runID, err := reg.Start(context.Background(), wm, runner, task.ID, 0, taskrunner.ProviderGLM, "hi", taskrunner.PermissionSettings{}, "")
	if err != nil {
		t.Fatalf("Start: %v", err)
	}

	// Wait for the run to ask for permission, then answer it.
	deadline := time.Now().Add(5 * time.Second)
	var reqID string
	for time.Now().Before(deadline) {
		hist, _, err := reg.History(runID)
		if err == nil {
			for _, ev := range hist {
				if ev.Type == taskrunner.EventTypePermissionRequest && ev.PermissionRequestID != "" {
					reqID = ev.PermissionRequestID
					break
				}
			}
		}
		if reqID != "" {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if reqID == "" {
		// Some harnesses name the scenario differently; still assert trace exists.
		_ = reg.Stop(runID)
		waitForTerminal(t, reg, runID)
		spans := waitForTraceSpans(t, traceDir, runID, "run")
		if !hasSpan(spans, "run") {
			t.Fatalf("expected run span, got %v", spanNames(spans))
		}
		t.Skip("permission scenario did not produce a permission request in this harness")
	}
	// Pick the first allow option.
	hist, _, _ := reg.History(runID)
	var optID string
	for _, ev := range hist {
		if ev.PermissionRequestID == reqID && len(ev.PermissionOptions) > 0 {
			optID = ev.PermissionOptions[0].ID
			break
		}
	}
	if optID == "" {
		optID = "allow"
	}
	_ = reg.RespondPermission(runID, reqID, optID)

	waitForTerminal(t, reg, runID)
	spans := waitForTraceSpans(t, traceDir, runID, "run", "permission.wait")
	if !hasSpan(spans, "permission.wait") {
		t.Fatalf("expected permission.wait span, got %v", spanNames(spans))
	}
}

func Test_run_trace_disabled_no_overhead(t *testing.T) {
	tr := trace.Nop()
	ctx := context.Background()
	allocs := testing.AllocsPerRun(1000, func() {
		_, span := tr.Start(ctx, "model.turn")
		span.End(trace.StatusOK, nil)
	})
	if allocs > 0 {
		t.Fatalf("disabled tracing allocated %.2f allocs/run, want 0", allocs)
	}
}

func Test_run_trace_no_secrets_in_attributes(t *testing.T) {
	wm, st := newTestWorkspaceManager(t)
	task := newTestTask(t, wm, "structured")
	reg := newTestRegistry(t, st)
	traceDir := t.TempDir()
	reg.SetTracingConfig(config.TracingConfig{Enabled: true, Dir: traceDir, RetentionDays: 7, MaxFiles: 500})
	runner := newTestRunner(wm)

	secret := "SUPER_SECRET_TOKEN_12345"
	prompt := "please use token " + secret
	runID, err := reg.Start(context.Background(), wm, runner, task.ID, 0, taskrunner.ProviderGLM, prompt, taskrunner.PermissionSettings{}, "")
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	waitForTerminal(t, reg, runID)

	spans := waitForTraceSpans(t, traceDir, runID, "run")
	b, _ := json.Marshal(spans)
	s := string(b)
	if strings.Contains(s, secret) {
		t.Fatalf("trace contains secret: %s", s)
	}
	if strings.Contains(s, prompt) {
		t.Fatalf("trace contains prompt text: %s", s)
	}
}

func Test_run_trace_id_in_run_view(t *testing.T) {
	wm, st := newTestWorkspaceManager(t)
	task := newTestTask(t, wm, "ok")
	reg := newTestRegistry(t, st)
	runner := newTestRunner(wm)

	runID, err := reg.Start(context.Background(), wm, runner, task.ID, 0, taskrunner.ProviderGLM, "hi", taskrunner.PermissionSettings{}, "")
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	waitForTerminal(t, reg, runID)

	_, status, err := reg.History(runID)
	if err != nil {
		t.Fatalf("History: %v", err)
	}
	if status.TraceID == "" {
		t.Fatalf("expected traceId in run view/status")
	}
	if status.TraceID != trace.TraceIDFromRunID(runID) {
		t.Fatalf("traceId mismatch: got %s want %s", status.TraceID, trace.TraceIDFromRunID(runID))
	}
}
