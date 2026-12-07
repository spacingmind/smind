package trace

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"time"
)

// TraceIDFromRunID derives a stable trace id from a run id. It is deterministic
// so the trace id can be shown and looked up without storing a new column.
func TraceIDFromRunID(runID string) string {
	sum := sha256.Sum256([]byte(runID))
	return hex.EncodeToString(sum[:16]) // 32 hex chars
}

func newSpanID() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

// Status is the end status of a span.
type Status string

const (
	StatusUnset Status = ""
	StatusOK    Status = "ok"
	StatusError Status = "error"
)

// Attr is a span attribute. Value must be a JSON-safe scalar (string, bool,
// int/int64/float64) or nil; secrets and prompt text must not be recorded
// unless the caller has explicitly opted in.
type Attr struct {
	Key   string
	Value any
}

func StringAttr(key, value string) Attr          { return Attr{Key: key, Value: value} }
func IntAttr(key string, value int) Attr         { return Attr{Key: key, Value: int64(value)} }
func Int64Attr(key string, value int64) Attr     { return Attr{Key: key, Value: value} }
func BoolAttr(key string, value bool) Attr       { return Attr{Key: key, Value: value} }
func Float64Attr(key string, value float64) Attr { return Attr{Key: key, Value: value} }

// Span is one traced operation. End must be called exactly once.
type Span interface {
	End(status Status, err error, attrs ...Attr)
	// SpanContext returns the span's trace/span ids. Nop spans return empty ids.
	SpanContext() SpanContext
}

type SpanContext struct {
	TraceID string
	SpanID  string
}

func (c SpanContext) IsValid() bool { return c.TraceID != "" && c.SpanID != "" }

// Tracer creates spans. Implementations must be safe for concurrent use.
type Tracer interface {
	Start(ctx context.Context, name string, attrs ...Attr) (context.Context, Span)
	// Enabled reports whether spans are recorded.
	Enabled() bool
	// Close flushes and releases resources. It is safe to call multiple times.
	Close() error
}

type contextKey struct{}

// SpanFromContext returns the current span, or a no-op span when none.
func SpanFromContext(ctx context.Context) Span {
	if ctx == nil {
		return nopSpanInst
	}
	if s, ok := ctx.Value(contextKey{}).(Span); ok && s != nil {
		return s
	}
	return nopSpanInst
}

// ContextWithSpan stores s as the current span.
func ContextWithSpan(ctx context.Context, s Span) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithValue(ctx, contextKey{}, s)
}

// TraceIDFromContext returns the active trace id, or "".
func TraceIDFromContext(ctx context.Context) string {
	sc := SpanFromContext(ctx).SpanContext()
	return sc.TraceID
}

type nopTracer struct{}
type nopSpan struct{}

var nopSpanInst Span = &nopSpan{}

// Nop returns a tracer that records nothing and allocates no spans.
func Nop() Tracer { return nopTracer{} }

func (nopTracer) Start(ctx context.Context, name string, attrs ...Attr) (context.Context, Span) {
	return ctx, nopSpanInst
}
func (nopTracer) Enabled() bool { return false }
func (nopTracer) Close() error  { return nil }

func (*nopSpan) End(Status, error, ...Attr) {}
func (*nopSpan) SpanContext() SpanContext   { return SpanContext{} }

// spanRecord is the internal mutable span used by the file/OTLP tracer.
type spanRecord struct {
	tracer   *recordingTracer
	name     string
	ctx      SpanContext
	parentID string
	start    time.Time
	attrs    []Attr
}

func (s *spanRecord) SpanContext() SpanContext { return s.ctx }

func (s *spanRecord) End(status Status, err error, attrs ...Attr) {
	if s == nil || s.tracer == nil {
		return
	}
	end := time.Now()
	all := make([]Attr, 0, len(s.attrs)+len(attrs)+2)
	all = append(all, s.attrs...)
	all = append(all, attrs...)
	if err != nil {
		if status == StatusUnset {
			status = StatusError
		}
		all = append(all, StringAttr("error", err.Error()))
	}
	if status == StatusUnset {
		status = StatusOK
	}
	s.tracer.export(spanData{
		TraceID:  s.ctx.TraceID,
		SpanID:   s.ctx.SpanID,
		ParentID: s.parentID,
		Name:     s.name,
		Start:    s.start,
		End:      end,
		Status:   status,
		Attrs:    all,
	})
}

type spanData struct {
	TraceID  string
	SpanID   string
	ParentID string
	Name     string
	Start    time.Time
	End      time.Time
	Status   Status
	Attrs    []Attr
}
