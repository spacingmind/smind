package store

import (
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// TestPerf_StateTransition is the perf box of #1230 (E0 event journal). It is
// skipped unless SMIND_PERF=1, so CI never runs it. It paces one state-only
// transition (UpdateRunStatus, plus a TaskStatus update every 4th tick) at
// SMIND_PERF_RATE tx/s for SMIND_PERF_SECONDS seconds on the real store
// configuration (file database, WAL, synchronous=NORMAL, busy_timeout, immediate
// transactions) while a background writer appends run events at 100/s and a
// reader polls, then prints p50/p99 and the SQLITE_BUSY count.
//
//	SMIND_PERF=1 SMIND_PERF_RATE=200 go test ./internal/store -run TestPerf_StateTransition -count=1 -v
func TestPerf_StateTransition(t *testing.T) {
	if os.Getenv("SMIND_PERF") != "1" {
		t.Skip("set SMIND_PERF=1 to run the transition perf box")
	}
	rate := envInt("SMIND_PERF_RATE", 200)
	secs := envInt("SMIND_PERF_SECONDS", 10)

	s := newTestStore(t)
	task := newTestTaskForRuns(t, s)
	const nRuns = 50
	for i := 0; i < nRuns; i++ {
		if _, err := s.CreateRun(Run{ID: fmt.Sprintf("perf-%d", i), TaskID: task.ID, Provider: "glm", Prompt: "p", Status: "running", StartedAt: time.Now().UTC()}); err != nil {
			t.Fatal(err)
		}
	}

	stop := make(chan struct{})
	var wg sync.WaitGroup
	var busy int64
	var busyMu sync.Mutex
	countBusy := func(err error) {
		if err != nil && (strings.Contains(err.Error(), "SQLITE_BUSY") || strings.Contains(err.Error(), "database is locked")) {
			busyMu.Lock()
			busy++
			busyMu.Unlock()
		}
	}
	wg.Add(2)
	go func() { // background event writer, 100/s
		defer wg.Done()
		tk := time.NewTicker(10 * time.Millisecond)
		defer tk.Stop()
		for seq := int64(0); ; seq++ {
			select {
			case <-stop:
				return
			case <-tk.C:
				_, err := s.AppendRunEvent("perf-0", seq, `{"type":0,"text":"x"}`)
				countBusy(err)
			}
		}
	}()
	go func() { // reader
		defer wg.Done()
		tk := time.NewTicker(20 * time.Millisecond)
		defer tk.Stop()
		for {
			select {
			case <-stop:
				return
			case <-tk.C:
				_, err := s.GetRun("perf-1")
				countBusy(err)
			}
		}
	}()

	lat := make([]time.Duration, 0, rate*secs)
	tk := time.NewTicker(time.Second / time.Duration(rate))
	defer tk.Stop()
	deadline := time.After(time.Duration(secs) * time.Second)
loop:
	for i := 0; ; i++ {
		select {
		case <-deadline:
			break loop
		case <-tk.C:
		}
		start := time.Now()
		var err error
		if i%4 == 3 {
			_, err = s.UpdateTaskStatus(task.ID, []string{"running", "created"}[(i/4)%2])
		} else {
			now := time.Now().UTC()
			_, err = s.UpdateRunStatus(fmt.Sprintf("perf-%d", i%nRuns), "running", &now, "", fmt.Sprintf("t%d", i))
		}
		lat = append(lat, time.Since(start))
		countBusy(err)
		if err != nil && !strings.Contains(err.Error(), "locked") {
			t.Fatalf("transition: %v", err)
		}
	}
	close(stop)
	wg.Wait()

	sort.Slice(lat, func(i, j int) bool { return lat[i] < lat[j] })
	q := func(p float64) time.Duration { return lat[int(float64(len(lat)-1)*p)] }
	t.Logf("PERF rate=%d/s n=%d p50=%v p99=%v max=%v busy=%d", rate, len(lat), q(0.50), q(0.99), lat[len(lat)-1], busy)
	if busy > 0 {
		t.Errorf("SQLITE_BUSY seen %d times", busy)
	}
}

func envInt(name string, def int) int {
	if v, err := strconv.Atoi(os.Getenv(name)); err == nil && v > 0 {
		return v
	}
	return def
}
