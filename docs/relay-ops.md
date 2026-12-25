# Relay operations

How to run, configure, persist, limit, and operate a `smind relay` server in single-port mux mode or two-port self-hosted mode. See [remote-access.md](remote-access.md) for the relay protocol overview and [relay-privacy.md](relay-privacy.md) for what the relay sees and retains.

## Listener modes and TLS termination

By default `smind relay` listens on two TLS 1.3 ports: native gRPC (`--listen`, default `:7400`) and grpc-web (`--grpc-web-listen`, default `:7401`).

For single-port deployments behind an L7 reverse proxy or on port 443, pass `--listen-mux <addr>` (`internal/relay/server/mux.go`):

- **TLS/h2 mux (default for `--listen-mux`):** terminates TLS 1.3 with ALPN `h2` and `http/1.1` on one socket, serving native gRPC (`application/grpc`), grpc-web HTTP POST and WebSocket streams (guarded by the browser origin allowlist in `internal/relay/server/origin.go`), and `GET`/`HEAD /healthz`.
  - Pass `--tls-cert <pem> --tls-key <pem>` to serve a CA-issued certificate (reloaded automatically on renewal so clients verify against system roots without pinning a fingerprint).
  - Without `--tls-cert`/`--tls-key`, the relay generates and persists a self-signed certificate under `--data-dir` and prints its SHA-256 fingerprint on startup.
- **Plaintext h2c mux (`--listen-mux <addr> --mux-h2c`):** serves HTTP/1.1 + unencrypted HTTP/2 (`h2c`) for deployments behind a TLS-terminating reverse proxy. Never expose `--mux-h2c` directly to an untrusted network; `--mux-h2c` is refused without `--listen-mux`.
- **Health endpoint (`/healthz`):** `GET` and `HEAD` return `200 OK`, `Content-Type: application/json`, `Cache-Control: no-store`, and `{"status":"ok"}`. It bypasses browser `Origin` enforcement so load-balancer health probes always succeed.

```sh
# Single-port TLS/h2 relay with a CA certificate and open enrolment
smind relay \
  --listen-mux :443 \
  --tls-cert /etc/relay/fullchain.pem \
  --tls-key /etc/relay/privkey.pem \
  --data-dir /var/lib/smind-relay \
  --open-enrolment \
  --trusted-proxy-cidr 10.0.0.0/8
```

## Persistence and restart tolerance

All persistent state lives under `--data-dir` (default `$SMIND_HOME/relay`), written atomically with mode `0600` via `internal/securefile`:

| File | Contents |
|---|---|
| `workspaces.json` | Enrolled relay host IDs, `StoredKey` (`SHA-256(secret)`), and `created_at` / `last_admitted_at` timestamps for GC (`internal/relay/server/workspaces.go`). Raw admission secrets are never stored. |
| `bans.json` | Operator-banned client IPs/CIDRs and relay host IDs (`internal/relay/server/bans.go`). |
| TLS cert/key files | Generated self-signed certificate when `--tls-cert`/`--tls-key` are not supplied (`internal/relay/server/cert.go`). |

In-memory state (admission bindings, open control/data streams, reconnect buffers) is intentionally ephemeral. On relay restart, daemons and devices automatically reconnect with jittered backoff, re-admit using their persisted secret, reconcile waiting device routes via `Sync`, and resume E2EE sessions (`internal/relay/bridge/hub.go`). Mount `--data-dir` on persistent storage so enrolled hosts and bans survive restarts and rollouts.

## Stream duration cap (60 minutes)

`--max-stream-duration` (default `60m`, `server.DefaultMaxStreamDuration`) bounds how long any `OpenControl` or `OpenData` stream remains open before the relay closes it cleanly with gRPC `DeadlineExceeded`. This matches managed reverse-proxy stream ceilings and prevents zombie streams from holding slots indefinitely.

When the cap fires:

1. `OpenControl` closes cleanly; the daemon bridge reconnects, re-admits, opens a fresh control stream, and receives `Sync`.
2. `OpenData` closes cleanly while the route and its bounded reconnect queues remain alive for `DefaultRouteGrace` (5 minutes); peers reopen `OpenData` and call `Resume` without re-running the E2EE handshake or losing buffered frames.

## Slow devices (backpressure)

Every route has one bounded queue per side (`DefaultBufferCap` 200 frames and `DefaultBufferBytes` 4 MiB). What the queue does depends on whether that side has a live stream:

- **Side detached** (a peer that is gone for a moment): the queue is the reconnect buffer. It keeps the newest frames within the bounds and evicts the oldest.
- **Side attached** (a peer that is alive but slow to read, for example a device under CPU load or on a slow link): the relay never evicts. Evicting one frame breaks the end-to-end encrypted channel, which then restarts as a fresh session and loses what was in flight. Instead the sender's own stream is held back while the queue is full (`frameQueue.pushWait`), so the sender's gRPC flow control slows it down until the peer catches up. Only that route's sender waits; other devices and routes of the host are not affected.

