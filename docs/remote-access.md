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

## The relay

A relay is a dumb pipe. The daemon dials out to it, a client dials in, and the relay forwards opaque frames between them. It
never holds a session key or sees plaintext (`internal/relay/server`). Anyone can self-host it with `smind relay`; the
subcommands are `host`, `workspace`, `connect`, `offer` and `devices`.

| Part | Path | Role |
|---|---|---|
| Relay server | `internal/relay/server` | gRPC service (`internal/relay/relaypb`), also gRPC-web for browsers; bounded reconnect buffer and one bounded queue per side |
| Admission | `internal/relay/admission` | decides which workspace a connection is bound to |
| Daemon client | `internal/relay/client` | TLS with a pinned relay fingerprint, admission, then the encrypted data stream |
| Bridge | `internal/relay/bridge` | daemon side: accepts device sessions and serves `wsapi` over them |
| E2EE | `internal/relay/e2ee` | handshake and data frames |
| Devices | `internal/relay/devices` | registry of paired devices (Ed25519 identities) |
| Pairing | `internal/relay/pairing` | offer encoding, deep link and QR code |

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

Peers that send no `device_hello` are refused unless `relay.legacyDevices` is set, which turns device security off for that
route. If a daemon password is set, every relay device must also supply it; with none set, approval alone admits a device
(the daemon logs a warning).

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
- Scanning: the pairing screen has a "Scan QR" action that uses the browser's native `BarcodeDetector` and camera
  (`web/packages/ui/src/components/pair/browser-qr-scanner.tsx`). No decoder library is bundled and the camera is requested
  only after the person presses the action; the stream is stopped when scanning ends. Where `BarcodeDetector` or a camera is
  unavailable the screen shows the paste-the-link fallback. Unverified: a physical camera scan, and Firefox/Safari (which
  lack `BarcodeDetector` and take the fallback).
- Reconnecting: when the relay link drops the app stays mounted and a native modal `<dialog>` ("Reconnecting") covers it. It
  is shown in the browser top layer, so it also sits above a dialog that was already open (an ordinary overlay div cannot be
  raised above a native modal with z-index). It blocks focus, clicks and keys for everything below and cannot be dismissed
  with Escape; on recovery it closes, focus returns to the element that had it, and the app, including any open dialog and its typed state, is as it was. This covers the reconnecting and connecting states; if the daemon comes back asking for a password (or pairing is lost) the app is replaced by that card and open dialogs are not kept.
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
  an agent asked and never what. The notifier dedupes and rate limits per device.
- Needs a development build of the mobile app, not Expo Go.
