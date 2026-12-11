package wsapi

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

type captureTransport struct {
	msgs [][]byte
}

func (t *captureTransport) Receive() ([]byte, error) { return nil, os.ErrClosed }
func (t *captureTransport) Send(b []byte) error {
	t.msgs = append(t.msgs, append([]byte(nil), b...))
	return nil
}
func (t *captureTransport) Close() error { return nil }

func readRequestLogLines(t *testing.T, path string) []RequestLogLine {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatalf("open log: %v", err)
	}
	defer f.Close()
	var out []RequestLogLine
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var got RequestLogLine
		if err := json.Unmarshal([]byte(line), &got); err != nil {
			t.Fatalf("unmarshal %q: %v", line, err)
		}
		out = append(out, got)
	}
	if err := sc.Err(); err != nil {
		t.Fatalf("scan: %v", err)
	}
	return out
}

func TestRequestLog_one_line_per_call(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "logs", "wsapi-requests.jsonl")
	rl, err := NewRequestLogAt(path, 10<<20, 3)
	if err != nil {
		t.Fatalf("NewRequestLogAt: %v", err)
	}

	tr := &captureTransport{}
	c := newConn(tr, map[string]handlerFunc{
		"ok.method": func(ctx context.Context, rc *requestContext, params json.RawMessage) (any, error) {
			return map[string]any{"ok": true}, nil
		},
		"err.method": func(ctx context.Context, rc *requestContext, params json.RawMessage) (any, error) {
			return nil, &rpcCodeError{code: codeInvalid, msg: "boom"}
		},
		"panic.method": func(ctx context.Context, rc *requestContext, params json.RawMessage) (any, error) {
			panic("kaboom")
		},
	})
	c.reqLog = rl

	ctx := context.Background()
	c.dispatch(ctx, envelope{ID: "1", Method: "ok.method", Params: json.RawMessage(`{}`)})
	c.dispatch(ctx, envelope{ID: "2", Method: "no.such.method", Params: json.RawMessage(`{}`)})
	c.dispatch(ctx, envelope{ID: "3", Method: "err.method", Params: json.RawMessage(`{}`)})
	c.dispatch(ctx, envelope{ID: "4", Method: "panic.method", Params: json.RawMessage(`{}`)})

	// gated: run-scoped connection, method not in allowlist.
	gated := newConn(&captureTransport{}, map[string]handlerFunc{})
	gated.reqLog = rl
	gated.identMu.Lock()
	gated.runScoped = true
	gated.ident = runIdentity{runID: "run-123"}
	gated.identMu.Unlock()
	gated.dispatch(ctx, envelope{ID: "5", Method: "config.get", Params: json.RawMessage(`{}`)})

	if err := rl.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	lines := readRequestLogLines(t, path)
	if len(lines) != 5 {
		t.Fatalf("got %d lines, want 5: %+v", len(lines), lines)
	}

	want := []struct {
		method  string
		outcome string
		runID   string
	}{
		{"ok.method", "ok", ""},
		{"no.such.method", "not_found", ""},
		{"err.method", "error", ""},
		{"panic.method", "panic", ""},
		{"config.get", "gated", "run-123"},
	}
	for i, w := range want {
		got := lines[i]
		if got.Method != w.method {
			t.Errorf("line %d method = %q, want %q", i, got.Method, w.method)
		}
		if got.Outcome != w.outcome {
			t.Errorf("line %d outcome = %q, want %q", i, got.Outcome, w.outcome)
		}
		if got.RunID != w.runID {
			t.Errorf("line %d run_id = %q, want %q", i, got.RunID, w.runID)
		}
		if got.Time == "" {
			t.Errorf("line %d missing time", i)
		}
		if _, err := time.Parse(time.RFC3339Nano, got.Time); err != nil {
			t.Errorf("line %d bad time %q: %v", i, got.Time, err)
		}
		if got.DurationMS < 0 {
			t.Errorf("line %d negative duration_ms: %d", i, got.DurationMS)
		}
	}
}

