package trace

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

type recordingTracer struct {
	traceID string
	mu      sync.Mutex
	file    *os.File
	enc     *json.Encoder
	client  *http.Client
	otlp    string
}

type Config struct {
	Enabled        bool
	Dir            string
	OTLPEndpoint   string
	CapturePrompts bool // carried for callers; the tracer does not inspect prompts itself
	RetentionDays  int
	MaxFiles       int
}

// New creates a tracer for one run. When cfg.Enabled is false it returns a no-op
// tracer. dir is the traces directory (already resolved). runID is used to name
// the file and derive the trace id.
func New(cfg Config, dir, runID string) (Tracer, error) {
	if !cfg.Enabled {
		return Nop(), nil
	}
	if dir == "" {
		return Nop(), fmt.Errorf("trace: enabled but dir is empty")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("trace: mkdir %s: %w", dir, err)
	}
	prune(dir, cfg.RetentionDays, cfg.MaxFiles, time.Now())
	name := sanitizeRunID(runID) + ".jsonl"
	f, err := os.OpenFile(filepath.Join(dir, name), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return nil, fmt.Errorf("trace: open %s: %w", name, err)
	}
	t := &recordingTracer{
		traceID: TraceIDFromRunID(runID),
		file:    f,
		enc:     json.NewEncoder(f),
	}
	if ep := strings.TrimSpace(cfg.OTLPEndpoint); ep != "" {
		t.otlp = ep
		t.client = &http.Client{Timeout: 5 * time.Second}
	}
	return t, nil
}

func sanitizeRunID(runID string) string {
	// Run ids are hex-ish but be defensive for file naming.
	var b strings.Builder
	for _, r := range runID {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			b.WriteRune(r)
		}
	}
	if b.Len() == 0 {
		return "run"
	}
	return b.String()
}

func (t *recordingTracer) Enabled() bool { return true }

func (t *recordingTracer) Start(ctx context.Context, name string, attrs ...Attr) (context.Context, Span) {
	parentID := ""
	if sc := SpanFromContext(ctx).SpanContext(); sc.IsValid() && sc.TraceID == t.traceID {
		parentID = sc.SpanID
	}
	s := &spanRecord{
		tracer:   t,
		name:     name,
		ctx:      SpanContext{TraceID: t.traceID, SpanID: newSpanID()},
		parentID: parentID,
		start:    time.Now(),
		attrs:    append([]Attr(nil), attrs...),
	}
	return ContextWithSpan(ctx, s), s
}

func (t *recordingTracer) export(d spanData) {
	obj := spanObject(d)
	t.mu.Lock()
	if t.enc != nil {
		_ = t.enc.Encode(obj)
	}
	client := t.client
	endpoint := t.otlp
	t.mu.Unlock()

	if client != nil && endpoint != "" {
		// Best effort, no block on caller beyond client timeout. No network
		// calls happen unless an endpoint was configured.
		payload := otlpPayload(obj)
		b, err := json.Marshal(payload)
		if err != nil {
			return
		}
		req, err := http.NewRequest(http.MethodPost, endpoint, bytes.NewReader(b))
		if err != nil {
			return
		}
		req.Header.Set("Content-Type", "application/json")
		resp, err := client.Do(req)
		if err == nil {
			_ = resp.Body.Close()
		}
	}
}

// Close flushes and closes the underlying file. It is safe to call multiple times.
func (t *recordingTracer) Close() error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.file == nil {
		return nil
	}
	err := t.file.Close()
	t.file = nil
	t.enc = nil
	return err
}

type spanJSON struct {
	TraceID           string         `json:"traceId"`
	SpanID            string         `json:"spanId"`
	ParentSpanID      string         `json:"parentSpanId,omitempty"`
	Name              string         `json:"name"`
	StartTimeUnixNano int64          `json:"startTimeUnixNano"`
	EndTimeUnixNano   int64          `json:"endTimeUnixNano"`
	Status            statusJSON     `json:"status"`
	Attributes        map[string]any `json:"attributes,omitempty"`
}

