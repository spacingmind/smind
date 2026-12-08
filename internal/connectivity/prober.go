package connectivity

import (
	"context"
	"net"
	"sync"
	"time"
)

// ProbeFunc checks whether host is reachable; a nil error means it answered.
// It must honour ctx's deadline.
type ProbeFunc func(ctx context.Context, host string) error

// Defaults for the probe loop. Deliberately tiny: a few hosts, one cheap check
// each, and nothing at all while no seat is active.
const (
	DefaultProbeInterval = 15 * time.Second
	DefaultProbeTimeout  = 5 * time.Second
	DefaultBackoffBase   = 15 * time.Second
	DefaultBackoffMax    = 5 * time.Minute
	// DefaultOKRefresh is how often a healthy host is re-checked while work is
	// active, so an outage is noticed before a run fails on it.
	DefaultOKRefresh = 5 * time.Minute
	// DefaultNoticeAfter is how long a host must stay down before a notice is
	// sent (the issue's "after N minutes"; the inbox item uses the same grace).
	DefaultNoticeAfter = 5 * time.Minute
)

// ProberOptions configures a Prober. Zero duration fields take the defaults
// above; Probe and Tracker are required.
type ProberOptions struct {
	Tracker *Tracker
	Probe   ProbeFunc
	// Active gates every probe and notice: nil means always active. The daemon
	// passes a check for live seat work so an idle daemon never probes.
	Active func() bool
	// OnNotice, when set, is called once per down period after NoticeAfter.
	OnNotice func(HostState)
	// Logf receives probe failures (default: discard).
	Logf func(format string, args ...any)
	// Now overrides the clock (tests).
	Now func() time.Time

	Interval     time.Duration
	ProbeTimeout time.Duration
	BackoffBase  time.Duration
	BackoffMax   time.Duration
	OKRefresh    time.Duration
	NoticeAfter  time.Duration
}

// Prober probes the tracker's known provider hosts on a per-host backoff while
// seat work is active. It is safe for concurrent use.
type Prober struct {
	tr       *Tracker
	probe    ProbeFunc
	active   func() bool
	onNotice func(HostState)
	logf     func(format string, args ...any)
	now      func() time.Time

	interval     time.Duration
	probeTimeout time.Duration
	backoffBase  time.Duration
	backoffMax   time.Duration
	okRefresh    time.Duration
	noticeAfter  time.Duration

	mu       sync.Mutex
	next     map[string]time.Time
	fails    map[string]int
	notified map[string]bool
	done     chan struct{}
	once     sync.Once
}

// NewProber returns a Prober for o.
func NewProber(o ProberOptions) *Prober {
	p := &Prober{
		tr: o.Tracker, probe: o.Probe, active: o.Active, onNotice: o.OnNotice, logf: o.Logf, now: o.Now,
		interval: o.Interval, probeTimeout: o.ProbeTimeout, backoffBase: o.BackoffBase,
		backoffMax: o.BackoffMax, okRefresh: o.OKRefresh, noticeAfter: o.NoticeAfter,
		next: map[string]time.Time{}, fails: map[string]int{}, notified: map[string]bool{},
		done: make(chan struct{}),
	}
	if p.logf == nil {
		p.logf = func(string, ...any) {}
	}
	if p.now == nil {
		p.now = time.Now
	}
	if p.interval <= 0 {
		p.interval = DefaultProbeInterval
	}
	if p.probeTimeout <= 0 {
		p.probeTimeout = DefaultProbeTimeout
	}
	if p.backoffBase <= 0 {
		p.backoffBase = DefaultBackoffBase
	}
	if p.backoffMax <= 0 {
		p.backoffMax = DefaultBackoffMax
	}
	if p.okRefresh <= 0 {
		p.okRefresh = DefaultOKRefresh
	}
	if p.noticeAfter <= 0 {
		p.noticeAfter = DefaultNoticeAfter
	}
	return p
}

