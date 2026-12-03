---
v: 1
milestone: Desktop pairing through a native gRPC relay
base: origin/develop
planRef: '#1133'
acs:
  - id: AC1
    text: Desktop CLI and direct-local host UI offers carry the configured native host:port and method grpc, including any port 443 relay.
    covers:
      tests: [TestCreateURL_DesktopOfferOnPublicHostCarriesNativeAddress, TestRelayOfferDesktop, Test_relay_offer_create_desktop]
      mutations: [native]
  - id: AC2
    text: Mobile and browser public-host offers still refuse and self-hosted offers retain their grpc-web address.
    covers:
      tests: [TestCreateURL_MobileOfferOnPublicHostRefused, TestRelayOfferDesktop]
  - id: AC3
    text: Desktop parsing uses native addresses verbatim, preserves TLS pins, rejects malformed transport fields, and accepts old version-1 grpc-web offers.
    covers:
      tests: [pairing_offer_native_address_used_verbatim, pairing_offer_legacy_grpc_web_derives_native, pairing_offer_rejects_invalid_native_transport]
      mutations: [desktop-address]
  - id: AC4
    text: Host UI can request desktop offers and docs explain pairing a second desktop on the public host.
    covers:
      commands: [web, docs]
      frames: [desktop-create, desktop-offer]
tests:
  - name: TestCreateURL_DesktopOfferOnPublicHostCarriesNativeAddress
    run: go test ./internal/relay/pairing -run '^TestCreateURL_DesktopOfferOnPublicHostCarriesNativeAddress$' -count=1
  - name: TestCreateURL_MobileOfferOnPublicHostRefused
    run: go test ./internal/relay/pairing -run '^TestCreateURL_MobileOfferOnPublicHostRefused$' -count=1
  - name: TestRelayOfferDesktop
    run: go test ./cmd/smind -run '^TestRelayOfferDesktop$' -count=1
  - name: Test_relay_offer_create_desktop
    run: go test ./internal/wsapi -run '^Test_relay_offer_create_desktop$' -count=1
  - name: pairing_offer_native_address_used_verbatim
    run: cargo test --manifest-path desktop/daemon-client/Cargo.toml pairing_offer_native_address_used_verbatim
  - name: pairing_offer_legacy_grpc_web_derives_native
    run: cargo test --manifest-path desktop/daemon-client/Cargo.toml pairing_offer_legacy_grpc_web_derives_native
  - name: pairing_offer_rejects_invalid_native_transport
    run: cargo test --manifest-path desktop/daemon-client/Cargo.toml pairing_offer_rejects_invalid_native_transport
mutations:
  - id: native
    file: internal/relay/pairing/create.go
    change: Replace the desktop native address with relay.example.test:442.
    expectFail: [TestCreateURL_DesktopOfferOnPublicHostCarriesNativeAddress]
  - id: desktop-address
    file: desktop/daemon-client/src/relay/pairing.rs
    change: Ignore the native address and always derive the address from the legacy relay field.
    expectFail: [pairing_offer_native_address_used_verbatim]
commands:
  - id: web
    run: cd web/packages/ui && bun run test src/components/settings/web-pair-dialog.test.tsx src/components/settings/relay-devices-group.test.tsx src/components/settings/add-relay-link.test.tsx src/components/pair
    timeoutSec: 300
  - id: docs
    run: go test ./cmd/smind -run '^TestCLIReferenceMatchesHelp$' -count=1
    timeoutSec: 300
frames:
  - id: desktop-create
    surface: Desktop host pairing dialog
    state: before creating link
    viewport: [1000]
    theme: [light, dark]
    harness: "In YOUR OWN worktree only: resolve its absolute path. Run RELAY_FRAMES_OUT=/Users/lounguyen/.smind/dogfood/1133/validator-frames node /Users/lounguyen/.smind/dogfood/1133/frames.mjs with that worktree as cwd. The harness imports production components using absolute paths resolved from cwd, starts a local Vite server and closes it in finally. It uses an in-memory RPC fixture, no daemon/relay files. Open light-create.png and dark-create.png and compare both. If dependencies are absent run bun install --cwd YOUR_ABSOLUTE_WORKTREE/web."
  - id: desktop-offer
    surface: Desktop host pairing dialog
    state: link created
    viewport: [1000]
    theme: [light, dark]
    harness: "Reuse the same capture; open light-offer.png and dark-offer.png under /Users/lounguyen/.smind/dogfood/1133/validator-frames. Confirm readable link, QR, password warning and approval explanation. No need to start another harness."
writeScope:
  paths: [internal/relay/pairing, internal/wsapi/relay_offer.go, internal/wsapi/relay_offer_test.go, cmd/smind/relay.go, cmd/smind/relay_offer_test.go, desktop/daemon-client/src/relay, desktop/src-tauri/src/commands.rs, web/packages/ui/src/components/settings, public-docs/mobile-and-relay.md, public-docs/cli-reference.md]
limits:
  maxMinutes: 45
  budgetUsd: 5
---
Size: L (6): scope 2, PRs 1, risk 2, decisions 0, verify 1.
Spec: #1133. Keep offer v1. Add optional `native` (configured host:port) and
`method` (`grpc`) fields for desktop offers. Preserve the legacy `relay` URL
(and native+1 value where available); on gRPC-only 443 it is the native HTTPS
endpoint, never an invented :444. Old offers omit both new fields. New desktop
clients use native when both fields are present; no version bump or persisted
pairing format change. Desktop links are for updated desktop clients.
Keep the direct-local-human API gate and the existing browser default.

Validator MUST run only in its own scratch worktree. Resolve that worktree's
absolute path first, use absolute file/manifest paths for all reads and edits,
and never operate in the Lead worktree or live relay/config. Export
TMPDIR=/Volumes/SN7100/Coding/.local/tmp and GOMAXPROCS=4. Serialize cargo builds.
