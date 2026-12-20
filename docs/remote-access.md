# Remote access

How a phone, a browser or another machine reaches a smind daemon that is not on the same machine. Two paths exist: a
**direct** connection to the daemon's own listener, and the **relay**, which lets a client reach a daemon without a public
address. The WebSocket API on top is the same either way (`docs/architecture.md`).

## Direct connections

- The daemon listens on loopback by default. Any other address (`server.listen`) is an explicit opt-in (`internal/config`).
- `internal/server` checks every request's `Host` against the allowed hostnames before any handler runs (this stops DNS
  rebinding). A new name is added with `smind config set server.hostnames <name>`.
- `GET /api/token` serves the daemon token only to a true loopback caller with no proxy headers and no foreign `Origin`, and never
  when a password is configured. With a password, clients sign in with `POST /api/login` and `/ws` accepts the returned
  expiring session token. Login is rate limited (`internal/auth`).
- State-changing HTTP requests must be same-origin (`internal/server/direct.go`). Non-browser clients send no `Origin` and pass.
- Set the password with `smind set-password`.

### Tailscale listener

Settings → Daemon has a **Tailscale** switch (accepted in the [proposals discussion](https://github.com/spacingmind/smind/discussions/1083)). Turning it on makes the daemon reachable from the tailnet without editing `server.listen`:

- Detection is an interface scan: an interface named `tailscale*` or carrying an address in `fd7a:115c:a1e0::/48` contributes its `100.64.0.0/10` IPv4 (and ULA IPv6) address. The daemon never runs the tailscale binary; a PATH lookup only labels *not installed*.
- One extra listener is bound to the detected tailnet IP on the daemon's port, live (no restart), and registered in the `listeners/` deny-list directory for the agent browser. The bind address is the detected IP or nothing — never a wildcard — and loopback keeps working as before. The switch persists as `server.tailscale.enabled` (readable through `config.get`, writable only through the RPC below, applied at startup) and rebinds when the address appears, changes or goes away.
- **A password is not required for this listener** — the one scoped exception to the rule above, accepted in the discussion: it applies only to an address inside the Tailscale ranges bound by this feature. Every other non-loopback `server.listen` still refuses to start without a password. While the listener is open with no password set, `GET /api/token` also serves a request that arrives through it (the local address is the bound tailnet IP, the peer is inside the tailnet ranges, no proxy headers, same origin), so any device in the tailnet can connect and use the daemon; Settings shows that warning with a one-click **Set a password** (`daemon.setPassword`, human-only, loopback-only, bcrypt, live) for as long as it is true. Setting a password also disconnects the devices admitted through the tailnet listener and ends earlier sessions, so they sign in again; with `SMIND_PASSWORD` set on the daemon the RPC refuses (the environment password wins at every start). The "peer is inside the tailnet ranges" check relies on Tailscale's own firewall rules to keep tailnet-range sources off other interfaces.
- `daemon.tailscale.get` (any authenticated non-agent client, relay included) reports the state — `on` with the address to type into a phone (`http://<ip>:<port>`), `off`, `waiting` (enabled, no tailnet address), `unavailable` (not installed or not running) — and `daemon.tailscale.set` flips it. Both change attempts are human-only and loopback-only exactly like `config.set` (ADR-0062) and leave one audit line each. Turning the listener off while devices are connected through it asks for confirmation first.
- A phone or browser on the tailnet then connects directly: fetch the token from `/api/token` (no password set) or sign in with `POST /api/login` (password set), and speak `/ws` like a local client. The relay keeps working alongside, unchanged.

## The relay

A relay is a dumb pipe. The daemon dials out to it, a client dials in, and the relay forwards opaque frames between them. It
never holds a session key or sees plaintext (`internal/relay/server`). Anyone can self-host it with `smind relay`; the
subcommands are `host`, `workspace`, `ban`, `connect`, `offer` and `devices`. See [relay-ops.md](relay-ops.md) for
single-port mux mode (`--listen-mux`), TLS/proxy termination, persistence, stream duration caps, abuse limits, GC and ban
list operations, and [relay-privacy.md](relay-privacy.md) for what the relay sees, retention and privacy guarantees.

| Part | Path | Role |
|---|---|---|
| Relay server | `internal/relay/server` | gRPC service (`internal/relay/relaypb`), also gRPC-web for browsers; bounded reconnect buffer and one bounded queue per side |
| Admission | `internal/relay/admission` | decides which workspace a connection is bound to |
| Daemon client | `internal/relay/client` | TLS with a pinned relay fingerprint, admission, then the encrypted data stream |
| Bridge | `internal/relay/bridge` | daemon side: accepts device sessions and serves `wsapi` over them |
| E2EE | `internal/relay/e2ee` | handshake and data frames |
| Devices | `internal/relay/devices` | registry of paired devices (Ed25519 identities) |
| Pairing | `internal/relay/pairing` | offer encoding, deep link and QR code |

### Connecting the daemon (`relay://` URL)

The daemon is connected with one URL, parsed locally by `internal/relay/connecturi` and never fetched, so the secret never
sits on an `https://` URL:

```
relay://<host>[:<port>]/<host-id>?secret=<hex>[&fingerprint=<hex>][&method=grpc|socket]
```

- No port means 443. The port is the port of the chosen transport; neither port is derived from the other.
- `method=grpc`, or no `method`, dials native gRPC. `method=socket` dials the grpc-web WebSocket transport at that host and
  port. Any other value is refused. Both use the same host id, secret and fingerprint.
- `secret` is required. A `fingerprint` is pinned; without one the certificate is verified against the system roots and
  nothing is ever pinned silently.
- `smind relay host new|rotate <id> [--method grpc|socket]` prints the URL, and the desktop host screen offers the same two
  choices. `smind relay connect '<url>'` and the desktop "Connect this daemon" paste field consume it; the saved
  `method` decides how `smind serve` dials.
- `smind relay connect [--relay <addr>] [--yes]` (with no positional arguments) enrols a daemon automatically against a
  relay running with `--open-enrolment` (default `relay.spacingmind.com:443`, or `SMIND_RELAY_ADDRESS`). It refuses to
  enrol if no daemon password is set (`smind set-password`), displays a consent notice before connecting (`--yes` accepts
  non-interactively without silently pinning untrusted certificates), calls the additive `Enrol` RPC, and stores the
  server-generated host id and secret in `relay-connect.json` with mode `0600` (empty fingerprint in CA mode).
- The public host `relay.spacingmind.com` (native gRPC on 443) is desktop-only for now. `smind relay offer` refuses a mobile
  or browser offer there instead of inventing port 444; `--desktop` offers carry the native address. On any other relay a
  mobile offer from a `method=grpc` connection uses the native port + 1, and from a `method=socket` connection the saved
  WebSocket address as is.

### Admission (relay <-> daemon)

Admission is its own state machine, separate from E2EE: passing one never implies the other (ADR-0011).

- The relay is reached over TLS. The daemon pins the relay's certificate fingerprint at pairing time.
- Each relay host has a random secret. The relay stores only a derived value. The daemon proves knowledge of the secret with a
  SCRAM-style challenge-response over a transcript (protocol version 2), so the secret is never sent after pairing and the
  stored value alone cannot forge a proof. Challenges expire after 30 seconds and the number outstanding is bounded
  (`internal/relay/admission`).
- A connection is bound to exactly one workspace. A frame for any other workspace is rejected.
- `smind relay workspace` manages workspaces; `relay.maxDevices` (default 16) caps devices connected at once.

### End-to-end encryption (client <-> daemon)

Protocol version 2 (ADR-0035). The daemon is the responder with a static X25519 key; every client is the initiator.

- Handshake: a Noise-NK-shaped exchange with ephemeral keys on both sides and key confirmation, hand-built from X25519, HKDF,
  HMAC-SHA256 and ChaCha20-Poly1305. The client pins the daemon's public key from the pairing offer.
- Frames are length-prefixed (types hello, ready, data; at most 1 MiB; at most 128 bytes during the handshake). Data frames
  carry a counter and are authenticated.
- No older version is implemented; there is no negotiation and no downgrade.
- Implementations: Go in `internal/relay/e2ee`, TypeScript in `web/packages/relay-client/src/e2ee.ts` (shared by web and mobile).

## Pairing and devices

1. A human on a direct local connection asks the daemon for an offer (`relay.offer.create`, or `smind relay offer`). The offer
   holds the daemon id, its public key and the relay endpoint. It travels in the URL **fragment**, so no server or access log
   sees it (`internal/relay/pairing`). It is shown as a link and a QR code.
2. The offer also opens an approval window (default 10 minutes, one slot).
3. The client opens the offer, connects through the relay and sends a `device_hello` signed with its own Ed25519 device key.
4. A device first seen inside the window becomes *pending* and a human approves it (`relay.device.approve`,
   `smind relay devices`). Devices can be listed, renamed and revoked (`internal/relay/devices`, `internal/wsapi/relay_devices.go`).
5. `relay.device.*` and `relay.offer.create` are refused to relay sessions and to agents: only a direct local human may call them.
6. Revoking a device also deletes the view the daemon kept for it (#1143; see "Restoring the view on reconnect" in
   [ui.md](ui.md)). A device's stored view is keyed by its verified device id, so one device never reads another's.

Peers that send no `device_hello` are refused unless `relay.legacyDevices` is set, which turns device security off for that
route. If a daemon password is set, every relay device must also supply it; with none set, approval alone admits a device
(the daemon logs a warning).

A copied machine image shares the daemon's key pair, relay enrolment and paired devices. With an instance id set
(`instance.id` / `SMIND_INSTANCE_ID`), a copy started under a new id makes a new key pair and forgets its devices and relay
enrolment; `smind identity reset` does the same by hand. See "Daemon identity and copied images" in `docs/architecture.md`.

## Clients over the relay

| Client | Code | Notes |
|---|---|---|
| Mobile | `mobile/` | scans the pairing QR (`mobile/app/pairing.tsx`), then speaks `wsapi` over the E2EE channel |
| Web (hosted) | `web/packages/ui/src/hosted`, `web/packages/relay-web` | browser keeps its device key locally and connects through gRPC-web |
| Desktop | `desktop/` | talks to a local daemon directly; Unverified: whether it also attaches to a remote daemon through the relay |

Each client has one E2EE session per device; the relay does no device-to-device forwarding.

## Hosted web client

A hosted build of the web UI (`web/packages/ui`, deploy config `web/packages/ui/wrangler.app.jsonc`) is a real client of a
daemon, not a demo: it connects through a relay with E2EE in the browser (ADR-0051, ADR-0052). The offer link for the browser
carries the offer in the fragment, so the hosting origin never receives it.

- The relay only serves gRPC-web to browsers whose `Origin` is on its allowlist. The default is `https://app.spacingmind.com`
  (`internal/relay/server.DefaultWebOrigin`); operators add origins and can drop the default
  (`internal/relay/server/origin.go`). Entries must be bare `http(s)://host[:port]` origins, with no path or credentials.
- Pairing screen (`web/packages/ui/src/components/pair/pair-screen.tsx`): states that the page is a remote for an existing
  sMind daemon and that browser pairing requires a self-hosted relay (the public relay refuses `smind relay offer --web`),
  with copyable `smind relay offer --web` and install commands and links to Getting started (`/docs/getting-started`),
  the relay docs (`/docs/mobile-and-relay`), and `spacingmind.com`.
- Scanning: the pairing screen has a "Scan QR" action that uses the browser's native `BarcodeDetector` and camera
  (`web/packages/ui/src/components/pair/browser-qr-scanner.tsx`). No decoder library is bundled and the camera is requested
  only after the person presses the action; the stream is stopped when scanning ends. Where `BarcodeDetector` or a camera is
  unavailable the screen shows the paste-the-link fallback. Unverified: a physical camera scan, and Firefox/Safari (which
  lack `BarcodeDetector` and take the fallback).
- Reconnecting: when the relay link drops the app stays mounted and a native modal `<dialog>` ("Reconnecting") covers it. It
  is shown in the browser top layer, so it also sits above a dialog that was already open (an ordinary overlay div cannot be
  raised above a native modal with z-index). Its `::backdrop` is a translucent overlay (`--color-overlay`) so the app stays
  visible behind it, and the status renders as a compact centred card rather than a full-screen surface. The compact card's status text contrast is
  guarded in both themes by the `reconnect_status_contrast` test
  (`web/packages/ui/src/hosted/hosted-app.test.tsx`); measured 6.00:1 (light)
  and 5.46:1 (dark) against the `--card` surface. It blocks focus,
  clicks and keys for everything below and cannot be dismissed with Escape; on recovery it closes, focus returns to the
  element that had it, and the app, including any open dialog and its typed state, is as it was. This covers the reconnecting
  and connecting states; if the daemon comes back asking for a password (or pairing is lost) the app is replaced by that
  card and open dialogs are not kept.
- Trust: a hosted page that holds keys is code the host serves. Unverified: the supported way for a self-hoster to avoid
  trusting the hosted origin (own relay and web build, own origin in the allowlist, default dropped).
- Unverified: the exact production relay address and the operator-side abuse limits of the official relay.

## Push notifications

The daemon sends mobile notifications through `internal/push` (ADR-0040).

- The notification text is sealed per device with ChaCha20-Poly1305 and a 32-byte key the phone gave the daemon at
  registration; the payload is padded and bound to the device id. The push service sees only an opaque blob, and the phone
  falls back to a generic message when it cannot decrypt.
- Delivery goes through the Expo push service (`internal/push/expo.go`); an optional token is `ExpoAccessToken` in config
  (prefer the `SMIND_EXPO_ACCESS_TOKEN` env var).
- Registration happens over the E2EE channel: `push.register`, `push.unregister`, `push.status`; `push.test` is an operator
  action (`internal/wsapi/push.go`).
- Kinds a device can subscribe to: `permission`, `question`, `needs_continue`, `done`, `error`, `stalled`. A question push says
  an agent asked and never what. The notifier rate limits per device.
- **Sources and durable dedupe (E5, #1274):** Push is a durable consumer (`push`) of the event journal (`internal/events`)
  with its own cursor in `event_consumers` and a SQLite `push_outbox` table (`internal/push/outbox.go`,
  `internal/push/consumer.go`). Terminal `run.status` transitions are written into `push_outbox` in the same transaction
  as the cursor advance; live-only events (`permission`, `question`, `stalled`, `automation.paused`) enqueue into the
  same outbox. Deduplication is enforced by `push_outbox.dedupe_key` (keyed on the notification key, shared across
  notifiers and restarts), and pending rows are drained on daemon startup so a notification survives a restart and is
  delivered once.
- Needs a development build of the mobile app, not Expo Go.

## SSH targets (no remote daemon, #1297, Discussion #1139)

A workspace or an individual task can execute on a remote Linux machine over plain SSH without installing a second `smind` daemon or pairing through fleet (`internal/sshtarget`).

- **Single local owner:** The local daemon remains the sole owner of tasks, approvals, permission policy, and run history. The remote host only holds the git worktree and runs the agent CLI.
- **Scope:** Linux hosts (verified via `uname -s` on worktree creation), the `claude-native` provider, and diff read-back over SSH for review.
- **Target format & storage:** Targets use `[user@]host:/abs/remote/repo` or `ssh://[user@]host[:port]/abs/remote/repo` (plus an optional remote `claude` executable path). Workspace defaults live in `workspace_ssh_targets`; each SSH task snapshots its target in `task_ssh_targets` at creation time so existing local tasks stay local and existing SSH tasks keep working even if the workspace default changes or is cleared.
- **Worktrees & diffs:** `workspace.Manager` creates the remote worktree at `<dir(repoPath)>/.smind-worktrees/<base(repoPath)>/<slug>` over SSH, records `base_sha`, reads unified diffs back over SSH (`git add -N .` + `git diff --no-ext-diff --no-textconv --no-color <base_sha>`), and checkpoints and removes the remote worktree on archive/delete (preserving the branch).
- **Streaming & local approvals:** `taskrunner.Runner` launches the remote Claude CLI through `smind`'s self-exec SSH launcher (`sshtarget.MaybeExec`, `SMIND_SSH_EXEC`), piping the CLI's NDJSON stream directly over `ssh -T`. Permission requests (`can_use_tool`) travel over that stdio pipe to the local daemon's decider and `permpolicy`, and the allow/deny answer travels back over the same pipe. Local MCP servers, hooks, and local provider credentials are never forwarded; the remote CLI uses its own remote login.
- **Credentials & host keys:** Every `ssh` invocation runs with `BatchMode=yes`, `StrictHostKeyChecking=yes`, `ForwardAgent=no`, `ForwardX11=no`, and `ClearAllForwardings=yes`. Credentials come solely from the user's SSH agent and `~/.ssh/config`; `smind` never stores SSH keys, passphrases, or passwords (and rejects `ssh://user:pass@...` URLs).
- **RPCs & CLI:**
  - `workspace.sshTarget.get` (any non-agent), `workspace.sshTarget.set` and `workspace.sshTarget.clear` (Human-only, direct-local-only, listed in `permpolicy.HumanOnlyRPCs`).
  - `task.create` accepts optional `sshTarget` and `sshClaude` fields (Human-only, direct-local-only) to bind a single task to an SSH target.
  - CLI: `smind workspace ssh <workspaceId> [set <target> [--claude <cmd>] | clear]` and `smind task new <workspaceId> <title> --ssh-target <target> [--ssh-claude <cmd>]`.
