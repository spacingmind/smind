package wsapi

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"time"

	"github.com/spacingmind/smind/internal/config"
	"github.com/spacingmind/smind/internal/runhealth"
	"github.com/spacingmind/smind/internal/runs"
)

// configReloadResult is the response of config.reload.
type configReloadResult struct {
	Applied            []string `json:"applied"`
	RestartRequired    []string `json:"restartRequired"`
	OverrideControlled []string `json:"overrideControlled"`
	Failed             []string `json:"failed,omitempty"`
	Errors             []string `json:"errors,omitempty"`
}

func handleConfigReload(a *API, bus *eventBus) handlerFunc {
	return func(_ context.Context, rc *requestContext, _ json.RawMessage) (any, error) {
		// Human-only: agents, relay and non-loopback callers are refused.
		if rc == nil || rc.runScoped {
			return nil, forbidden("config.reload is not available to agents")
		}
		if !rc.local {
			return nil, forbidden("config.reload is only available on a direct connection, not over the relay")
		}
		if !rc.atMachine() {
			return nil, forbidden("config.reload needs a direct local (loopback) connection")
		}

		a.configReloadMu.Lock()
		defer a.configReloadMu.Unlock()

		newCfg, err := config.Load()
		if err != nil {
			return nil, configErr("config.reload", err)
		}

		if a.configPrev == nil {
			a.configPrev = map[string]string{}
			for _, ck := range config.ConfigKeys() {
				v, err := config.DefaultEffective(ck.Key)
				if err != nil {
					v = ck.Default
				}
				a.configPrev[ck.Key] = v
			}
			a.configPrevCfg = config.Default()
		}
		oldCfg := a.configPrevCfg

		res := configReloadResult{
			Applied:            []string{},
			RestartRequired:    []string{},
			OverrideControlled: []string{},
			Failed:             []string{},
			Errors:             []string{},
		}

		for _, ck := range config.ConfigKeys() {
			key := ck.Key
			ev, err := config.Effective(key)
			if err != nil {
				return nil, configErr("config.reload", err)
			}
			newVal := ev.Value
			oldVal := a.configPrev[key]
			// An empty previous value is compared as empty, not replaced by
			// the default.

			envControlled := ev.Source == "env"
			fileVal, present, _ := config.FileValue(key)
			if envControlled && present && fileVal != newVal {
				res.OverrideControlled = append(res.OverrideControlled, key)
				a.configPrev[key] = newVal
				continue
			}
			if envControlled {
				a.configPrev[key] = newVal
				continue
			}

			if oldVal == newVal {
				a.configPrev[key] = newVal
				continue
			}

			if ck.Reload == "restart" || ck.Restart {
				res.RestartRequired = append(res.RestartRequired, key)
				// Keep the baseline for restart-only keys at the daemon-start
				// value: do not advance it on reload, so a pending change stays
				// pending until the daemon restarts.
				continue
			}

			// live: apply handler
			applyErr := applyConfigKey(a, key, oldVal, newVal, newCfg, true)
			if applyErr != nil {
				// rollback
				_ = applyConfigKey(a, key, newVal, oldVal, oldCfg, false)
				res.Failed = append(res.Failed, key)
				res.Errors = append(res.Errors, key+": "+applyErr.Error())
				a.configPrev[key] = oldVal
				continue
			}
			res.Applied = append(res.Applied, key)
			a.configPrev[key] = newVal
		}

		a.configPrevCfg = newCfg

		if len(res.Applied) > 0 && bus != nil {
			bus.Publish(Event{Topic: TopicConfigUpdated, Payload: map[string]string{"key": ""}})
		}

		return map[string]any{
			"applied":            res.Applied,
			"restartRequired":    res.RestartRequired,
			"overrideControlled": res.OverrideControlled,
			"failed":             res.Failed,
			"errors":             res.Errors,
		}, nil
	}
}

