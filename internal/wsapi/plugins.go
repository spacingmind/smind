package wsapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/spacingmind/smind/internal/config"
	"github.com/spacingmind/smind/internal/plugins"
	"github.com/spacingmind/smind/internal/store"
)

// The plugin.* RPCs (ADR-0042). Reads (plugin.list, plugin.get) are open to
// every connection that may call them, relay sessions included. Everything that
// changes plugin state or could run code (install, link, enable, disable,
// remove, update, reload) is HUMAN + LOCAL only: it is refused with
// "forbidden" for a run-scoped (agent) caller and for a relay session
// (rc.local false), exactly like the other administrative handlers. A nil
// request context fails closed.
//
// The global switch (plugins.enabled) is writable through config.set
// (ADR-0062: human-only, loopback-only, audited; `smind config set` is the same
// edit) and is still read live on every call. Agents, plugin sessions, relay
// sessions and non-loopback logins are refused.

// pluginMutating lists the methods the local-only guard wraps; a test walks it.
var pluginMutating = []string{
	"plugin.install", "plugin.link", "plugin.enable", "plugin.disable",
	"plugin.remove", "plugin.update", "plugin.reload", "plugin.settings.set",
}

// configPluginsEnabled reads the switch from config.yaml on every call, so a
// human edit applies without a restart. An unreadable or invalid file is OFF.
func configPluginsEnabled() bool {
	cfg, err := config.Load()
	return err == nil && cfg.Plugins.Enabled
}

// configPluginsAllowRemote reads plugins.allowRemoteManage on every call, like
// the switch; an unreadable file is false. Tests replace it.
var configPluginsAllowRemote = func() bool {
	cfg, err := config.Load()
	return err == nil && cfg.Plugins.AllowRemoteManage
}

func humanLocalOnly(method string, h handlerFunc) handlerFunc {
	return func(ctx context.Context, rc *requestContext, raw json.RawMessage) (any, error) {
		switch {
		case rc == nil || rc.runScoped:
			return nil, forbidden(method + " is not available to agents")
		case !rc.local:
			return nil, forbidden(method + " is only available on a direct connection, not over the relay")
		case rc.channel != ChannelLoopback && !configPluginsAllowRemote():
			return nil, forbidden(method + " needs a local connection: set plugins.allowRemoteManage: true in config.yaml to manage plugins from a remote connection")
		}
		return h(ctx, rc, raw)
	}
}

// pluginErr maps a plugin package error onto a wire code: typed plugin
// errors keep their code (hash_mismatch, unpinned_ref, ...), a manifest error
// is bad_manifest, anything else is a plain error.
func pluginErr(method string, err error) error {
	if err == nil {
		return nil
	}
	if code := plugins.CodeOf(err); code != "" {
		return &rpcCodeError{code: code, msg: method + ": " + err.Error(), err: err}
	}
	return fmt.Errorf("%s: %w", method, err)
}

// codeReadOnlyOwned is the typed error for a write to a row a plugin owns.
const codeReadOnlyOwned = "read_only_owned"

// ownedRPCErr maps a write to a plugin-owned row onto the typed
// read_only_owned error naming the plugin (data: {plugin}); any other error
// keeps the usual method-prefixed shape.
func ownedRPCErr(method string, err error) error {
	var oe *store.OwnedRowError
	if errors.As(err, &oe) {
		return &rpcCodeError{code: codeReadOnlyOwned, msg: method + ": " + oe.Error(), err: err, data: map[string]string{"plugin": oe.Plugin}}
	}
	return fmt.Errorf("%s: %w", method, err)
}

// pluginResultID is the plugin a mutation touched: the id in the params, or
// for install and link the id of the plugin just recorded.
func pluginResultID(res any, paramID string) string {
	if paramID != "" {
		return paramID
	}
	if in, ok := res.(plugins.Info); ok {
		return in.ID
	}
	return ""
}

func pluginParams(method string, raw json.RawMessage, p any) error {
	if len(raw) == 0 || string(raw) == "null" {
		raw = []byte("{}")
	}
	if err := json.Unmarshal(raw, p); err != nil {
		return &rpcCodeError{code: codeInvalid, msg: method + ": invalid params: " + err.Error()}
	}
	return nil
}

