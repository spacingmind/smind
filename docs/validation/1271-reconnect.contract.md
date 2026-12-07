---
v: 1
milestone: relay-fleet-client-reconnect
base: origin/develop
planRef: '#1271'
acs:
  - id: AC-BACKOFF
    text: After a host sleep or a dropped connection, the relay client and the fleet client reconnect with jittered exponential backoff (documented bounds), and stop when the daemon shuts down.
    covers:
      tests: [fleet_reconnect_backoff_resume, fleet_reconnect_stops_on_shutdown, relay_reconnect_backoff_resume, relay_reconnect_stops_on_shutdown]
      mutations: [no_backoff, ignore_shutdown]
  - id: AC-REFETCH
    text: After reconnecting, clients refetch their state (task tree, open chats) or resume their subscriptions.
    covers:
      tests: [fleet_reconnect_backoff_resume, relay_reconnect_backoff_resume, web_reconnect_banner_recovers]
  - id: AC-WEB-RECONNECT
    text: The web client shows the reconnecting state and recovers without a page reload.
    covers:
      tests: [web_reconnect_banner_recovers]
tests:
  - name: fleet_reconnect_backoff_resume
    run: go test ./internal/fleet/link -run '^TestReconnect_RelayAndFleet_BackoffThenResume$' -count=1
    timeoutSec: 120
  - name: fleet_reconnect_stops_on_shutdown
    run: go test ./internal/fleet/link -run '^TestReconnect_StopsOnShutdown$' -count=1
    timeoutSec: 120
  - name: relay_reconnect_backoff_resume
    run: go test ./internal/relay/bridge -run '^TestReconnect_RelayAndFleet_BackoffThenResume$' -count=1
    timeoutSec: 120
  - name: relay_reconnect_stops_on_shutdown
    run: go test ./internal/relay/bridge -run '^TestReconnect_StopsOnShutdown$' -count=1
    timeoutSec: 120
  - name: web_reconnect_banner_recovers
    run: NODE_OPTIONS=--no-experimental-webstorage bun run --cwd web/packages/ui test -- src/App.test.tsx -t ReconnectBanner_RecoversWithoutReload
    timeoutSec: 120
