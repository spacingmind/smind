package wsapi

import (
	"context"
	"sync"
	"time"

	"github.com/spacingmind/smind/internal/crash"
	"github.com/spacingmind/smind/internal/plugins"
	"github.com/spacingmind/smind/internal/providers"
	"github.com/spacingmind/smind/internal/runs"
	"github.com/spacingmind/smind/internal/store"
)

// TopicPluginUpdated is published whenever a plugin's state changed: an
// install, enable, disable, remove, update or reload, or a flip of the global
// plugins.enabled switch. Payload {id, globalEnabled}; id is "" for a switch
// flip. Clients refetch plugin.list, mcp.list, profile.list and skill.list.
const TopicPluginUpdated = "plugin.updated"

// pluginUpdatedPayload is the payload of plugin.updated events.
type pluginUpdatedPayload struct {
	ID            string `json:"id"`
	GlobalEnabled bool   `json:"globalEnabled"`
}

// TopicPluginEvent is published when a plugin process asks clients to
// refetch a panel through its native ui.refresh (ADR-0042 section 5 / plan
// D4). Payload {pluginId, kind, panelId?}; kind is "refresh" in v1. The
// payload carries no view data: clients refetch through plugin.view. It is
// a client topic only -- a plugin would hear nothing but its own asks, so
// it is not in PluginEventTopics.
const TopicPluginEvent = "plugin.event"

// pluginEventPayload is the payload of plugin.event events.
type pluginEventPayload struct {
	PluginID string `json:"pluginId"`
	Kind     string `json:"kind"`
	PanelID  string `json:"panelId,omitempty"`
}

// pluginEvents turns a change in plugin state into the events clients already
// understand: mcpServer.created/deleted and profile.created/deleted for each
// owned row that appeared or vanished (so existing lists refetch), then one
// plugin.updated.
type pluginEvents struct {
	bus *eventBus
	mgr *plugins.Manager

	// providers is the registry whose plugin layer follows the active
	// plugins (Wave D); nil in tests that do not wire one.
	providers *providers.Registry
	// runs is the active runs registry, stopped when a plugin is disabled,
	// removed, or the global switch flips off (AD15).
	runs *runs.Registry
	// gate refreshes picker gates when plugin provider availability changes.
	gate *gateSource

	mu     sync.Mutex
	mcp    map[int64]store.McpServer
	prof   map[int64]store.AgentProfile
	global bool
}

func newPluginEvents(bus *eventBus, mgr *plugins.Manager) *pluginEvents {
	e := &pluginEvents{bus: bus, mgr: mgr}
	e.mcp, e.prof, e.global = e.snapshot()
	return e
}

func (e *pluginEvents) snapshot() (map[int64]store.McpServer, map[int64]store.AgentProfile, bool) {
	mcp, prof := map[int64]store.McpServer{}, map[int64]store.AgentProfile{}
	for _, m := range e.mgr.OwnedMcp() {
		mcp[m.ID] = m
	}
	for _, p := range e.mgr.OwnedProfiles() {
		prof[p.ID] = p
	}
	return mcp, prof, e.mgr.GlobalEnabled()
}

// changed publishes the diff since the last call and plugin.updated for id.
func (e *pluginEvents) changed(id string) {
	e.mu.Lock()
	oldMcp, oldProf := e.mcp, e.prof
	e.mcp, e.prof, e.global = e.snapshot()
	newMcp, newProf, global := e.mcp, e.prof, e.global
	e.mu.Unlock()

	for mid, m := range newMcp {
		switch old, ok := oldMcp[mid]; {
		case !ok:
			e.bus.Publish(Event{Topic: TopicMcpServerCreated, Payload: mcpServerCreatedPayload{Server: mcpServerResultFrom(m)}})
		case !old.UpdatedAt.Equal(m.UpdatedAt):
			e.bus.Publish(Event{Topic: TopicMcpServerUpdated, Payload: mcpServerUpdatedPayload{Server: mcpServerResultFrom(m)}})
		}
	}
	for mid := range oldMcp {
		if _, ok := newMcp[mid]; !ok {
			e.bus.Publish(Event{Topic: TopicMcpServerDeleted, Payload: mcpServerDeletedPayload{ID: mid}})
		}
	}
	for pid, p := range newProf {
		switch old, ok := oldProf[pid]; {
		case !ok:
			e.bus.Publish(Event{Topic: TopicProfileCreated, Payload: profileCreatedPayload{Profile: p}})
		case !old.UpdatedAt.Equal(p.UpdatedAt):
			e.bus.Publish(Event{Topic: TopicProfileUpdated, Payload: profileUpdatedPayload{Profile: p}})
		}
	}
	for pid := range oldProf {
		if _, ok := newProf[pid]; !ok {
			e.bus.Publish(Event{Topic: TopicProfileDeleted, Payload: profileDeletedPayload{ID: pid}})
		}
	}
	e.syncProviders()
	e.bus.Publish(Event{Topic: TopicPluginUpdated, Payload: pluginUpdatedPayload{ID: id, GlobalEnabled: global}})
}

// syncProviders makes the registry's plugin layer match the active plugins
// and tells clients when it changed (provider.updated, id "": refetch).
func (e *pluginEvents) syncProviders() {
	if e.providers == nil {
		return
	}
	changed := e.mgr.SyncProviders(e.providers)
	if e.gate != nil {
		if changed {
			e.gate.seed()
		} else {
			e.gate.notifyIfChanged()
		}
	}
	if changed {
		e.bus.Publish(Event{Topic: TopicProviderUpdated, Payload: providerUpdatedPayload{}})
	}
}

// stopRuns terminates any active runs using pluginID's providers (or every
// plugin provider when pluginID == "").
func (e *pluginEvents) stopRuns(pluginID, reason string) {
	if e == nil || e.runs == nil {
		return
	}
	e.runs.StopForPlugin(pluginID, reason)
}

// watch notices a flip of plugins.enabled (a config.yaml edit has no daemon
// hook) and announces it like any plugin change. It stops with ctx.
func (e *pluginEvents) watch(ctx context.Context, every time.Duration) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			e.mu.Lock()
			flipped := e.mgr.GlobalEnabled() != e.global
			e.mu.Unlock()
			if flipped {
				e.mgr.SyncHost() // processes stop when the switch goes off and start when it goes on
				if !e.mgr.GlobalEnabled() {
					e.syncProviders()
					e.stopRuns("", "disabled (plugins.enabled off)")
				}
				e.changed("")
			}
		}
	}
}

// WatchPlugins starts the global-switch watcher; the returned func stops it.
func (a *API) WatchPlugins(ctx context.Context) func() {
	if a.pluginEvents == nil {
		return func() {}
	}
	ctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	crash.GoFatal("wsapi.pluginWatch", func() { defer close(done); a.pluginEvents.watch(ctx, 2*time.Second) })
	return func() { cancel(); <-done }
}
