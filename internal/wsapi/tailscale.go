package wsapi

import (
	"context"
	"encoding/json"
	"errors"
	"sync"

	"github.com/spacingmind/smind/internal/config"
	"github.com/spacingmind/smind/internal/tailnet"
)

// TailscaleController is the daemon's live tailnet listener (internal/server's
// TailscaleManager). ApplyEnabled runs persist before publishing a change.
type TailscaleController interface {
	Status() tailnet.Status
	ApplyEnabled(enabled, confirmed bool, persist func() error) (confirmationRequired bool, err error)
}

// daemonHooks holds the live daemon services the daemon.* handlers reach; they
// are attached after the API is built (the handler table is fixed at New).
type daemonHooks struct {
	mu        sync.RWMutex
	tailscale TailscaleController
	armLogin  func(hash string)
}

func (h *daemonHooks) ts() TailscaleController {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return h.tailscale
}

func (h *daemonHooks) arm() func(string) {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return h.armLogin
}

// SetTailscale attaches the live tailnet listener manager.
func (a *API) SetTailscale(c TailscaleController) {
	a.daemonHooks.mu.Lock()
	defer a.daemonHooks.mu.Unlock()
	a.daemonHooks.tailscale = c
}

// SetPasswordArmer attaches the function that arms password login live.
func (a *API) SetPasswordArmer(f func(hash string)) {
	a.daemonHooks.mu.Lock()
	defer a.daemonHooks.mu.Unlock()
	a.daemonHooks.armLogin = f
}

const tailscaleKey = "server.tailscale.enabled"

type tailscaleView struct {
	tailnet.Status
	CanSet               bool `json:"canSet"`
	ConfirmationRequired bool `json:"confirmationRequired,omitempty"`
}

func handleTailscaleGet(h *daemonHooks) handlerFunc {
	return func(_ context.Context, rc *requestContext, _ json.RawMessage) (any, error) {
		if err := refuseAgent("daemon.tailscale.get", rc); err != nil {
			return nil, err
		}
		c := h.ts()
		if c == nil {
			return nil, &rpcCodeError{code: codeUnavailable, msg: "daemon.tailscale.get: not available on this daemon"}
		}
		return tailscaleView{Status: c.Status(), CanSet: rc.atMachine()}, nil
	}
}

// daemon.tailscale.set carries exactly the config.set gate (ADR-0062) and one
// config-audit.jsonl line per attempt.
func handleTailscaleSet(h *daemonHooks, publish func(key string)) handlerFunc {
	return func(_ context.Context, rc *requestContext, raw json.RawMessage) (any, error) {
		const m = "daemon.tailscale.set"
		channel, caller := configCaller(rc)
		entry := config.AuditEntry{Channel: channel, Caller: caller, Key: tailscaleKey}
		refuse := func(outcome string, err error) (any, error) {
			entry.Outcome = outcome
			auditConfig(entry)
			return nil, err
		}
		switch {
		case rc == nil || rc.runScoped:
			return refuse("refused: run-scoped", forbidden(m+" is not available to agents"))
		case !rc.local:
			return refuse("refused: relay", forbidden(m+" is only available on a direct connection, not over the relay"))
		case !rc.atMachine():
			return refuse("refused: non-loopback", forbidden(m+" needs a direct local (loopback) connection, not one forwarded by a proxy"))
		}
		var p struct {
			Enabled   *bool `json:"enabled"`
			Confirmed bool  `json:"confirmed"`
		}
		if err := json.Unmarshal(raw, &p); err != nil || p.Enabled == nil {
			return refuse("refused: invalid params", &rpcCodeError{code: codeInvalid, msg: m + ": want {enabled: bool, confirmed?: bool}"})
		}
		c := h.ts()
		if c == nil {
			return refuse("refused: unavailable", &rpcCodeError{code: codeUnavailable, msg: m + ": not available on this daemon"})
		}
		configSetMu.Lock()
		defer configSetMu.Unlock()
		if old, err := config.Effective(tailscaleKey); err == nil {
			entry.Old = old.Value
		}
		needConfirm, err := c.ApplyEnabled(*p.Enabled, p.Confirmed, func() error {
			return config.SetTailscaleEnabled(*p.Enabled)
		})
		switch {
		case errors.Is(err, tailnet.ErrUnavailable):
			return refuse("refused: no tailnet address", &rpcCodeError{code: "tailscale_unavailable", msg: m + ": no Tailscale address on this machine; start Tailscale and try again"})
		case errors.Is(err, tailnet.ErrMain):
			return refuse("refused: main listener covers", &rpcCodeError{code: "tailscale_main_listener", msg: m + ": the main listener already covers every interface"})
		case err != nil:
			return refuse("refused: "+err.Error(), &rpcCodeError{code: codeInvalid, msg: m + ": " + err.Error()})
		}
		view := tailscaleView{Status: c.Status(), CanSet: true}
		if needConfirm {
			entry.Outcome = "confirmation required"
			auditConfig(entry)
			view.ConfirmationRequired = true
			return view, nil
		}
		entry.New = boolText(*p.Enabled)
		entry.Outcome = "ok"
		auditConfig(entry)
		if publish != nil {
			publish(tailscaleKey)
		}
		return view, nil
	}
}

func boolText(b bool) string {
	if b {
		return "true"
	}
	return "false"
}
