---
v: 1
milestone: "Tailscale support in Settings -> Daemon (#1084): tailnet listener, scoped password exception, human-only RPCs, web row"
base: origin/develop
planRef: https://github.com/spacingmind/smind/issues/1084
acs:
  - id: AC1
    text: "Detection is a pure interface scan in internal/tailnet with injected seams: an interface named tailscale* (case-insensitive) or carrying fd7a:115c:a1e0::/48 contributes its 100.64.0.0/10 IPv4 and ULA IPv6 addresses; a 100.64/10 address on another interface is not tailnet; the CLI answer never changes the detected address; the not-installed label is a LookPath seam; no test needs a real tailnet."
    covers: { tests: [TestTailnetDetect_InterfaceNameAndRanges, TestTailnetDetect_ULAPrefix, TestTailnetDetect_IgnoresOtherInterfaces, TestTailnetDetect_CLIAnswerIgnored, TestTailnetDetect_InstalledLabel], frames: [] }
  - id: AC2
    text: "Enabling opens exactly one extra listener bound to the detected tailnet IP (never a wildcard) on the main port, live without restart, registered in the listeners deny-list directory; disabling closes it; an address change rebinds; an enabled-but-missing address reports waiting; a main listener that already binds every interface reports on/locked and set refuses."
    covers: { tests: [TestTailscaleListenerOpensDetectedAddress, TestTailscaleDisableClosesListener, TestTailscaleDisableRequiresConfirmation, TestTailscaleWaitingWhenAddressDisappears, TestTailscaleRebindsOnAddressChange, TestTailscaleCoveredByMainListenerRefuses], frames: [] }
  - id: AC3
    text: "The switch is persisted as server.tailscale.enabled (default false, no env override), readable through config.get, not writable through config.set, applied at startup; every daemon.tailscale.set attempt, allowed or refused, writes one config-audit.jsonl line."
    covers: { tests: [Test_tailscale_set_persists_and_applies, Test_tailscale_set_writes_audit_line], frames: [] }
  - id: AC4
    text: "daemon.tailscale.set and daemon.setPassword are human-only and local-only exactly like config.set: refused for run-scoped, relay, plugin and non-loopback or proxy-forwarded callers, listed in HumanOnlyRPCs (drift test) with daemon. already a plugin never-prefix; daemon.tailscale.get refuses run-scoped callers only and returns the status with no secrets."
    covers: { tests: [Test_tailscale_get_status_shape, Test_tailscale_get_refuses_run_scoped_caller, Test_tailscale_set_refuses_run_scoped_caller, Test_tailscale_set_refuses_relay_caller, Test_tailscale_set_refuses_non_loopback_login, Test_tailscale_set_refuses_proxied_loopback, Test_tailscale_set_refused_for_plugin_session, Test_daemon_set_password_refused_for_agents_and_remote, TestHumanOnlyRPCTable_MatchesHandlers], frames: [] }
  - id: AC5
    text: "The scoped password exception (#1083): with no password set and the tailnet listener open, GET /api/token also serves a request whose LocalAddr is the bound tailnet IP, whose RemoteAddr is in the tailnet ranges, with no proxy headers and a same-origin Host; non-tailnet remotes and a disabled switch are refused; with a password set it is never served (unchanged); loopback behaves as today."
    covers: { tests: [TestAPITokenServedThroughTailnetListenerWithoutPassword, TestAPITokenRefusedForNonTailnetRemote, TestAPITokenRefusedWhenTailscaleDisabled, TestAPITokenNotServedWhenPasswordSet, TestAPITokenForbiddenForNonLoopbackRemoteAddr, TestAPITokenForbiddenWithForwardedHeaders, TestAPITokenLoopbackOK], frames: [] }
  - id: AC6
    text: "The exception reaches no other door: a non-Tailscale non-loopback server.listen still refuses to start without a password, with or without server.tailscale.enabled."
    covers: { tests: [TestTailscaleEnabledDoesNotRelaxListenRefusal, TestServeRefusesNonLoopbackWithoutPassword], frames: [] }
  - id: AC7
    text: "Disabling while live connections ride the tailnet listener returns confirmationRequired and changes nothing; with confirmed true it closes the listener."
    covers: { tests: [TestTailscaleDisableRequiresConfirmation, Test_tailscale_set_requires_confirmation_with_connections], frames: [] }
  - id: AC8
    text: "daemon.setPassword validates like smind set-password (minimum length), stores the bcrypt hash in server.passwordHash, arms password login live (a subsequent POST /api/login works without a restart), and the clear password never appears in a log line or an audit line."
    covers: { tests: [Test_daemon_set_password_arms_login_live, Test_daemon_set_password_refused_for_agents_and_remote, Test_daemon_set_password_never_logged_or_audited, Test_daemon_set_password_rejects_weak_password, TestServerArmPasswordEnablesLogin], frames: [] }
  - id: AC9
    text: "Settings -> Daemon shows the Tailscale row on web and desktop with every state (not installed, not running, waiting, off, on with address + copy, no-password warning with one-click Set a password, update daemon, read-only over the relay), and turning off with live connections asks for confirmation first."
    covers: { tests: [web-tailscale-row], frames: [] }
