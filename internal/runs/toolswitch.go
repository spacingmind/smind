package runs

import (
	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/toolsets"
)

// SetToolSwitch wires the optional tool sets (internal/toolsets): on reports
// whether the set with that id is on now.
func (reg *Registry) SetToolSwitch(on func(id string) bool) { reg.toolSwitch.Store(&on) }

// ToolOn reports whether an optional tool set is on. A registry nobody wired
// (a test, an embedded use) has every set on but those that lift a protection.
func (reg *Registry) ToolOn(id string) bool {
	if f := reg.toolSwitch.Load(); f != nil {
		return (*f)(id)
	}
	s, _ := toolsets.Lookup(id)
	return !s.Loosens
}

// MayAutoApprove reports whether a run source may pick a permission mode that
// approves tool calls by itself (ADR-0019 decision 6): a human always, an agent
// or orchestrator while the full-auto set is on, and any other source (a plugin,
// a paired host, an automation) never.
func (reg *Registry) MayAutoApprove(source string) bool {
	switch source {
	case store.ChatQueueSourceHuman:
		return true
	case store.ChatQueueSourceAgent, store.ChatQueueSourceOrchestrator:
		return reg.ToolOn(toolsets.FullAuto)
	}
	return false
}