mutations:
  - id: no_backoff
    file: internal/fleet/link/manager.go
    change: Reconnect immediately with no exponential backoff (BackoffThenResume must fail).
    find: "\t\td := a.retry\n\t\tif d < 0 {\n\t\t\td = backoff\n\t\t\tbackoff = min(backoff*2, m.o.BackoffMax)\n\t\t}"
    replace: "\t\td := a.retry\n\t\tif d < 0 {\n\t\t\td = 0\n\t\t}"
    expectFail: [fleet_reconnect_backoff_resume]
  - id: ignore_shutdown
    file: internal/fleet/link/manager.go
    change: Ignore daemon shutdown/context cancellation so reconnect loop keeps dialing (StopsOnShutdown must fail).
    find: "\tfor ctx.Err() == nil {\n\t\tm.setStatus(l, Status{State: StateConnecting})\n\t\ta := m.attempt(ctx, hostID, func(c Conn) {\n\t\t\tm.mu.Lock()\n\t\t\tl.conn = c\n\t\t\tm.mu.Unlock()\n\t\t})\n\t\tif ctx.Err() != nil {\n\t\t\tm.clearConn(l, a.conn)\n\t\t\treturn\n\t\t}\n\t\tif a.conn == nil {\n\t\t\tm.clearConn(l, nil)\n\t\t}\n\t\t// Record the approval BEFORE publishing the connected status: a reader\n\t\t// that sees \"connected\" (the web UI, a test) must find the host already\n\t\t// approved in the registry, never still pending.\n\t\tif a.conn != nil && a.host.State == registry.StatePending && a.active {\n\t\t\tif err := m.o.Registry.MarkApproved(hostID); err != nil && !errors.Is(err, registry.ErrBadState) {\n\t\t\t\ta.status = Status{State: StateDown, Detail: \"record approval: \" + err.Error()}\n\t\t\t}\n\t\t}\n\t\tm.setStatus(l, a.status)\n\t\tif a.stop {\n\t\t\treturn\n\t\t}\n\t\tif a.conn != nil {\n\t\t\tif a.active {\n\t\t\t\tif f := m.onConnected(); f != nil {\n\t\t\t\t\tf(hostID, a.conn)\n\t\t\t\t}\n\t\t\t}\n\t\t\tselect {\n\t\t\tcase <-a.conn.Done():\n\t\t\tcase <-ctx.Done():\n\t\t\t}\n\t\t\tm.clearConn(l, a.conn)\n\t\t\tbackoff = m.o.BackoffMin\n\t\t\tif !m.o.Sleep(ctx, m.o.Jitter(backoff)) {\n\t\t\t\treturn\n\t\t\t}\n\t\t\tcontinue\n\t\t}\n\t\td := a.retry\n\t\tif d < 0 {\n\t\t\td = backoff\n\t\t\tbackoff = min(backoff*2, m.o.BackoffMax)\n\t\t}\n\t\tif !m.o.Sleep(ctx, m.o.Jitter(d)) {\n\t\t\treturn\n\t\t}\n\t}"
    replace: "\tfor {\n\t\tm.setStatus(l, Status{State: StateConnecting})\n\t\ta := m.attempt(ctx, hostID, func(c Conn) {\n\t\t\tm.mu.Lock()\n\t\t\tl.conn = c\n\t\t\tm.mu.Unlock()\n\t\t})\n\t\tif ctx.Err() != nil {\n\t\t\tm.clearConn(l, a.conn)\n\t\t}\n\t\tif a.conn == nil {\n\t\t\tm.clearConn(l, nil)\n\t\t}\n\t\t// Record the approval BEFORE publishing the connected status: a reader\n\t\t// that sees \"connected\" (the web UI, a test) must find the host already\n\t\t// approved in the registry, never still pending.\n\t\tif a.conn != nil && a.host.State == registry.StatePending && a.active {\n\t\t\tif err := m.o.Registry.MarkApproved(hostID); err != nil && !errors.Is(err, registry.ErrBadState) {\n\t\t\t\ta.status = Status{State: StateDown, Detail: \"record approval: \" + err.Error()}\n\t\t\t}\n\t\t}\n\t\tm.setStatus(l, a.status)\n\t\tif a.stop {\n\t\t\treturn\n\t\t}\n\t\tif a.conn != nil {\n\t\t\tif a.active {\n\t\t\t\tif f := m.onConnected(); f != nil {\n\t\t\t\t\tf(hostID, a.conn)\n\t\t\t\t}\n\t\t\t}\n\t\t\tselect {\n\t\t\tcase <-a.conn.Done():\n\t\t\tcase <-ctx.Done():\n\t\t\t}\n\t\t\tm.clearConn(l, a.conn)\n\t\t\tbackoff = m.o.BackoffMin\n\t\t\tif !m.o.Sleep(ctx, m.o.Jitter(backoff)) {\n\t\t\t\tcontinue\n\t\t\t}\n\t\t\tcontinue\n\t\t}\n\t\td := a.retry\n\t\tif d < 0 {\n\t\t\td = backoff\n\t\t\tbackoff = min(backoff*2, m.o.BackoffMax)\n\t\t}\n\t\tif !m.o.Sleep(ctx, m.o.Jitter(d)) {\n\t\t\tcontinue\n\t\t}\n\t}"
    expectFail: [fleet_reconnect_stops_on_shutdown]
commands:
  - id: go_vet
    run: go vet ./internal/fleet/link ./internal/relay/bridge
    timeoutSec: 120
  - id: gofmt
    run: gofmt -l internal/fleet/link/manager.go internal/fleet/link/reconnect_test.go internal/relay/bridge/reconnect_test.go
    timeoutSec: 60
writeScope:
  paths: [internal/fleet/link, internal/relay/bridge, web/packages/ui/src/App.test.tsx, docs/validation]
limits:
  maxMinutes: 30
  budgetUsd: 2
---
Size M. #1271 relay/fleet/client reconnect with backoff.
- Relay bridge already reconnects with jittered exponential backoff (1s..30s, +/-20% jitter, reset after stable connection) and resumes sessions; it stops on context cancellation (daemon shutdown). Named relay tests cover drop+backoff+resume and shutdown.
- Fleet link manager now applies jittered exponential backoff (1s..1m defaults, +/-20% jitter, injectable Sleep/Jitter) and stops on context cancellation. On reconnect the onConnected hook fires so the mirror can refetch state.
- Web client already swaps in a new WsClient on reconnect (hooks refetch) and shows "Reconnecting to daemon..." status; named vitest asserts reconnecting state then recovery without reload.
- No internal/runs/reconcile*.go or cmd/smind/wake_wiring.go changes. No binaries installed, no real daemon touched.
- Frames (manual/validator): web reconnecting state in light and dark at 1280 and 390; wait for visible selector, assert "Reconnecting to daemon..." text, confirm recovery to "Connected to daemon" and each PNG > 15 KB.