func pluginHandlers(mgr *plugins.Manager, ev *pluginEvents) map[string]handlerFunc {
	hs := map[string]handlerFunc{}
	hs["plugin.list"] = func(context.Context, *requestContext, json.RawMessage) (any, error) {
		l, err := mgr.List()
		return l, pluginErr("plugin.list", err)
	}
	hs["plugin.get"] = func(_ context.Context, _ *requestContext, raw json.RawMessage) (any, error) {
		var p struct {
			ID string `json:"id"`
		}
		if err := pluginParams("plugin.get", raw, &p); err != nil {
			return nil, err
		}
		in, err := mgr.Get(p.ID)
		return in, pluginErr("plugin.get", err)
	}

	// plugin.logs: what a plugin process printed and the host's own messages
	// about it (start, ready, crash, restart), already redacted. Read-only and
	// guarded exactly like plugin.get: relay sessions may read it, and it is
	// not on RunScopedMethods, so an agent connection never reaches it.
	hs["plugin.logs"] = func(_ context.Context, _ *requestContext, raw json.RawMessage) (any, error) {
		var p struct {
			ID    string `json:"id"`
			Limit int    `json:"limit"`
		}
		if err := pluginParams("plugin.logs", raw, &p); err != nil {
			return nil, err
		}
		res, err := mgr.Logs(p.ID, p.Limit)
		return res, pluginErr("plugin.logs", err)
	}

	// plugin.settings.get: the plugin's declared settings and which are set.
	// Readable like plugin.get (relay sessions too), never by an agent, and a
	// secret's value is NEVER in it, on any channel: only `set: true`.
	hs["plugin.settings.get"] = func(_ context.Context, rc *requestContext, raw json.RawMessage) (any, error) {
		if rc == nil || rc.runScoped {
			return nil, forbidden("plugin.settings.get is not available to agents")
		}
		var p struct {
			ID string `json:"id"`
		}
		if err := pluginParams("plugin.settings.get", raw, &p); err != nil {
			return nil, err
		}
		res, err := mgr.Settings(p.ID)
		return res, pluginErr("plugin.settings.get", err)
	}

	// Prompt commands and themes of the ACTIVE plugins (empty with the switch
	// off): data only, readable by every caller the other reads allow.
	hs["plugin.commands"] = func(context.Context, *requestContext, json.RawMessage) (any, error) {
		return orEmpty(mgr.Commands()), nil
	}
	// plugin.builtins: the plugins embedded in this binary with the counts
	// the Recommended card shows. Data only, readable like plugin.list (so
	// never by an agent: it is not on RunScopedMethods).
	hs["plugin.builtins"] = func(context.Context, *requestContext, json.RawMessage) (any, error) {
		return map[string]any{"builtins": orEmpty(mgr.Builtins())}, nil
	}
	// plugin.panels: the panels and sidebar items of the ACTIVE plugins,
	// held back above the caller's reported ui level. Data only, readable
	// like plugin.commands (relay sessions too), never by an agent; a nil
	// request context fails closed.
	hs["plugin.panels"] = func(_ context.Context, rc *requestContext, raw json.RawMessage) (any, error) {
		if rc == nil || rc.runScoped {
			return nil, forbidden("plugin.panels is not available to agents")
		}
		var p struct {
			UI int `json:"ui"`
		}
		if err := pluginParams("plugin.panels", raw, &p); err != nil {
			return nil, err
		}
		panels, sidebar := mgr.Panels(p.UI)
		return map[string]any{"panels": orEmpty(panels), "sidebar": orEmpty(sidebar)}, nil
	}
	hs["plugin.call"] = pluginCallHandler(mgr)
	hs["plugin.view"] = pluginViewHandler(mgr)
	hs["plugin.themes"] = func(context.Context, *requestContext, json.RawMessage) (any, error) {
		return orEmpty(mgr.Themes()), nil
	}

	guard := func(method string, h func(ctx context.Context, raw json.RawMessage) (any, error)) {
		hs[method] = humanLocalOnly(method, func(ctx context.Context, _ *requestContext, raw json.RawMessage) (any, error) {
			res, err := h(ctx, raw)
			if err == nil && ev != nil {
				var p struct {
					ID string `json:"id"`
				}
				_ = json.Unmarshal(raw, &p)
				ev.changed(pluginResultID(res, p.ID))
			}
			return res, pluginErr(method, err)
		})
	}
	guard("plugin.install", func(ctx context.Context, raw json.RawMessage) (any, error) {
		var p struct {
			Source string `json:"source"`
		}
		if err := pluginParams("plugin.install", raw, &p); err != nil {
			return nil, err
		}
		return mgr.Install(ctx, p.Source)
	})
	guard("plugin.link", func(ctx context.Context, raw json.RawMessage) (any, error) {
		var p struct {
			Path string `json:"path"`
		}
		if err := pluginParams("plugin.link", raw, &p); err != nil {
			return nil, err
		}
		return mgr.Link(ctx, p.Path)
	})
	guard("plugin.enable", func(_ context.Context, raw json.RawMessage) (any, error) {
		var p struct {
			ID      string `json:"id"`
			Confirm string `json:"confirm"`
		}
		if err := pluginParams("plugin.enable", raw, &p); err != nil {
			return nil, err
		}
		return mgr.Enable(p.ID, p.Confirm)
	})
	guard("plugin.disable", func(_ context.Context, raw json.RawMessage) (any, error) {
		var p struct {
			ID string `json:"id"`
		}
		if err := pluginParams("plugin.disable", raw, &p); err != nil {
			return nil, err
		}
		in, err := mgr.Disable(p.ID)
		if err == nil && ev != nil {
			ev.syncProviders()
			ev.stopRuns(p.ID, "disabled")
		}
		return in, err
	})
	guard("plugin.remove", func(_ context.Context, raw json.RawMessage) (any, error) {
		var p struct {
			ID       string `json:"id"`
			KeepData bool   `json:"keepData"`
		}
		if err := pluginParams("plugin.remove", raw, &p); err != nil {
			return nil, err
		}
		if ev != nil {
			ev.stopRuns(p.ID, "removed")
		}
		if err := mgr.Remove(p.ID, p.KeepData); err != nil {
			return nil, err
		}
		return map[string]any{"id": p.ID, "removed": true, "keptData": p.KeepData}, nil
	})
	guard("plugin.update", func(ctx context.Context, raw json.RawMessage) (any, error) {
		var p struct {
			ID     string `json:"id"`
			Source string `json:"source"`
			Apply  bool   `json:"apply"`
		}
		if err := pluginParams("plugin.update", raw, &p); err != nil {
			return nil, err
		}
		return mgr.Update(ctx, p.ID, p.Source, p.Apply)
	})
	// plugin.settings.set {id, values: {key: value | null}}: human + local
	// only, exactly like plugin.enable (so also plugins.allowRemoteManage). A
	// null clears a key. All or nothing; a running process is restarted so it
	// initializes with the new values. The reply is the same redacted view as
	// plugin.settings.get.
	guard("plugin.settings.set", func(_ context.Context, raw json.RawMessage) (any, error) {
		var p struct {
			ID     string                     `json:"id"`
			Values map[string]json.RawMessage `json:"values"`
		}
		if err := pluginParams("plugin.settings.set", raw, &p); err != nil {
			return nil, err
		}
		if len(p.Values) == 0 {
			return nil, &rpcCodeError{code: codeInvalid, msg: "plugin.settings.set: values must name at least one setting"}
		}
		return mgr.PutSettings(p.ID, p.Values)
	})
	guard("plugin.reload", func(_ context.Context, raw json.RawMessage) (any, error) {
		var p struct {
			ID string `json:"id"`
		}
		if err := pluginParams("plugin.reload", raw, &p); err != nil {
			return nil, err
		}
		return mgr.Reload(p.ID)
	})
	for _, m := range pluginMutating {
		if hs[m] == nil {
			panic("wsapi: plugin method without a handler: " + m)
		}
	}
	return hs
}

// StartPlugins reconciles the plugins directory with the database (removes
// install leftovers, disables an enabled plugin that no longer validates).
// The daemon calls it once at startup.
func (a *API) StartPlugins() {
	if a.plugins != nil {
		a.plugins.Start()
	}
}

// StopPlugins stops every plugin process and waits until none is left. The
// daemon calls it on its way down; it is safe to call more than once.
func (a *API) StopPlugins() {
	if a.plugins != nil {
		a.plugins.Shutdown()
	}
}

// orEmpty makes an empty list marshal as [] rather than null.
func orEmpty[T any](s []T) []T {
	if s == nil {
		return []T{}
	}
	return s
}
