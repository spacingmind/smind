package runs

import (
	"context"
	"errors"
	"log"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/spacingmind/smind/internal/config"
	"github.com/spacingmind/smind/internal/taskrunner"
	"github.com/spacingmind/smind/internal/trace"
)

func (reg *Registry) SetTracingConfig(cfg config.TracingConfig) {
	reg.traceMu.Lock()
	defer reg.traceMu.Unlock()
	reg.traceCfg = cfg
}

func (reg *Registry) tracingConfig() (trace.Config, string) {
	reg.traceMu.Lock()
	cfg := reg.traceCfg
	reg.traceMu.Unlock()
	dir := strings.TrimSpace(cfg.Dir)
	if dir == "" {
		dir = filepath.Join(reg.smindHomeDir(), "traces")
	} else if dir == "~" || strings.HasPrefix(dir, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			dir = filepath.Join(home, strings.TrimPrefix(dir, "~"))
		}
	}
	return trace.Config{
		Enabled:        cfg.Enabled,
		Dir:            dir,
		OTLPEndpoint:   cfg.OTLPEndpoint,
		CapturePrompts: cfg.CapturePrompts,
		RetentionDays:  cfg.RetentionDays,
		MaxFiles:       cfg.MaxFiles,
	}, dir
}

func (reg *Registry) startRunTrace(r *run) {
	r.traceID = trace.TraceIDFromRunID(r.id)
	cfg, dir := reg.tracingConfig()
	if !cfg.Enabled {
		r.tracer = trace.Nop()
		return
	}
	tr, err := trace.New(cfg, dir, r.id)
	if err != nil {
		log.Printf("runs: trace: run %s: %v", r.id, err)
		r.tracer = trace.Nop()
		return
	}
	r.tracer = tr
	attrs := []trace.Attr{
		trace.StringAttr("run.id", r.id),
		trace.StringAttr("task.id", strconv.FormatInt(r.taskID, 10)),
		trace.StringAttr("provider", string(r.provider)),
	}
	if r.model != "" {
		attrs = append(attrs, trace.StringAttr("model", r.model))
	}
	if r.chatID != 0 {
		attrs = append(attrs, trace.StringAttr("chat.id", strconv.FormatInt(r.chatID, 10)))
	}
	ctx, span := tr.Start(context.Background(), "run", attrs...)
	r.traceSpan = span
	r.traceCtx = ctx
	log.Printf("runs: trace: run %s trace=%s enabled=%v", r.id, r.traceID, tr.Enabled())
}

func (reg *Registry) finishRunTrace(r *run, status Status, runErr error) {
	tr := r.tracer
	span := r.traceSpan
	if tr == nil || !tr.Enabled() || span == nil {
		if tr != nil {
			_ = tr.Close()
		}
		return
	}
	reg.endOpenToolSpans(r)
	st := trace.StatusOK
	if runErr != nil || status == StatusError {
		st = trace.StatusError
	}
	attrs := []trace.Attr{trace.StringAttr("run.status", string(status))}
	if r.stopReason != "" {
		attrs = append(attrs, trace.StringAttr("run.stop_reason", r.stopReason))
	}
	if runErr != nil {
		span.End(st, runErr, attrs...)
	} else {
		span.End(st, nil, attrs...)
	}
	_ = tr.Close()
}

func (reg *Registry) startSpan(r *run, name string, attrs ...trace.Attr) (context.Context, trace.Span) {
	tr := r.tracer
	if tr == nil {
		return trace.Nop().Start(context.Background(), name, attrs...)
	}
	parent := r.traceCtx
	if parent == nil {
		parent = context.Background()
	}
	return tr.Start(parent, name, attrs...)
}

func (reg *Registry) startSpanFrom(ctx context.Context, r *run, name string, attrs ...trace.Attr) (context.Context, trace.Span) {
	tr := r.tracer
	if tr == nil {
		return trace.Nop().Start(ctx, name, attrs...)
	}
	if ctx == nil {
		ctx = r.traceCtx
	}
	if ctx == nil {
		ctx = context.Background()
	}
	return tr.Start(ctx, name, attrs...)
}

func sanitizeTraceRunID(runID string) string {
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

func (reg *Registry) noteToolSpanLocked(r *run, e Event) (endSpan trace.Span, endStatus trace.Status, endErr error) {
	tr := r.tracer
	if tr == nil || !tr.Enabled() || e.Type != taskrunner.EventTypeToolCall || e.ToolCallID == "" {
		return nil, "", nil
	}
	if r.toolSpans == nil {
		r.toolSpans = make(map[string]trace.Span)
	}
	switch e.ToolStatus {
	case taskrunner.ToolStatusSuccess, taskrunner.ToolStatusFailure:
		s, ok := r.toolSpans[e.ToolCallID]
		if !ok || s == nil {
			return nil, "", nil
		}
		delete(r.toolSpans, e.ToolCallID)
		if e.ToolStatus == taskrunner.ToolStatusFailure {
			return s, trace.StatusError, errors.New("tool failed")
		}
		return s, trace.StatusOK, nil
	default:
		if _, exists := r.toolSpans[e.ToolCallID]; exists {
			return nil, "", nil
		}
		parent := r.traceCtx
		if parent == nil {
			parent = context.Background()
		}
		_, s := tr.Start(parent, "tool.call",
			trace.StringAttr("tool.name", e.ToolName),
			trace.StringAttr("tool.id", e.ToolCallID),
			trace.StringAttr("provider", string(r.provider)),
		)
		r.toolSpans[e.ToolCallID] = s
		return nil, "", nil
	}
}

func (reg *Registry) endOpenToolSpans(r *run) {
	r.mu.Lock()
	spans := r.toolSpans
	r.toolSpans = nil
	r.mu.Unlock()
	for _, s := range spans {
		if s != nil {
			s.End(trace.StatusError, errors.New("run ended before tool completed"))
		}
	}
}
