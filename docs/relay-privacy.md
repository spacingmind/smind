# Relay privacy

What a smind relay can and cannot see, how enrolment credentials are handled, and how long relay metadata is retained. See [remote-access.md](remote-access.md) for the encryption and pairing design, and [relay-ops.md](relay-ops.md) for server configuration and limits.

## End-to-end encryption

The relay is a dumb ciphertext pipe (`internal/relay/server`). Every daemon-to-device session is end-to-end encrypted with protocol version 2 (`internal/relay/e2ee`):

- **Key agreement:** a Noise-NK-shaped exchange using the daemon's static X25519 key (pinned by the client from the pairing offer URL fragment, which never leaves the client in HTTP requests) and fresh ephemeral X25519 keys on both sides, derived with HKDF and confirmed with HMAC-SHA256.
- **Transport encryption:** ChaCha20-Poly1305 authenticated frames with per-direction monotonic counters.
- **Zero plaintext access:** the relay never holds your daemon's E2EE private key, never holds a device's Ed25519 key, and cannot read, modify, or forge prompts, code, diffs, tool outputs, or daemon passwords.

## No accounts and one-time enrolment secrets

Open enrolment (`smind relay connect`, `internal/relay/server/enrol.go`) requires **no user account, email address, or sign-up**:

- The relay generates a random host identifier (`h_` + 26 lowercase base32 characters) and a random 256-bit admission secret.
- The raw secret is returned **once** in the `Enrol` response with `Cache-Control: no-store`.
- The relay persists **only** `StoredKey = SHA-256(secret)` in `workspaces.json` and never logs the raw secret. Holding `StoredKey` alone cannot forge a SCRAM-style admission proof (`internal/relay/admission`).
- On the daemon, `smind relay connect` requires a daemon password first (`smind set-password`), displays a consent notice before connecting, verifies the relay certificate (never silently pinning an untrusted certificate), and stores the credentials in `relay-connect.json` with mode `0600` (`internal/securefile`).

## What metadata the relay does see

To route encrypted frames and prevent abuse, the relay necessarily observes connection metadata:

- **Client IP address** (for per-IP enrolment rate limits, concurrent-attempt limits, and operator IP bans; extracted from proxy headers only for explicitly configured trusted proxy CIDRs).
- **Relay host ID** (`h_...`), opaque **device IDs**, and opaque **session IDs** in frame envelopes so it can pair daemon and device streams on the same route.
- **Connection timing, frame counts, and ciphertext byte sizes** (for liveness, bounded reconnect buffering, and per-host throughput/soft-cap accounting).
- **Host lifecycle timestamps** (`created_at`, `last_admitted_at`) used solely to garbage-collect inactive hosts.

The relay does **not** see your workspace names, repository paths, git branches, file contents, agent messages, or daemon password.

## Retention and garbage collection

- **Unused self-enrolled hosts:** deleted automatically if never admitted within **24 hours** (`--unused-host-ttl`).
- **Idle hosts:** deleted automatically after **90 days** without an admission and with no live stream (`--idle-host-ttl`).
- **Reconnect buffers:** held in memory only, bounded per route (200 frames / 4 MiB per side; a sender is held back instead of evicting while the receiving side is attached, see [relay-ops.md](relay-ops.md#slow-devices-backpressure)), and garbage-collected **5 minutes** after both sides disconnect (`DefaultRouteGrace`). No ciphertext is ever written to disk.
- **In-memory rate-limit windows:** per-IP enrolment timestamps expire automatically after 24 hours.
- **Stopping use:** delete `relay-connect.json` (or run `smind identity reset`) on the daemon to stop dialling the relay; the idle host record is collected automatically after the idle TTL, or immediately by an operator with `smind relay host rm <id>`.

## Self-hosting option

You never have to use a hosted relay. Anyone can run `smind relay` on their own machine or server (see [relay-ops.md](relay-ops.md)), or connect directly over a private network such as Tailscale (see [remote-access.md](remote-access.md)).
