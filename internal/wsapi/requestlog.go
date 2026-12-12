package wsapi

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	"github.com/spacingmind/smind/internal/config"
	"github.com/spacingmind/smind/internal/crash"
	"github.com/spacingmind/smind/internal/logging"
)

const (
	requestLogDir      = "logs"
	requestLogFile     = "wsapi-requests.jsonl"
	requestLogMaxSize  = 10 << 20 // 10 MB
	requestLogMaxFiles = 3
	requestLogQueue    = 256
)

// RequestLogLine is one wsapi dispatch record. It intentionally carries no
// params, no results, and no payload bytes.
type RequestLogLine struct {
	Time       string `json:"time"`
	Method     string `json:"method"`
	DurationMS int64  `json:"duration_ms"`
	Outcome    string `json:"outcome"`
	RunID      string `json:"run_id,omitempty"`
}

// RequestLog writes one JSON line per wsapi dispatch to a bounded rotating
// file. Writes go through a buffered channel drained by a single goroutine so a
// slow or broken disk never slows dispatch. A full buffer drops the line and
// counts the drop.
type RequestLog struct {
	mu     sync.RWMutex
	closed bool
	ch     chan []byte
	out    io.WriteCloser
	drops  atomic.Int64
	wg     sync.WaitGroup
	once   sync.Once
}

// NewRequestLog opens $SMIND_HOME/logs/wsapi-requests.jsonl for append. The
// caller must call Close to flush and stop the writer goroutine.
func NewRequestLog() (*RequestLog, error) {
	return NewRequestLogAt(filepath.Join(config.Dir(), requestLogDir, requestLogFile), requestLogMaxSize, requestLogMaxFiles)
}

// NewRequestLogAt opens path as a bounded rotating request log. It creates the
// parent directory when needed.
func NewRequestLogAt(path string, maxSize int64, maxFiles int) (*RequestLog, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	out, err := logging.OpenRotating(path, maxSize, maxFiles)
	if err != nil {
		return nil, err
	}
	return newRequestLogWriter(out, requestLogQueue), nil
}

func newRequestLogWriter(out io.WriteCloser, queueSize int) *RequestLog {
	if queueSize < 1 {
		queueSize = 1
	}
	l := &RequestLog{
		ch:  make(chan []byte, queueSize),
		out: out,
	}
	l.wg.Add(1)
	crash.Go("wsapi.requestLog", l.run)
	return l
}

// Log enqueues line for writing. It never blocks: if the buffer is full the
// line is dropped and counted.
func (l *RequestLog) Log(line RequestLogLine) {
	if l == nil {
		return
	}
	b, err := json.Marshal(line)
	if err != nil {
		l.drops.Add(1)
		return
	}
	b = append(b, '\n')
	l.mu.RLock()
	defer l.mu.RUnlock()
	if l.closed {
		l.drops.Add(1)
		return
	}
	select {
	case l.ch <- b:
	default:
		l.drops.Add(1)
	}
}

// Drops returns the number of lines dropped because the buffer was full or the
// logger was closed.
func (l *RequestLog) Drops() int64 {
	if l == nil {
		return 0
	}
	return l.drops.Load()
}

// Close flushes queued lines and stops the writer goroutine.
func (l *RequestLog) Close() error {
	if l == nil {
		return nil
	}
	var err error
	l.once.Do(func() {
		l.mu.Lock()
		l.closed = true
		close(l.ch)
		l.mu.Unlock()
		l.wg.Wait()
		err = l.out.Close()
	})
	return err
}

func (l *RequestLog) run() {
	defer l.wg.Done()
	for b := range l.ch {
		_, _ = l.out.Write(b)
	}
}

// RequestLogPath returns the active request log file path.
func RequestLogPath() string {
	return filepath.Join(config.Dir(), requestLogDir, requestLogFile)
}

// logDispatch is a small helper used by conn.dispatch. It is a no-op when l is nil.
func (l *RequestLog) logDispatch(method string, start time.Time, outcome string, runID string) {
	if l == nil {
		return
	}
	l.Log(RequestLogLine{
		Time:       start.UTC().Format(time.RFC3339Nano),
		Method:     method,
		DurationMS: time.Since(start).Milliseconds(),
		Outcome:    outcome,
		RunID:      runID,
	})
}