func TestRequestLog_never_contains_params(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "wsapi-requests.jsonl")
	rl, err := NewRequestLogAt(path, 10<<20, 3)
	if err != nil {
		t.Fatalf("NewRequestLogAt: %v", err)
	}

	const sentinel = "SENTINEL-SECRET-1415"
	c := newConn(&captureTransport{}, map[string]handlerFunc{
		"echo.method": func(ctx context.Context, rc *requestContext, params json.RawMessage) (any, error) {
			return map[string]any{"result": sentinel}, nil
		},
	})
	c.reqLog = rl
	c.dispatch(context.Background(), envelope{
		ID:     "1",
		Method: "echo.method",
		Params: json.RawMessage(`{"token":"` + sentinel + `","nested":{"v":"` + sentinel + `"}}`),
	})
	if err := rl.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	if strings.Contains(string(raw), sentinel) {
		t.Fatalf("request log contains sentinel secret:\n%s", raw)
	}

	lines := readRequestLogLines(t, path)
	if len(lines) != 1 {
		t.Fatalf("got %d lines, want 1", len(lines))
	}
	// Ensure only the expected fields are present.
	var obj map[string]any
	if err := json.Unmarshal([]byte(strings.TrimSpace(string(raw))), &obj); err != nil {
		t.Fatalf("unmarshal raw object: %v", err)
	}
	for k := range obj {
		switch k {
		case "time", "method", "duration_ms", "outcome":
			// allowed
		default:
			t.Fatalf("unexpected field %q in log line: %s", k, raw)
		}
	}
}

func TestRequestLog_rotation_bounded(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "wsapi-requests.jsonl")
	const maxSize = 256
	const maxFiles = 3
	rl, err := NewRequestLogAt(path, maxSize, maxFiles)
	if err != nil {
		t.Fatalf("NewRequestLogAt: %v", err)
	}

	c := newConn(&captureTransport{}, map[string]handlerFunc{
		"ok.method": func(ctx context.Context, rc *requestContext, params json.RawMessage) (any, error) {
			return map[string]any{"ok": true}, nil
		},
	})
	c.reqLog = rl
	for i := 0; i < 200; i++ {
		c.dispatch(context.Background(), envelope{ID: "1", Method: "ok.method", Params: json.RawMessage(`{}`)})
	}
	if err := rl.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("ReadDir: %v", err)
	}
	var total int64
	var names []string
	for _, e := range entries {
		info, err := e.Info()
		if err != nil {
			t.Fatalf("Info: %v", err)
		}
		names = append(names, e.Name())
		total += info.Size()
	}
	if len(entries) > maxFiles {
		t.Fatalf("got %d files, want <= %d: %v", len(entries), maxFiles, names)
	}
	limit := int64(maxFiles) * (maxSize + 512)
	if total > limit {
		t.Fatalf("total size %d exceeds bound %d (files=%v)", total, limit, names)
	}
	if len(entries) == 0 {
		t.Fatalf("expected at least one log file")
	}
}

type blockingFailWriter struct {
	block   chan struct{}
	started chan struct{}
	once    sync.Once
}

func (w *blockingFailWriter) Write(p []byte) (int, error) {
	w.once.Do(func() { close(w.started) })
	<-w.block
	return 0, errors.New("disk full")
}

func (w *blockingFailWriter) Close() error { return nil }

func TestRequestLog_write_failure_and_overflow_never_block(t *testing.T) {
	w := &blockingFailWriter{
		block:   make(chan struct{}),
		started: make(chan struct{}),
	}
	rl := newRequestLogWriter(w, 2)

	tr := &captureTransport{}
	c := newConn(tr, map[string]handlerFunc{
		"ok.method": func(ctx context.Context, rc *requestContext, params json.RawMessage) (any, error) {
			return map[string]any{"ok": true}, nil
		},
	})
	c.reqLog = rl

	// First call enters Write and blocks on w.block.
	c.dispatch(context.Background(), envelope{ID: "0", Method: "ok.method", Params: json.RawMessage(`{}`)})
	<-w.started

	// Fill the 2-slot buffer plus overflow: must never block and every call must still return ok.
	for i := 1; i <= 10; i++ {
		c.dispatch(context.Background(), envelope{ID: "req", Method: "ok.method", Params: json.RawMessage(`{}`)})
	}
	if len(tr.msgs) != 11 {
		t.Fatalf("got %d responses, want 11", len(tr.msgs))
	}
	if rl.Drops() == 0 {
		t.Fatalf("expected drops when queue overflows, got 0")
	}

	// Unblock writer (which returns "disk full") and close concurrently with Log calls.
	close(w.block)
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; i < 50; i++ {
			rl.Log(RequestLogLine{Method: "concurrent", Outcome: "ok"})
		}
	}()
	if err := rl.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	wg.Wait()
}