type statusJSON struct {
	Code    string `json:"code"`
	Message string `json:"message,omitempty"`
}

func spanObject(d spanData) spanJSON {
	attrs := map[string]any{}
	for _, a := range d.Attrs {
		if a.Key == "" {
			continue
		}
		attrs[a.Key] = a.Value
	}
	code := "STATUS_CODE_UNSET"
	msg := ""
	switch d.Status {
	case StatusOK:
		code = "STATUS_CODE_OK"
	case StatusError:
		code = "STATUS_CODE_ERROR"
		if v, ok := attrs["error"].(string); ok {
			msg = v
		}
	}
	if len(attrs) == 0 {
		attrs = nil
	}
	return spanJSON{
		TraceID:           d.TraceID,
		SpanID:            d.SpanID,
		ParentSpanID:      d.ParentID,
		Name:              d.Name,
		StartTimeUnixNano: d.Start.UnixNano(),
		EndTimeUnixNano:   d.End.UnixNano(),
		Status:            statusJSON{Code: code, Message: msg},
		Attributes:        attrs,
	}
}

// otlpPayload wraps a single span in a minimal OTLP/HTTP JSON-shaped envelope.
func otlpPayload(s spanJSON) map[string]any {
	attrs := []any{}
	for k, v := range s.Attributes {
		attrs = append(attrs, map[string]any{"key": k, "value": otlpValue(v)})
	}
	sort.Slice(attrs, func(i, j int) bool {
		return attrs[i].(map[string]any)["key"].(string) < attrs[j].(map[string]any)["key"].(string)
	})
	span := map[string]any{
		"traceId":           s.TraceID,
		"spanId":            s.SpanID,
		"parentSpanId":      s.ParentSpanID,
		"name":              s.Name,
		"startTimeUnixNano": fmt.Sprintf("%d", s.StartTimeUnixNano),
		"endTimeUnixNano":   fmt.Sprintf("%d", s.EndTimeUnixNano),
		"status":            map[string]any{"code": statusCodeNumber(s.Status.Code), "message": s.Status.Message},
		"attributes":        attrs,
	}
	return map[string]any{
		"resourceSpans": []any{
			map[string]any{
				"scopeSpans": []any{
					map[string]any{"spans": []any{span}},
				},
			},
		},
	}
}

func statusCodeNumber(code string) int {
	switch code {
	case "STATUS_CODE_OK":
		return 1
	case "STATUS_CODE_ERROR":
		return 2
	default:
		return 0
	}
}

func otlpValue(v any) map[string]any {
	switch x := v.(type) {
	case string:
		return map[string]any{"stringValue": x}
	case bool:
		return map[string]any{"boolValue": x}
	case int64:
		return map[string]any{"intValue": fmt.Sprintf("%d", x)}
	case int:
		return map[string]any{"intValue": fmt.Sprintf("%d", x)}
	case float64:
		return map[string]any{"doubleValue": x}
	default:
		return map[string]any{"stringValue": fmt.Sprint(v)}
	}
}

func prune(dir string, retentionDays, maxFiles int, now time.Time) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	type file struct {
		name string
		mod  time.Time
	}
	var files []file
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".jsonl") {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		files = append(files, file{name: e.Name(), mod: info.ModTime()})
	}
	sort.Slice(files, func(i, j int) bool { return files[i].mod.Before(files[j].mod) })
	remove := map[string]bool{}
	if retentionDays > 0 {
		cutoff := now.Add(-time.Duration(retentionDays) * 24 * time.Hour)
		for _, f := range files {
			if f.mod.Before(cutoff) {
				remove[f.name] = true
			}
		}
	}
	if maxFiles > 0 {
		// Count remaining after retention prune.
		remaining := make([]file, 0, len(files))
		for _, f := range files {
			if !remove[f.name] {
				remaining = append(remaining, f)
			}
		}
		for len(remaining) > maxFiles {
			remove[remaining[0].name] = true
			remaining = remaining[1:]
		}
	}
	for name := range remove {
		_ = os.Remove(filepath.Join(dir, name))
	}
}