The memory bound does not change: a queue never holds more than its frame and byte bounds, plus the one frame its held-back sender is waiting to add and the transport's own flow-control window. A peer that is attached but reads nothing for `DefaultSlowPeerStall` (15 s) is treated as stuck: the sender is released, that queue evicts like a reconnect buffer again, and later frames do not wait again until the peer has drained the queue to half. The stall limit stays below the 75 s keepalive window, because a held-back sender's keepalive probes are read late. The daemon already copes with a held-back send: its per-device event queue drops oldest events with an `event.dropped` or resync notice.

## Open enrolment and abuse controls

The additive `Enrol` RPC (`internal/relay/relaypb/relay.proto`, `internal/relay/server/enrol.go`) is **off by default**. Enable it explicitly with `--open-enrolment`:

- When off, `Enrol` returns `PermissionDenied`.
- When on, `Enrol` allocates a server-generated host ID (`h_` + 26 lowercase base32 characters, 128 bits of entropy) and a 256-bit secret, persists only `StoredKey = SHA-256(secret)` to `workspaces.json`, sets `Cache-Control: no-store`, and returns the raw secret once. The raw secret is never logged or persisted.

### Client IP extraction and trusted proxies

By default (`--trusted-proxy-cidr` unset), the relay uses only the immediate TCP peer IP and **ignores all forwarded headers** (`CF-Connecting-IP`, `X-Forwarded-For`, `X-Real-IP`), preventing header spoofing.

When running behind a reverse proxy, pass one or more `--trusted-proxy-cidr <ip-or-cidr>` flags (or comma-separated `SMIND_RELAY_TRUSTED_PROXY_CIDRS`). Forwarded headers are read **only** when the TCP peer IP falls inside a configured trusted proxy CIDR:

1. `CF-Connecting-IP`, if valid.
2. `X-Forwarded-For`, scanned right-to-left skipping trusted proxy CIDRs so an attacker-supplied leftmost value cannot spoof the client IP.
3. `X-Real-IP`, if valid.

Invalid CIDR entries fail startup before the relay binds a socket.

### Rate limits, caps, and garbage collection

| Control | Flag | Default | Behaviour on limit |
|---|---|---|---|
| Per-IP hourly enrolment | `--enrol-per-ip-hour` | `5` | `ResourceExhausted` + `retry-after` trailer |
| Per-IP daily enrolment | `--enrol-per-ip-day` | `20` | `ResourceExhausted` + `retry-after` trailer |
| Per-IP concurrent attempts | `--max-concurrent-per-ip` | `8` | `ResourceExhausted` + `retry-after` trailer on `Enrol`, `AdmitChallenge`, `Admit` |
| Global enrolled host cap | `--max-hosts` | `10000` | Runs host GC first; if still full, `ResourceExhausted` + `retry-after` |
| Unused self-enrolled host GC | `--unused-host-ttl` | `24h` | Deletes self-enrolled hosts never admitted within 24 hours |
| Idle host GC | `--idle-host-ttl` | `2160h` (90d) | Deletes hosts with no admission activity for 90 days and no live streams |
| Devices per relay host | `--max-devices-per-host` | `16` | `ResourceExhausted` on additional device attach |

The janitor goroutine runs periodic sweeps (`Server.RunJanitor`) to collect idle routes, expired bindings, stale hosts, and expired per-IP rate-limit windows.

## Ban list and host management

Manage bans in `bans.json` with `smind relay ban` (`cmd/smind/relay.go`):

```sh
smind relay ban ls [--data-dir <dir>]
smind relay ban add 203.0.113.50 [--data-dir <dir>]
smind relay ban add 198.51.100.0/24 [--data-dir <dir>]
smind relay ban add h_examplehostid [--data-dir <dir>]
smind relay ban rm 203.0.113.50 [--data-dir <dir>]
```

- **Banned IP or CIDR:** refused on `Enrol` (`PermissionDenied`), `AdmitChallenge`/`Admit` (`admission.ErrRejected`), and stream open (`Unauthenticated`).
- **Banned host ID:** `AdmitChallenge` still returns a nonce and `Admit` returns the same generic `admission.ErrRejected` as an unknown host (no existence or ban oracle). Calling `Server.BanHost` at runtime also immediately disconnects active control/data streams and evicts admission bindings for that host.
- **Secret rotation and manual hosts:** `smind relay host new|ls|rm|rotate` manage manual enrollments in `workspaces.json`. Rotating a host secret replaces its `StoredKey` and invalidates the old secret once the relay reloads/restarts.
- **Browser origin allowlist:** `--allowed-origin <origin>` (or `SMIND_RELAY_ALLOWED_ORIGINS`) adds browser origins; `--no-default-web-origin` removes `https://app.spacingmind.com`.
