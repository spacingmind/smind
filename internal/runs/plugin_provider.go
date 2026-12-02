package runs

import (
	"fmt"
	"strings"
	"time"

	"github.com/spacingmind/smind/internal/taskrunner"
)

const providerUnavailableCode = "provider_unavailable"

// ProviderUnavailableError refuses a send to a plugin-contributed provider
// ("<plugin>/<provider>") that is not currently active (AD14). Every caller,
// including humans, is refused before any run row, chat bind, or queue item
// is created.
type ProviderUnavailableError struct {
	Provider string
	Plugin   string
	// State is "disabled", "global_off", "removed", or "invalid".
	State string
}

// RPCCode returns the typed wire error code.
func (e *ProviderUnavailableError) RPCCode() string { return providerUnavailableCode }

// RPCData returns the structured error payload.
func (e *ProviderUnavailableError) RPCData() any {
	return map[string]string{
		"provider": e.Provider,
		"plugin":   e.Plugin,
		"state":    e.State,
	}
}

func (e *ProviderUnavailableError) Error() string {
	return fmt.Sprintf("runs: start: provider %s from plugin %s is unavailable (%s)", e.Provider, e.Plugin, e.State)
}

// SetPluginProviderState attaches the callback that classifies why a missing
// "<plugin>/<provider>" id is unavailable ("disabled", "global_off", "removed",
// "invalid").
func (reg *Registry) SetPluginProviderState(fn func(providerID string) (pluginID, state string, ok bool)) {
	reg.mu.Lock()
	reg.pluginProviderStateFn = fn
	reg.mu.Unlock()
}

// checkPluginProviderAvailable returns a typed *ProviderUnavailableError when
// provider is a slash-namespaced plugin provider id not currently registered in
// runner's active catalog.
func (reg *Registry) checkPluginProviderAvailable(runner *taskrunner.Runner, provider taskrunner.Provider) error {
	id := string(provider)
	if !strings.Contains(id, "/") {
		return nil
	}
	if runner != nil {
		if _, ok := runner.ProviderCatalogFor(provider); ok {
			return nil
		}
	}
	reg.mu.Lock()
	fn := reg.pluginProviderStateFn
	reg.mu.Unlock()
	pluginID, _, _ := strings.Cut(id, "/")
	state := "removed"
	if fn != nil {
		if p, st, ok := fn(id); ok {
			pluginID, state = p, st
		}
	}
	return &ProviderUnavailableError{Provider: id, Plugin: pluginID, State: state}
}

// StopForPlugin cancels every currently running run whose provider belongs to
// pluginID (or any plugin provider when pluginID == "", e.g. when the global
// plugins.enabled switch flips off), ends each run as cli_exited with a visible
// session note naming the plugin, and waits (bounded) for their child process
// groups to exit.
func (reg *Registry) StopForPlugin(pluginID, reason string) int {
	if reg == nil {
		return 0
	}
	reg.mu.Lock()
	var targets []*run
	for _, r := range reg.runs {
		pid := string(r.provider)
		owner, _, hasSlash := strings.Cut(pid, "/")
		if !hasSlash {
			continue
		}
		if pluginID != "" && owner != pluginID {
			continue
		}
		r.mu.Lock()
		isRunning := r.status == StatusRunning
		if isRunning {
			r.pluginStoppedNote = fmt.Sprintf("stopped because plugin %s was %s", owner, reason)
			for id := range r.pendingPermissions {
				delete(r.pendingPermissions, id)
			}
			for id := range r.pendingQuestions {
				delete(r.pendingQuestions, id)
			}
		}
		cancel := r.cancel
		r.mu.Unlock()
		if isRunning {
			targets = append(targets, r)
			if cancel != nil {
				cancel()
			}
		}
	}
	reg.mu.Unlock()

	if len(targets) == 0 {
		return 0
	}
	timer := time.NewTimer(5 * time.Second)
	defer timer.Stop()
	for _, r := range targets {
		select {
		case <-r.closedCh:
		case <-timer.C:
			return len(targets)
		}
	}
	return len(targets)
}