tests:
  - { name: TestTailnetDetect_InterfaceNameAndRanges, run: "go test ./internal/tailnet -run '^TestTailnetDetect_InterfaceNameAndRanges$' -count=1", timeoutSec: 300 }
  - { name: TestTailnetDetect_ULAPrefix, run: "go test ./internal/tailnet -run '^TestTailnetDetect_ULAPrefix$' -count=1", timeoutSec: 300 }
  - { name: TestTailnetDetect_IgnoresOtherInterfaces, run: "go test ./internal/tailnet -run '^TestTailnetDetect_IgnoresOtherInterfaces$' -count=1", timeoutSec: 300 }
  - { name: TestTailnetDetect_CLIAnswerIgnored, run: "go test ./internal/tailnet -run '^TestTailnetDetect_CLIAnswerIgnored$' -count=1", timeoutSec: 300 }
  - { name: TestTailnetDetect_InstalledLabel, run: "go test ./internal/tailnet -run '^TestTailnetDetect_InstalledLabel$' -count=1", timeoutSec: 300 }
  - { name: TestTailscaleListenerOpensDetectedAddress, run: "go test ./internal/server -run '^TestTailscaleListenerOpensDetectedAddress$' -count=1", timeoutSec: 300 }
  - { name: TestTailscaleDisableClosesListener, run: "go test ./internal/server -run '^TestTailscaleDisableClosesListener$' -count=1", timeoutSec: 300 }
  - { name: TestTailscaleDisableRequiresConfirmation, run: "go test ./internal/server -run '^TestTailscaleDisableRequiresConfirmation$' -count=1", timeoutSec: 300 }
  - { name: TestTailscaleWaitingWhenAddressDisappears, run: "go test ./internal/server -run '^TestTailscaleWaitingWhenAddressDisappears$' -count=1", timeoutSec: 300 }
  - { name: TestTailscaleRebindsOnAddressChange, run: "go test ./internal/server -run '^TestTailscaleRebindsOnAddressChange$' -count=1", timeoutSec: 300 }
  - { name: TestTailscaleCoveredByMainListenerRefuses, run: "go test ./internal/server -run '^TestTailscaleCoveredByMainListenerRefuses$' -count=1", timeoutSec: 300 }
  - { name: TestAPITokenServedThroughTailnetListenerWithoutPassword, run: "go test ./internal/server -run '^TestAPITokenServedThroughTailnetListenerWithoutPassword$' -count=1", timeoutSec: 300 }
  - { name: TestAPITokenRefusedForNonTailnetRemote, run: "go test ./internal/server -run '^TestAPITokenRefusedForNonTailnetRemote$' -count=1", timeoutSec: 300 }
  - { name: TestAPITokenRefusedWhenTailscaleDisabled, run: "go test ./internal/server -run '^TestAPITokenRefusedWhenTailscaleDisabled$' -count=1", timeoutSec: 300 }
  - { name: TestAPITokenNotServedWhenPasswordSet, run: "go test ./internal/server -run '^TestAPITokenNotServedWhenPasswordSet$' -count=1", timeoutSec: 300 }
  - { name: TestAPITokenForbiddenForNonLoopbackRemoteAddr, run: "go test ./internal/server -run '^TestAPITokenForbiddenForNonLoopbackRemoteAddr$' -count=1", timeoutSec: 300 }
  - { name: TestAPITokenForbiddenWithForwardedHeaders, run: "go test ./internal/server -run '^TestAPITokenForbiddenWithForwardedHeaders$' -count=1", timeoutSec: 300 }
  - { name: TestAPITokenLoopbackOK, run: "go test ./internal/server -run '^TestAPITokenLoopbackOK$' -count=1", timeoutSec: 300 }
  - { name: TestTailscaleEnabledDoesNotRelaxListenRefusal, run: "go test ./internal/server -run '^TestTailscaleEnabledDoesNotRelaxListenRefusal$' -count=1", timeoutSec: 300 }
  - { name: TestServeRefusesNonLoopbackWithoutPassword, run: "go test ./internal/server -run '^TestServeRefusesNonLoopbackWithoutPassword$' -count=1", timeoutSec: 300 }
  - { name: TestServerArmPasswordEnablesLogin, run: "go test ./internal/server -run '^TestServerArmPasswordEnablesLogin$' -count=1", timeoutSec: 300 }
  - { name: Test_tailscale_get_status_shape, run: "go test ./internal/wsapi -run '^Test_tailscale_get_status_shape$' -count=1", timeoutSec: 300 }
  - { name: Test_tailscale_get_refuses_run_scoped_caller, run: "go test ./internal/wsapi -run '^Test_tailscale_get_refuses_run_scoped_caller$' -count=1", timeoutSec: 300 }
  - { name: Test_tailscale_set_refuses_run_scoped_caller, run: "go test ./internal/wsapi -run '^Test_tailscale_set_refuses_run_scoped_caller$' -count=1", timeoutSec: 300 }
  - { name: Test_tailscale_set_refuses_relay_caller, run: "go test ./internal/wsapi -run '^Test_tailscale_set_refuses_relay_caller$' -count=1", timeoutSec: 300 }
  - { name: Test_tailscale_set_refuses_non_loopback_login, run: "go test ./internal/wsapi -run '^Test_tailscale_set_refuses_non_loopback_login$' -count=1", timeoutSec: 300 }
  - { name: Test_tailscale_set_refuses_proxied_loopback, run: "go test ./internal/wsapi -run '^Test_tailscale_set_refuses_proxied_loopback$' -count=1", timeoutSec: 300 }
  - { name: Test_tailscale_set_refused_for_plugin_session, run: "go test ./internal/wsapi -run '^Test_tailscale_set_refused_for_plugin_session$' -count=1", timeoutSec: 300 }
  - { name: Test_tailscale_set_persists_and_applies, run: "go test ./internal/wsapi -run '^Test_tailscale_set_persists_and_applies$' -count=1", timeoutSec: 300 }
  - { name: Test_tailscale_set_writes_audit_line, run: "go test ./internal/wsapi -run '^Test_tailscale_set_writes_audit_line$' -count=1", timeoutSec: 300 }
  - { name: Test_tailscale_set_requires_confirmation_with_connections, run: "go test ./internal/wsapi -run '^Test_tailscale_set_requires_confirmation_with_connections$' -count=1", timeoutSec: 300 }
  - { name: Test_daemon_set_password_arms_login_live, run: "go test ./internal/wsapi -run '^Test_daemon_set_password_arms_login_live$' -count=1", timeoutSec: 300 }
  - { name: Test_daemon_set_password_refused_for_agents_and_remote, run: "go test ./internal/wsapi -run '^Test_daemon_set_password_refused_for_agents_and_remote$' -count=1", timeoutSec: 300 }
  - { name: Test_daemon_set_password_never_logged_or_audited, run: "go test ./internal/wsapi -run '^Test_daemon_set_password_never_logged_or_audited$' -count=1", timeoutSec: 300 }
  - { name: Test_daemon_set_password_rejects_weak_password, run: "go test ./internal/wsapi -run '^Test_daemon_set_password_rejects_weak_password$' -count=1", timeoutSec: 300 }
  - { name: TestHumanOnlyRPCTable_MatchesHandlers, run: "go test ./internal/wsapi -run '^TestHumanOnlyRPCTable_MatchesHandlers$' -count=1", timeoutSec: 300 }
  - { name: web-tailscale-row, run: "cd web/packages/ui && bun run test src/components/settings/tailscale-row.test.tsx", timeoutSec: 600 }
