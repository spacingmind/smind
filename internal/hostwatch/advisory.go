package hostwatch

import (
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"
)

// AdvisoryRepeat is the minimum gap between two advisories to the same chat
// unless the severity increases (#1460).
const AdvisoryRepeat = 5 * time.Minute

// advisoryRetention is how long an advisory stays listed (and rate-limit
// state is remembered) after it was raised.
const advisoryRetention = time.Hour

// Level is the host-pressure severity. Higher is worse.
type Level int

const (
	LevelOK   Level = iota // no threshold crossed
	LevelWarn              // a threshold is crossed
	LevelRed               // a threshold is crossed by a wide margin
)

func (l Level) String() string {
	switch l {
	case LevelWarn:
		return "warn"
	case LevelRed:
		return "red"
	}
	return "ok"
}

// Reading is what the advisory evaluator needs from one host sample. A field
// whose *Known flag is false is not measured and never trips a threshold.
type Reading struct {
	Load1        float64
	LogicalCPU   int
	LoadKnown    bool
	FreeGB       float64 // smallest free space over the workspace volumes
	FreePct      float64
	FreeKnown    bool
	DiskTps      float64
	DiskTpsKnown bool
}

// AdvisoryThresholds are the recorded #1451 thresholds. A zero value disables
// that check; negatives are rejected by the config layer, not here.
type AdvisoryThresholds struct {
	Load1Multiplier  float64 // load1 > Load1Multiplier x logical CPUs
	SustainedSamples int     // consecutive samples a load or disk-tps breach must last
	FreeSpaceMinGB   float64
	FreeSpaceMinPct  float64
	DiskTpsMax       float64
}

// ChatRef names one live chat of a running task.
type ChatRef struct {
	TaskID int64
	ChatID int64
}

// Advisory is one advisory raised for one chat. It is data only: it changes no
// run state and is read back by the inbox.
type Advisory struct {
	TaskID  int64
	ChatID  int64
	Level   Level
	Summary string
	At      time.Time
}

// Advisor evaluates host readings against the thresholds and raises rate
// limited advisories for the chats of running tasks. It never blocks a tool
// call, stops a run or starts one: its only output is the Advisory list. Safe
// for concurrent use.
type Advisor struct {
	th    AdvisoryThresholds
	chats func() []ChatRef
	now   func() time.Time

	mu        sync.Mutex
	loadRun   int
	tpsRun    int
	lastLevel Level
	last      map[int64]Advisory // chat id -> newest advisory
	onRaise   func()
}

// SetOnRaise installs a hook called (outside the lock) after Observe raised at
// least one advisory; the daemon pokes the inbox with it.
func (a *Advisor) SetOnRaise(f func()) {
	a.mu.Lock()
	a.onRaise = f
	a.mu.Unlock()
}

// NewAdvisor returns an Advisor. chats lists the live chats of running tasks
// (nil: none). now defaults to time.Now.
func NewAdvisor(th AdvisoryThresholds, chats func() []ChatRef, now func() time.Time) *Advisor {
	if now == nil {
		now = time.Now
	}
	if th.SustainedSamples < 1 {
		th.SustainedSamples = 1
	}
	return &Advisor{th: th, chats: chats, now: now, last: map[int64]Advisory{}}
}

// Evaluate folds one reading into the sustained-sample counters and returns the
// level and the human reasons behind it.
func (a *Advisor) Evaluate(r Reading) (Level, []string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	level := LevelOK
	var reasons []string
	raise := func(l Level, why string) {
		if l > level {
			level = l
		}
		reasons = append(reasons, why)
	}

	loadMax := a.th.Load1Multiplier * float64(r.LogicalCPU)
	if a.th.Load1Multiplier > 0 && r.LoadKnown && r.LogicalCPU > 0 && r.Load1 > loadMax {
		a.loadRun++
	} else {
		a.loadRun = 0
	}
	if a.loadRun >= a.th.SustainedSamples {
		l := LevelWarn
		if r.Load1 > 2*loadMax {
			l = LevelRed
		}
		raise(l, fmt.Sprintf("load %.1f on %d CPUs", r.Load1, r.LogicalCPU))
	}

	if r.FreeKnown {
		gbLow := a.th.FreeSpaceMinGB > 0 && r.FreeGB < a.th.FreeSpaceMinGB
		pctLow := a.th.FreeSpaceMinPct > 0 && r.FreePct < a.th.FreeSpaceMinPct
		if gbLow || pctLow {
			l := LevelWarn
			if (gbLow && r.FreeGB < a.th.FreeSpaceMinGB/2) || (pctLow && r.FreePct < a.th.FreeSpaceMinPct/2) {
				l = LevelRed
			}
			raise(l, fmt.Sprintf("free space %.1f GB (%.1f%%)", r.FreeGB, r.FreePct))
		}
	}

	if a.th.DiskTpsMax > 0 && r.DiskTpsKnown && r.DiskTps > a.th.DiskTpsMax {
		a.tpsRun++
	} else {
		a.tpsRun = 0
	}
	if a.tpsRun >= a.th.SustainedSamples {
		l := LevelWarn
		if r.DiskTps > 2*a.th.DiskTpsMax {
			l = LevelRed
		}
		raise(l, fmt.Sprintf("disk %.0f tps", r.DiskTps))
	}
	return level, reasons
}

// Observe evaluates one reading and raises an advisory for each live chat the
// rate limit allows. It returns how many advisories it raised.
func (a *Advisor) Observe(r Reading) int {
	raised, hook := a.observe(r)
	if raised > 0 && hook != nil {
		hook()
	}
	return raised
}

func (a *Advisor) observe(r Reading) (int, func()) {
	level, reasons := a.Evaluate(r)
	now := a.now()
	a.mu.Lock()
	defer a.mu.Unlock()
	a.lastLevel = level
	for id, adv := range a.last {
		if now.Sub(adv.At) > advisoryRetention {
			delete(a.last, id)
		}
	}
	if level == LevelOK || a.chats == nil {
		return 0, nil
	}
	summary := "Host under pressure (" + level.String() + "): " + strings.Join(reasons, "; ") +
		". Avoid heavy parallel builds and test runs until it clears."
	raised := 0
	for _, c := range a.chats() {
		if prev, ok := a.last[c.ChatID]; ok && now.Sub(prev.At) < AdvisoryRepeat && level <= prev.Level {
			continue
		}
		a.last[c.ChatID] = Advisory{TaskID: c.TaskID, ChatID: c.ChatID, Level: level, Summary: summary, At: now}
		raised++
	}
	return raised, a.onRaise
}

// Level is the severity of the latest observed reading.
func (a *Advisor) Level() Level {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.lastLevel
}

// Advisories lists the advisories still within retention, oldest first.
func (a *Advisor) Advisories() []Advisory {
	now := a.now()
	a.mu.Lock()
	defer a.mu.Unlock()
	out := make([]Advisory, 0, len(a.last))
	for _, adv := range a.last {
		if now.Sub(adv.At) <= advisoryRetention {
			out = append(out, adv)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ChatID < out[j].ChatID })
	return out
}