func applyConfigKey(a *API, key, oldVal, newVal string, newCfg config.Config, runHook bool) error {
	if a.ConfigReloadHandlers != nil {
		if h, ok := a.ConfigReloadHandlers[key]; ok {
			return h(a, key, oldVal, newVal, newCfg)
		}
	}
	switch key {
	case "orchestration.maxConcurrentRunsPerTree":
		n, err := strconv.Atoi(newVal)
		if err != nil || n < 0 {
			return fmt.Errorf("invalid value %q", newVal)
		}
		if a.Runs != nil {
			a.Runs.SetMaxConcurrentRunsPerTree(n)
		}
	case "orchestration.maxDepth":
		n, err := strconv.Atoi(newVal)
		if err != nil || n < 0 {
			return fmt.Errorf("invalid value %q", newVal)
		}
		if a.wm != nil {
			a.wm.SetMaxDepth(n)
		}
	case "orchestration.notifyParent":
		b := newVal == "true"
		if a.Runs != nil {
			a.Runs.SetNotifyParent(b)
		}
	case "orchestration.agentTools":
		if a.Runs != nil {
			a.Runs.SetAgentTools(newVal == "true")
		}
	case "orchestration.notifyDebounceSeconds":
		n, err := strconv.Atoi(newVal)
		if err != nil || n < 0 {
			return fmt.Errorf("invalid value %q", newVal)
		}
		if a.Runs != nil {
			a.Runs.SetNotifyDebounce(time.Duration(n) * time.Second)
		}
	case "orchestration.follow.pendingLimitMinutes":
		n, err := strconv.Atoi(newVal)
		if err != nil || n < 1 {
			return fmt.Errorf("invalid value %q", newVal)
		}
		if a.Runs != nil {
			a.Runs.SetFollowPendingLimit(time.Duration(n) * time.Minute)
		}
	case "orchestration.follow.onSend":
		if a.Runs != nil {
			a.Runs.SetFollowOnSend(newVal == "true")
		}
	case "orchestration.headroom.scope":
		if newVal != "" && newVal != "supervisor" && newVal != "all" {
			return fmt.Errorf("invalid value %q", newVal)
		}
		if a.Runs != nil {
			a.Runs.SetHeadroomScope(newVal)
		}
	case "orchestration.headroom.staleMinutes":
		n, err := strconv.Atoi(newVal)
		if err != nil || n < 1 {
			return fmt.Errorf("invalid value %q", newVal)
		}
		if a.Runs != nil {
			a.Runs.SetHeadroomStaleAfter(time.Duration(n) * time.Minute)
		}
	case "orchestration.progressDigestSeconds":
		n, err := strconv.Atoi(newVal)
		if err != nil || n < 1 {
			return fmt.Errorf("invalid value %q", newVal)
		}
		if a.Runs != nil {
			a.Runs.SetProgressDigest(time.Duration(n) * time.Second)
		}
	case "orchestration.stallAlertMinutes":
		n, err := strconv.Atoi(newVal)
		if err != nil || n < 0 {
			return fmt.Errorf("invalid value %q", newVal)
		}
		if a.reloadStall != nil {
			return a.reloadStall(n)
		}
	case "orchestration.health.staleMinutes", "orchestration.health.overdueSMinutes", "orchestration.health.overdueMMinutes",
		"orchestration.health.overdueLMinutes", "orchestration.health.overdueValidatorMinutes":
		n, err := strconv.Atoi(newVal)
		if err != nil || n < 1 {
			return fmt.Errorf("invalid value %q", newVal)
		}
		if a.healthLimits != nil {
			a.healthLimits.Set(runhealth.FromConfig(newCfg.Orchestration.Health))
		}
	case "permissions.onAskTimeout":
		if newVal != config.OnAskTimeoutHold && newVal != config.OnAskTimeoutDeny {
			return fmt.Errorf("invalid value %q", newVal)
		}
		if a.Runs != nil {
			a.Runs.SetHoldOnAskTimeout(newVal != config.OnAskTimeoutDeny)
		}
	case "permissions.heldAskPolicy", "permissions.heldAskMinutes":
		if newCfg.Permissions.HeldAskPolicy != "escalate" || newCfg.Permissions.HeldAskMinutes < 1 {
			return fmt.Errorf("invalid held ask configuration")
		}
		if a.Runs != nil {
			a.Runs.SetHeldAskEscalationAfter(time.Duration(newCfg.Permissions.HeldAskMinutes) * time.Minute)
		}
	case "orchestration.autoResumeAfterRestart":
		b := newVal == "true"
		if a.Runs != nil {
			a.Runs.SetAutoResumeAfterRestart(b)
		}
	case "chat.autoCompact", "chat.compactKeepTurns", "chat.compactBudget", "chat.switchBudget", "chat.fallbackInPlace":
		if a.Runs != nil {
			a.Runs.SetCompactSettings(runs.CompactSettings{
				Auto:            newCfg.Chat.AutoCompact,
				KeepTurns:       newCfg.Chat.CompactKeepTurns,
				Budget:          newCfg.Chat.CompactBudget,
				SwitchBudget:    newCfg.Chat.SwitchBudget,
				FallbackInPlace: newCfg.Chat.FallbackInPlace,
			})
		}
	case "events.busFromJournal":
		if err := a.SetBusFromJournal(context.Background(), newCfg.Events.BusFromJournal); err != nil {
			return err
		}
	case "accountUsage.enabled":
		if a.quotaPoller != nil {
			a.quotaPoller.SetEnabled(newCfg.AccountUsage.Enabled)
		}
		if a.passive != nil {
			a.passive.SetEnabled(newCfg.AccountUsage.Enabled && newCfg.AccountUsage.Passive)
		}
	case "accountUsage.ttlSeconds":
		if a.quotaPoller != nil {
			a.quotaPoller.SetTTL(time.Duration(newCfg.AccountUsage.TTLSeconds) * time.Second)
		}
	case "accountUsage.passive":
		if a.passive != nil {
			a.passive.SetEnabled(newCfg.AccountUsage.Enabled && newCfg.AccountUsage.Passive)
		}
	case "tracing.enabled", "tracing.dir", "tracing.otlpEndpoint", "tracing.capturePrompts":
		if a.Runs != nil {
			a.Runs.SetTracingConfig(newCfg.Tracing)
		}
	}
	// test seam hook
	hook := a.configReloadApplyHook
	if hook == nil {
		hook = a.ConfigReloadApplyHook
	}
	if runHook && hook != nil {
		if err := hook(key, oldVal, newVal); err != nil {
			return err
		}
	}
	return nil
}
