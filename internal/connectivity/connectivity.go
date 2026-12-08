package connectivity

import (
	"sort"
	"sync"
	"time"
)

// State is the connectivity state of a provider host.
type State string

const (
	StateOK       State = "ok"
	StateDegraded State = "degraded"
	StateDown     State = "down"
)

// HostState is the daemon's view of one provider host.
type HostState struct {
	Host     string    `json:"host"`
	Provider string    `json:"provider,omitempty"`
	State    State     `json:"state"`
	Since    time.Time `json:"since,omitempty"`
	LastErr  string    `json:"lastErr,omitempty"`
}

// Tracker tracks connectivity per provider host. It is safe for concurrent use.
// It does no probing itself; callers report observed failures/successes (and a
// probe loop may call MarkUp/MarkDegraded/MarkDown).
type Tracker struct {
	mu    sync.Mutex
	hosts map[string]HostState
	now   func() time.Time

	onDown func(HostState)
	onUp   func(HostState)
}

// New returns an empty Tracker.
func New() *Tracker {
	return &Tracker{hosts: map[string]HostState{}, now: time.Now}
}

// SetNow overrides the clock (tests).
func (t *Tracker) SetNow(now func() time.Time) {
	t.mu.Lock()
	t.now = now
	t.mu.Unlock()
}

// OnDown registers a callback invoked when a host transitions to down.
func (t *Tracker) OnDown(fn func(HostState)) { t.mu.Lock(); t.onDown = fn; t.mu.Unlock() }

// OnUp registers a callback invoked when a host transitions to ok.
func (t *Tracker) OnUp(fn func(HostState)) { t.mu.Lock(); t.onUp = fn; t.mu.Unlock() }

// MarkDown records a network failure for host/provider. It reports whether this
// call transitioned the host into the down state.
func (t *Tracker) MarkDown(host, provider, err string) (HostState, bool) {
	if host == "" {
		return HostState{}, false
	}
	t.mu.Lock()
	now := t.now()
	st, ok := t.hosts[host]
	if !ok || st.State != StateDown {
		st = HostState{Host: host, Provider: provider, State: StateDown, Since: now, LastErr: err}
		t.hosts[host] = st
		cb := t.onDown
		t.mu.Unlock()
		if cb != nil {
			cb(st)
		}
		return st, true
	}
	st.LastErr = err
	if provider != "" {
		st.Provider = provider
	}
	t.hosts[host] = st
	t.mu.Unlock()
	return st, false
}

// MarkDegraded records a first, not yet sustained failure for host/provider: the
// host answered nothing but is not declared down yet. It reports whether this
// call transitioned the host into the degraded state.
func (t *Tracker) MarkDegraded(host, provider, err string) (HostState, bool) {
	if host == "" {
		return HostState{}, false
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	now := t.now()
	st, ok := t.hosts[host]
	if ok && (st.State == StateDown || st.State == StateDegraded) {
		st.LastErr = err
		if provider != "" {
			st.Provider = provider
		}
		t.hosts[host] = st
		return st, false
	}
	st = HostState{Host: host, Provider: provider, State: StateDegraded, Since: now, LastErr: err}
	t.hosts[host] = st
	return st, true
}

// MarkUp records that host is reachable again. It reports whether the host was
// not ok before.
func (t *Tracker) MarkUp(host string) (HostState, bool) {
	if host == "" {
		return HostState{}, false
	}
	t.mu.Lock()
	st, ok := t.hosts[host]
	if !ok || st.State == StateOK {
		t.mu.Unlock()
		return HostState{}, false
	}
	st.State = StateOK
	st.LastErr = ""
	st.Since = t.now()
	t.hosts[host] = st
	cb := t.onUp
	t.mu.Unlock()
	if cb != nil {
		cb(st)
	}
	return st, true
}

// Snapshot returns all known host states, sorted by host.
func (t *Tracker) Snapshot() []HostState {
	t.mu.Lock()
	defer t.mu.Unlock()
	out := make([]HostState, 0, len(t.hosts))
	for _, s := range t.hosts {
		out = append(out, s)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Host < out[j].Host })
	return out
}

// Down returns hosts currently down, sorted by host.
func (t *Tracker) Down() []HostState {
	t.mu.Lock()
	defer t.mu.Unlock()
	var out []HostState
	for _, s := range t.hosts {
		if s.State == StateDown {
			out = append(out, s)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Host < out[j].Host })
	return out
}

// IsDown reports whether host is currently marked down.
func (t *Tracker) IsDown(host string) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	s, ok := t.hosts[host]
	return ok && s.State == StateDown
}