mutations:
  - { id: M1, file: internal/server/direct.go, change: "drop the tailnet-range and local-address checks so /api/token serves any non-loopback remote when no password is set", expectFail: [TestAPITokenRefusedForNonTailnetRemote, TestAPITokenRefusedWhenTailscaleDisabled, TestAPITokenForbiddenForNonLoopbackRemoteAddr] }
  - { id: M2, file: internal/server/direct.go, change: "serve /api/token even when a password is configured", expectFail: [TestAPITokenNotServedWhenPasswordSet] }
  - { id: M3, file: internal/server/tailscale.go, change: "bind 0.0.0.0:<port> instead of the detected tailnet IP", expectFail: [TestTailscaleListenerOpensDetectedAddress] }
  - { id: M4, file: internal/wsapi/tailscale.go, change: "drop the atMachine / local refusal gates from the handler", expectFail: [Test_tailscale_set_refuses_run_scoped_caller, Test_tailscale_set_refuses_relay_caller, Test_tailscale_set_refuses_non_loopback_login, Test_tailscale_set_refuses_proxied_loopback, Test_daemon_set_password_refused_for_agents_and_remote] }
  - { id: M5, file: internal/tailnet/tailnet.go, change: "take the address from the tailscale CLI seam instead of the interface scan", expectFail: [TestTailnetDetect_CLIAnswerIgnored] }
  - { id: M6, file: internal/wsapi/daemon_password.go, change: "write the clear password into the audit line or a log line", expectFail: [Test_daemon_set_password_never_logged_or_audited] }
  - { id: M7, file: internal/server/direct.go, change: "let a non-Tailscale non-loopback server.listen start without a password when server.tailscale.enabled is true", expectFail: [TestTailscaleEnabledDoesNotRelaxListenRefusal, TestServeRefusesNonLoopbackWithoutPassword] }
  - { id: M8, file: internal/server/tailscale.go, change: "close the tailnet listener without waiting for confirmation", expectFail: [TestTailscaleDisableRequiresConfirmation, Test_tailscale_set_requires_confirmation_with_connections] }
  - { id: M9, file: internal/wsapi/tailscale.go, change: "apply the change in memory without persisting server.tailscale.enabled", expectFail: [Test_tailscale_set_persists_and_applies] }
  - { id: M10, file: web/packages/ui/src/components/settings/tailscale-row.tsx, change: "drop the no-password warning and the one-click Set a password", expectFail: [web-tailscale-row] }
commands:
  - { id: C1, run: "task lint", timeoutSec: 900 }
  - { id: C2, run: "go test ./internal/tailnet ./internal/server ./internal/wsapi -count=1", timeoutSec: 900 }
  - { id: C3, run: "cd web/packages/ui && bun run test src/components/settings/tailscale-row.test.tsx", timeoutSec: 600 }
  - { id: C4, run: "go test ./... -count=1", timeoutSec: 1800 }
limits: { budgetUsd: 2, maxMinutes: 45 }
---

# Tailscale support validation contract

Spec: Feature issue #1084, built from the accepted Proposals discussion #1083 (Human decision 2026-12-01,
including the one scoped exception to ADR-0031 D8: the tailnet listener needs no password; every other
non-loopback listener still refuses to start without one).

No real tailnet and no tailscale binary: every Go test injects the interface list and the PATH probe
through seams; web tests mock the RPC client. Frames are captured by the Lead on an isolated daemon
(`SMIND_HOME` under `~/.smind/dogfood/tailscale/`, `TMPDIR=/Volumes/SN7100/Coding/.local/tmp/smind`) and
reviewed in both themes at 1280 and 390 wide; they are Lead evidence, not validator frames, and are listed
in the PR body.
