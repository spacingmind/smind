package runs

import "github.com/spacingmind/smind/internal/connectivity"

// RunHealth is a read-only snapshot of run/connectivity health.
type RunHealth struct {
	Connectivity []connectivity.HostState `json:"connectivity,omitempty"`
}

// RunHealth reports connectivity and run health signals.
func (reg *Registry) RunHealth() RunHealth {
	reg.mu.Lock()
	ct := reg.connectivity
	reg.mu.Unlock()
	h := RunHealth{}
	if ct != nil {
		h.Connectivity = ct.Snapshot()
	}
	return h
}
