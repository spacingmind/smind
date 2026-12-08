package wsapi

import (
	"context"
	"log"

	"github.com/spacingmind/smind/internal/connectivity"
	"github.com/spacingmind/smind/internal/crash"
)

// TopicConnectivityDown carries one provider-host outage notice
// (connectivityDownPayload): the host has been down past the notice window.
// The push notifier taps it; clients may subscribe but normally read the
// state from run.health instead.
const TopicConnectivityDown = "connectivity.down"

// connectivityDownPayload is the payload of TopicConnectivityDown. Ids and
// the instant only: the raw provider error text never leaves the daemon.
type connectivityDownPayload struct {
	Host     string `json:"host"`
	Provider string `json:"provider,omitempty"`
	Since    int64  `json:"since"` // unix seconds
}

// StartConnectivityProbes starts the daemon's connectivity probe loop: while
// seat work is active it probes the provider hosts the tracker knows, backing
// off per host (connectivity.Prober). A probe that succeeds marks the host up,
// which releases the seat retries held for it; a host down past the notice
// window publishes TopicConnectivityDown once and pokes the inbox.
//
// probe is the reachability check (connectivity.ProbeDNS in production). It is
// called once per due host, never while no seat is active. Safe to call once;
// API.Close stops the loop.
func (a *API) StartConnectivityProbes(probe connectivity.ProbeFunc) {
	a.proberMu.Lock()
	defer a.proberMu.Unlock()
	if a.prober != nil || a.connectivity == nil {
		return
	}
	p := connectivity.NewProber(connectivity.ProberOptions{
		Tracker: a.connectivity,
		Probe:   probe,
		Active:  a.Runs.WorkActive,
		OnNotice: func(s connectivity.HostState) {
			a.bus.Publish(Event{Topic: TopicConnectivityDown, Payload: connectivityDownPayload{
				Host: s.Host, Provider: s.Provider, Since: s.Since.Unix(),
			}})
			if a.inbox != nil {
				a.inbox.Poke()
			}
		},
		Logf: log.Printf,
	})
	a.prober = p
	crash.GoFatal("wsapi.connectivityProbe", func() { p.Run(context.Background()) })
}

// StopConnectivityProbes stops the probe loop (API.Close calls it).
func (a *API) StopConnectivityProbes() {
	a.proberMu.Lock()
	p := a.prober
	a.prober = nil
	a.proberMu.Unlock()
	if p != nil {
		p.Stop()
	}
}

// connectivityHosts returns the tracker's snapshot for run.health and the
// footer popover.
func (a *API) connectivityHosts() []connectivity.HostState {
	if a.connectivity == nil {
		return nil
	}
	return a.connectivity.Snapshot()
}
