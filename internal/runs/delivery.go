package runs

import (
	"context"
	"log/slog"
	"runtime/debug"

	"github.com/spacingmind/smind/internal/crash"
	"github.com/spacingmind/smind/internal/taskrunner"
)

// PluginSkillSource is what the run registry needs from the plugin system
// (ADR-0042): the text of an active plugin's skill for a profile that names
// it, and the read-only delivery of every active plugin skill to a run.
// Both follow the plugin state at call time, so a skill of a disabled plugin
// is neither inlined nor delivered.
type PluginSkillSource interface {
	PluginSkillBody(qualified string) (string, bool)
	PluginSkillDelivery(provider taskrunner.Provider) taskrunner.Delivery
}

// SetPluginSkills installs the plugin skill source (nil removes it).
func (reg *Registry) SetPluginSkills(src PluginSkillSource) {
	reg.observersMu.Lock()
	reg.pluginSkills = src
	reg.observersMu.Unlock()
}

func (reg *Registry) pluginSkillSource() PluginSkillSource {
	reg.observersMu.Lock()
	defer reg.observersMu.Unlock()
	return reg.pluginSkills
}

func (reg *Registry) withDelivery(ctx context.Context, r *run) (out context.Context) {
	out = ctx
	ps := reg.pluginSkillSource()
	if r.purpose != "" || ps == nil {
		return ctx
	}
	defer func() {
		if v := recover(); v != nil {
			crash.Default().Record("runs.pluginSkillDelivery", v, debug.Stack())
			slog.Error("runs: plugin skill delivery panicked; run proceeds without it", "run", r.id, "panic", v)
		}
	}()
	d := ps.PluginSkillDelivery(r.provider)
	if d.Empty() {
		return ctx
	}
	return taskrunner.WithDelivery(ctx, d)
}
