package wsapi

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func heavyConn(t *testing.T, limit int, hs map[string]handlerFunc) *pipeTransport {
	t.Helper()
	client, server := newPipeTransportPair()
	c := newConn(server, hs)
	c.heavyLimit = limit
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	go c.serve(ctx)
	t.Cleanup(func() { client.Close() })
	return client
}

func sendAll(t *testing.T, client *pipeTransport, n int, method string, params func(i int) any) {
	t.Helper()
	for i := 0; i < n; i++ {
		data, _ := json.Marshal(envelope{ID: fmt.Sprint(i), Method: method, Params: marshalOrNull(params(i))})
		if err := client.Send(data); err != nil {
			t.Fatal(err)
		}
	}
	for i := 0; i < n; i++ {
		if _, err := client.Receive(); err != nil {
			t.Fatalf("receive %d: %v", i, err)
		}
	}
}

// 200 distinct concurrent heavy reads run at most K at once.
func TestWsapi_PerConnHeavyReadsCapped(t *testing.T) {
	var cur, peak atomic.Int32
	hs := map[string]handlerFunc{
		"task.fileDiff": func(context.Context, *requestContext, json.RawMessage) (any, error) {
			n := cur.Add(1)
			for {
				p := peak.Load()
				if n <= p || peak.CompareAndSwap(p, n) {
					break
				}
			}
			time.Sleep(2 * time.Millisecond) // sleep-ok: holds the handler open so concurrency overlaps
			cur.Add(-1)
			return "ok", nil
		},
	}
	client := heavyConn(t, 4, hs)
	sendAll(t, client, 200, "task.fileDiff", func(i int) any { return map[string]any{"path": fmt.Sprint(i)} })
	if p := peak.Load(); p > 4 || p < 1 {
		t.Fatalf("peak concurrent heavy reads = %d, want 1..4", p)
	}
}

// Identical (method, params) requests in flight share one computation.
func TestWsapi_IdenticalRequestsCoalesce(t *testing.T) {
	var runs atomic.Int32
	release := make(chan struct{})
	var once sync.Once
	hs := map[string]handlerFunc{
		"task.fileDiff": func(context.Context, *requestContext, json.RawMessage) (any, error) {
			runs.Add(1)
			<-release
			return "ok", nil
		},
	}
	client := heavyConn(t, 4, hs)
	go func() {
		time.Sleep(300 * time.Millisecond) // sleep-ok: lets all 20 requests join before release
		once.Do(func() { close(release) })
	}()
	sendAll(t, client, 20, "task.fileDiff", func(int) any { return map[string]any{"path": "same"} })
	if n := runs.Load(); n != 1 {
		t.Fatalf("handler ran %d times for 20 identical requests, want 1", n)
	}
}
