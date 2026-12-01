package wsapi

import (
	"context"
	"encoding/json"
	"os"

	"github.com/spacingmind/smind/internal/auth"
	"github.com/spacingmind/smind/internal/config"
)

// daemon.setPassword stores a bcrypt hash as server.passwordHash and arms
// password login live. Human-only and local-only like config.set. The password
// is never logged or audited, and never echoed in an error.
func handleDaemonSetPassword(h *daemonHooks) handlerFunc {
	return func(_ context.Context, rc *requestContext, raw json.RawMessage) (any, error) {
		const m = "daemon.setPassword"
		channel, caller := configCaller(rc)
		entry := config.AuditEntry{Channel: channel, Caller: caller, Key: "server.passwordHash"}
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
		if _, env := os.LookupEnv("SMIND_PASSWORD"); env {
			return refuse("refused: SMIND_PASSWORD set", &rpcCodeError{code: codeInvalid, msg: m + ": the password comes from SMIND_PASSWORD on this daemon; change it there"})
		}
		var p struct {
			Password string `json:"password"`
		}
		if err := json.Unmarshal(raw, &p); err != nil {
			return refuse("refused: invalid params", &rpcCodeError{code: codeInvalid, msg: m + ": want {password: string}"})
		}
		hash, err := auth.HashPassword(p.Password) // the same length rules as `smind set-password`
		if err != nil {
			return refuse("refused: weak password", &rpcCodeError{code: codeInvalid, msg: m + ": " + err.Error()})
		}
		configSetMu.Lock()
		defer configSetMu.Unlock()
		if err := config.SetPasswordHash(hash); err != nil {
			return refuse("refused: write failed", configErr(m, err))
		}
		if arm := h.arm(); arm != nil {
			arm(hash)
		}
		entry.Outcome = "ok"
		auditConfig(entry)
		return map[string]any{"hasPassword": true}, nil
	}
}