// Run probes until ctx is cancelled or Stop is called.
func (p *Prober) Run(ctx context.Context) {
	t := time.NewTicker(p.interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-p.done:
			return
		case <-t.C:
			p.Tick(p.now())
		}
	}
}

// Stop ends Run. Idempotent and safe without Run.
func (p *Prober) Stop() {
	p.once.Do(func() { close(p.done) })
}

// backoff is the delay after n consecutive failures: base doubling, capped.
func (p *Prober) backoff(n int) time.Duration {
	if n < 1 {
		n = 1
	}
	if n > 20 {
		n = 20
	}
	d := p.backoffBase << (n - 1)
	if d > p.backoffMax || d <= 0 {
		return p.backoffMax
	}
	return d
}

// Tick runs one probe round at now: every due host is probed (only while
// Active), then down hosts past the notice window notify. Run calls it on each
// interval; it is exported for tests and for a caller that owns the schedule.
func (p *Prober) Tick(now time.Time) {
	hosts := p.tr.Snapshot()
	if len(hosts) == 0 {
		return
	}
	if p.active != nil && !p.active() {
		return
	}
	for _, h := range hosts {
		p.mu.Lock()
		due, ok := p.next[h.Host]
		fails := p.fails[h.Host]
		p.mu.Unlock()
		// A host that turned down or degraded outside the prober (a run
		// failure) is probed at once, not after its healthy refresh.
		dueNow := !ok || !now.Before(due) || (h.State != StateOK && fails == 0)
		if !dueNow {
			continue
		}
		err := p.probeHost(h.Host)
		p.mu.Lock()
		if err != nil {
			fails++
			p.fails[h.Host] = fails
			p.next[h.Host] = now.Add(p.backoff(fails))
		} else {
			p.fails[h.Host] = 0
			p.next[h.Host] = now.Add(p.okRefresh)
		}
		p.mu.Unlock()
		switch {
		case err == nil:
			p.tr.MarkUp(h.Host)
		case h.State == StateDown || fails >= 2:
			p.tr.MarkDown(h.Host, h.Provider, err.Error())
		default:
			p.tr.MarkDegraded(h.Host, h.Provider, err.Error())
		}
		if err != nil {
			p.logf("connectivity: probe %s failed: %v", h.Host, err)
		}
	}
	p.notice(now)
}

// probeHost runs one probe under the probe timeout.
func (p *Prober) probeHost(host string) error {
	ctx, cancel := context.WithTimeout(context.Background(), p.probeTimeout)
	defer cancel()
	return p.probe(ctx, host)
}

// notice calls OnNotice once per down period of each host, after the notice
// window. A recovered host's entry is dropped so a later outage notifies again.
func (p *Prober) notice(now time.Time) {
	if p.onNotice == nil {
		return
	}
	current := map[string]bool{}
	for _, h := range p.tr.Down() {
		key := h.Host + "@" + h.Since.UTC().Format(time.RFC3339Nano)
		current[key] = true
		p.mu.Lock()
		seen := p.notified[key]
		p.mu.Unlock()
		if seen || now.Sub(h.Since) < p.noticeAfter {
			continue
		}
		p.mu.Lock()
		p.notified[key] = true
		p.mu.Unlock()
		p.onNotice(h)
	}
	p.mu.Lock()
	for key := range p.notified {
		if !current[key] {
			delete(p.notified, key)
		}
	}
	p.mu.Unlock()
}

// ProbeDNS is the default probe: one DNS lookup of host. It is the cheapest
// signal that catches the outage class in #1387 (getaddrinfo ENOTFOUND), it
// needs no credential and no HTTP status, and it is safe for a host that does
// not serve :443. A run's own failure already records TLS/timeout classes.
func ProbeDNS(ctx context.Context, host string) error {
	_, err := net.DefaultResolver.LookupHost(ctx, host)
	return err
}
