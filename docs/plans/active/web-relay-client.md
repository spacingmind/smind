# app.spacingmind.com becomes a real web client (browser, relay, E2EE v2)

Status: active. Size L, split into four sequential pull requests (not stacked). High-risk for PRs 1-2 (key handling, a shared package both apps ship, the wire client): validation contract and validator on the exact head, two fresh reviewers, the Lead's own mutations on committed code. Resolves [ADR-0052](../../decisions/0052-hosted-web-app-and-official-relay.md) for Phase 1 and supersedes [ADR-0051](../../decisions/0051-web-demo-mode-and-app-spacingmind-com.md).

## Decided by the Human (2026-11-28)

| | Decision |
|---|---|
| H1 | **Yes**: a hosted web app for real daemons. |
| H2 | **Option A**: browser to relay, E2EE v2 in the browser. No direct mode. |
| H3 | Built against the Human's **self-hosted relay** first (the one mobile uses through a Cloudflare Tunnel). `relay.spacingmind.com` stays parked. The relay URL comes from **pairing** (a link or QR), like mobile. |
| H5 | A web device gets **the same capabilities** as a paired mobile device (no narrower tier). |
| H6 | The device key is a WebCrypto **non-extractable** key in IndexedDB. If the browser evicts it, the person **re-pairs**. |
| H7 | **The demo is dropped entirely.** ADR-0051 is superseded. Remove demo mode and its build. The release workflow's `deploy-demo` job deploys the real app bundle to app.spacingmind.com. The demo size gate moves to the app bundle (Lane B's Astryx size-ratchet decision also applies: temporary raised limits, then ratchet, ADR-0064). |

**Still open for the Human, with recommendations** (recorded in the ADR-0052 update):

- **H4 minimum trust measures** (hosted JavaScript holds keys): recommend (1) immutable, versioned builds, (2) a published bundle hash per release (in the release notes and on the app's about screen), (3) a one-line disclosure at pairing ("this page's code is served by app.spacingmind.com; pair only if you trust it; you can host the same bundle yourself").
- **H10 relay Origin policy**: recommend an allowlist: `app.spacingmind.com` plus operator-configured origins (today the relay accepts any Origin because admission is the gate; that is kept as the default for non-browser clients and the allowlist applies to requests that carry an `Origin`).
- **H14 analytics**: recommend none.

## What the code gives us (read first)

| Fact | Where |
|---|---|
| The relay client is pure TypeScript (`@noble/curves`, `@noble/ciphers`, `@noble/hashes`), 3,271 lines in `mobile/src/relay/`, tested against Go-generated vectors (`internal/relay/e2ee/testdata/e2ee_v2_vectors.json`). Only `deviceKeyStore.ts`, `platformKeyStore.ts`, `platformRandom.ts` and `random.ts` touch React Native or Expo (secure store, expo-crypto). | `mobile/src/relay/` |
| The wire client takes a `SocketLike`; `WsClient` already runs over any `SocketLike`. | `web/packages/ui/src/lib/ws-client.ts` |
| The relay's grpc-web listener accepts any `Origin` today (admission is the gate). A browser needs a CA-verified TLS relay; the Cloudflare Tunnel provides it. | `internal/relay/server/grpcweb.go` |
| A pairing offer is a link whose fragment carries `offer=<base64url JSON>` (`internal/relay/pairing/offer.go`); the person gets it from `smind relay offer` (link plus terminal QR). The fragment is never sent to a server. | `cmd/smind/relay.go`, `mobile/src/relay/pairing.ts` |
| The registry's `Device` has no class field. | `internal/relay/devices/registry.go` |
| The demo is a build mode (`vite build --mode demo`, `src/demo/**`, `scripts/check-demo-build.mjs`, `wrangler.demo.jsonc`) plus two workflows (`demo-build.yml`, `demo-deploy.yml`) and a `deploy-demo` job in the release workflow. | `web/packages/ui`, `.github/workflows` |

## Decisions

- **D1 One shared package, no fork.** Move the pure relay client out of `mobile/src/relay/` into `web/packages/relay-client` (a bun workspace member, name `@smind/relay-client`): `admission`, `base64`, `e2ee`, `grpcweb`, `keepalive`, `pairing`, `proto`, `varint`, `connectionStatus`, `RelayConnection`, `deviceIdentity` (the parts that need no platform API; `DeviceIdentity.sign` may return a promise and `buildDeviceHello` becomes async, so a WebCrypto non-extractable key can sign: the one interface change in PR 1), and their tests and the vector tests. The platform seams become interfaces the package defines and each app implements: `KeyStore` (device identity), `RandomSource`, `Storage` (daemon passwords or any per-daemon record), `SocketFactory`. Mobile keeps `platformKeyStore`/`deviceKeyStore`/`platformRandom` as its implementations; web gets WebCrypto/IndexedDB ones. Mobile imports the package through a `mobile/metro.config.js` (`watchFolders` plus `resolver.extraNodeModules`, plus `paths` in the tsconfigs and an alias for Vitest); the spike is **done** (2026-11-28): `expo export --platform ios` bundled a package outside `mobile/` that imports `@noble/hashes`, resolved from mobile's own `node_modules`. To keep mobile's 112 import sites unchanged, each moved module is left behind as a one-line re-export (`export * from '@smind/relay-client/...'`): no copy of the logic remains in `mobile/`, and mobile behaviour cannot change. **This is a cross-owner change** (`mobile/` has its own Lead): PR 1 touches mobile imports only, no behaviour, and mobile's own tests must pass unchanged.
- **D2 Crypto split.** noble for everything the existing vectors cover (X25519, HKDF, HMAC, SHA-256, ChaCha20-Poly1305): identical code path on web and mobile, one set of vectors. WebCrypto only for the **device identity key** (Ed25519 sign): generated `extractable: false`, stored as a `CryptoKeyPair` in IndexedDB (a structured-clone of a non-extractable key); the public key is exported raw and the daemon's device id is derived from it as mobile derives it. **No fallback to an extractable key:** a browser without WebCrypto Ed25519 gets "this browser cannot pair" (the floor is stated in the UI and the ADR; verify at build time: Chrome 137+, Firefox 129+, Safari 17+). Session keys live in JS memory regardless; non-extractability protects the identity key at rest and against exfiltration, not against hostile script on the same origin, and the ADR says so.
- **D3 Storage.** One IndexedDB database `smind-relay` (object stores `identity` and `pairings`). A pairing record holds the daemon id, the daemon public key, the relay URL and fingerprint and the admission secret **only as the existing mobile client stores it** (read `deviceIdentity.ts`/`daemonPasswords.ts` before choosing; never in localStorage; never logged). If the identity key is gone (browser eviction, cleared site data) the app says so and offers to re-pair; it never silently makes a new identity.
- **D4 Connection.** `RelayWebConnection` in web adapts `RelayConnection` to the `SocketLike` that `WsClient` takes, so the whole existing UI runs unchanged over the encrypted channel. Reconnect and resume reuse the shared client's keepalive and replay logic; the UI shows connecting, connected, reconnecting (with attempt), re-pair needed, and admission-refused (pending approval, revoked). One relay connection per browser tab; a second tab shows a clear "already open in another tab" state only if a real conflict is measured (not built unless needed).
- **D5 How the app knows it is a relay client.** The hosted bundle is the normal UI built for a host with no daemon: its connect step is the pairing screen and then the relay connection; the daemon-served build keeps its same-origin connection. A build constant `__SMIND_HOSTED__` (replacing `__SMIND_DEMO__`) selects the connect layer; the daemon-embedded and desktop builds drop the hosted code and the hosted build drops the same-origin token code (a build guard test, like the demo's).
- **D6 Pairing UI.** Paste a pairing link, or scan the QR with the camera (a small QR decoder library or the platform `BarcodeDetector` where present; camera permission is requested only on that action). Before connecting the screen shows the daemon fingerprint, the relay host and the one-line trust disclosure (H4). `smind relay offer` also prints the web link (`https://app.spacingmind.com/#offer=...`; the host is configurable with a flag for self-hosted bundles). Showing the web link/QR inside the daemon-served Settings UI is a follow-up, not in these PRs.
- **D7 "Marked web."** No wire change in Phase 1: the web client sends a device label of the form `Web · <browser> on <os>` (editable at pairing); the daemon's device list shows a "Web" chip for labels that start with `Web · `. A typed `class` field in the device hello is a follow-up (it changes the signed transcript, both vectors and the registry; recorded, not done here).
- **D8 Hosted bundle security.** Strict CSP (no inline script, `script-src 'self'`, `connect-src https: wss:` because the relay URL comes from pairing, `frame-ancestors 'none'`, no third-party origins), `Referrer-Policy: no-referrer`, the offer fragment removed from the address bar and history right after it is read (`history.replaceState`), no analytics (H14), a size and forbidden-string gate on the bundle (the demo gate, moved), immutable versioned deploys with the bundle hash published (H4).
- **D9 Out of scope.** A direct (browser to daemon) mode, the public relay, ToS and legal (H11-H13), the landing repository (below), mobile behaviour, Astryx components (Lane B).

## Coordination with Lane B (Astryx, Lead 774)

Lane B owns `web/packages/ui/src/components/ui/*`, theme and tokens, and the Vite and StyleX build. This item puts its UI in **new files** (`src/components/pair/*`, `src/lib/relay-web/*`) using the existing components and tokens. Two touch points that need Lane B or the Steward:

1. **`web/packages/ui/vite.config.ts` and `package.json` scripts** (PR 4: replacing the demo build mode with the hosted mode, moving the size gate). That is Lane B's build file. PR 4 waits for the Steward to route the change (either Lane B makes the two-line edit or approves mine); until then PR 4's spec is written and the removal of `src/demo/**` and the workflows can be prepared.
2. **The size ratchet** (ADR-0064): the hosted bundle's gate uses Lane B's temporary raised limits, then the ratchet.

## Landing repository (not touched here; for the Human to merge)

The landing page's "Try it live" link changes from the demo to the real app (or to a "Connect your daemon" explainer) in a landing-repo PR.

## Pull requests (sequential)

| PR | What | Size |
|---|---|---|
| 1 | The shared package: move the pure relay client to `web/packages/relay-client`, interfaces for the platform seams, mobile imports it (behaviour unchanged), the Go vectors run in the package's tests | M, high-risk (the mobile app ships it) |
| 2 | The browser client as a new package `web/packages/relay-web` (no UI): WebCrypto identity key, IndexedDB stores, `RelaySocket` (a `SocketLike` over the shared `RelayConnection`, so the existing `WsClient` runs unchanged), a controller (pair, resume, state, reconnect, re-pair), the offer-fragment helper; tests with Node's WebCrypto and `fake-indexeddb`, and integration tests against the real Go relay devharness (as mobile does); ADR-0052 Accepted for Phase 1 and ADR-0051 superseded (docs ride here). Real-browser coverage (true IndexedDB and WebCrypto in Chromium) arrives with PR 3's UI e2e | L, high-risk |
| 3 | The pairing and connection UI (pair screen, the states, re-pair after eviction, the "Web" chip in the devices list), `smind relay offer` prints the web link; browser frames | M |
| 4 | Remove the demo; the hosted build mode and its CSP/size/forbidden-string gate; the release workflow deploys the real bundle to app.spacingmind.com; the ADR-0051 follow-through | M (needs the Lane B routing above) |

## PR 3 design (decided while preparing it, 2026-11-29)

- **Hosted build mode precondition.** The browser frames and the hosted code path need `vite build --mode hosted` (`__SMIND_HOSTED__ = true`, output `dist-hosted`, no dev proxy). That is a change to Lane B's `web/packages/ui/vite.config.ts` and `package.json` scripts: it is **added alongside the demo mode in PR 3** (so both exist until PR 4 removes the demo) and **requested of Lane B through the Steward** (exact change in the PR 3 body and in the report). The new files it needs are mine: `scripts/vite-plugin-hosted-security.ts` (the demo security plugin's CSP with `connect-src https: wss:`), `scripts/check-hosted-build.mjs`, `src/vite-env.d.ts` (`__SMIND_HOSTED__`).
- **Connect seam (as built, simpler than first designed).** `HostedApp` (`src/hosted/hosted-app.tsx`, mounted from `main.tsx` only when `IS_HOSTED`) gates on the controller state and runs the unchanged `App` with `connect={connectHosted}`; `lib/reconnect.ts` and `lib/daemon.ts` needed no new hook (blocked states unmount the App, so its reconnect loop ends; `lib/daemon.ts` and `ws-client.ts` only gain a hosted guard so the same-origin token code is dropped from the hosted bundle). The text below is the first design.
- **Connect seam (first design).** `lib/daemon.ts` `connectDaemon()` is what App and the reconnect wrapper call. In the hosted build it becomes `connectHosted()`: take the singleton `RelayController` (new `src/lib/relay-web/controller.ts`, a thin holder around `@smind/relay-web`), `resume()` if needed, `await controller.socket()`, return `new WsClient(socket)`. The controller's non-connectable states throw a typed `RelayBlockedError(state)` (the analogue of `LoginRequiredError`): `unpaired` and `needs-repair` show the pair screen; `revoked`, `failed`, `pending`, `password` show a status card. `watchForReconnect` already stops on `LoginRequiredError`; it gains the same stop for `RelayBlockedError` through one generic `onBlocked` callback (a few lines in `lib/reconnect.ts`, not Lane B's). Transient states (`connecting`, `reconnecting`) are not errors: `socket()` waits through them, and a `RelaySocket` close makes `WsClient` close, which makes the existing wrapper dial again.
- **UI (new files only, existing components and tokens).** `src/components/pair/pair-screen.tsx` (paste a pairing link; the trust disclosure; fingerprint and relay host shown before connecting; "this browser cannot pair" for an unsupported browser), `relay-status-card.tsx` (pending approval with the command to run, password prompt, revoked, failed with the message, re-pair after eviction, reconnecting with attempt), and `use-relay-state.ts`. **QR scan decision:** the camera path uses the platform `BarcodeDetector` where it exists (Chromium) and otherwise says "paste the link"; no QR decoder library is added in this item (a dependency in `web/packages/ui/package.json` would touch Lane B's file and Firefox/Safari desktops paste anyway). The offer in the page address (`#offer=...`) is consumed at startup with `consumeOfferFromLocation` and offered to the pair screen pre-filled.
- **Devices list.** `relay-devices-group.tsx` shows a "Web" chip for a label starting with `Web · ` (D7); the web client's default label is `Web · <browser> on <os>` and editable at pairing.
- **CLI.** `smind relay offer --web` prints the web link (`https://app.spacingmind.com/#offer=...`) instead of the deep link on stdout (so `$(smind relay offer --web)` stays clean and the QR encodes it), `--web-url <base>` sets another origin (self-hosted bundle) and implies `--web`; the human notes on stderr mention `--web`. The default output is unchanged.
- **Frames** (browser, hosted build, light and dark, 1280 and 390, every state): pairing (empty, with a pasted link, invalid link, unsupported browser), connecting, connected, reconnecting, pending approval, revoked, failed, re-pair after eviction. A Playwright spec starts the real Go devharness (as the integration tests do) and serves `dist-hosted`; true IndexedDB and WebCrypto Ed25519 get exercised there for the first time.

## Acceptance criteria

PR 1
- AC1 The package contains every pure relay module and its tests; `mobile/` imports it and has no copy; the mobile unit tests pass unchanged and the Expo bundle resolves (`expo export`).
- AC2 The package's vector tests read `internal/relay/e2ee/testdata/e2ee_v2_vectors.json` and match the Go output byte for byte.
- AC3 The package imports no React Native, Expo or DOM-only API (a source test).

PR 2
- AC4 The identity key is generated non-extractable (`key.extractable === false`, `exportKey` on the private key rejects), persisted in IndexedDB, and reloaded across a page reload; no code path creates an extractable identity key; an unsupported browser fails with a typed error.
- AC5 No key material, session key, admission secret or offer payload is ever written to `console`, `localStorage`, `sessionStorage`, a cookie, an error message or the address bar after the fragment is consumed (a spy test over a full pair, connect, reconnect run).
- AC6 Eviction (the stored identity deleted) is detected and reported as "re-pair needed"; a new identity is never created silently.
- AC7 Over a real Go relay and daemon hub (the devharness), the browser client pairs from an offer link, connects, calls `task.list`, receives a pushed event, survives a relay restart (reconnect and resume), and is refused with a clear state when the daemon revokes the device.
- AC8 `RelayWebConnection` satisfies `SocketLike` so `WsClient` runs unchanged; the same wsapi calls work over it as over the same-origin socket.

PR 3
- AC9 The pair screen accepts a pasted link and a QR scan, shows fingerprint, relay host and the trust disclosure before connecting, and clears the fragment from history.
- AC10 Every state has a frame in light and dark at 1280 and 390 (pairing, connected, reconnecting, re-pair after eviction, admission pending, revoked).
- AC11 `smind relay offer` prints the web link and still prints the unchanged deep link for mobile; the devices list shows the "Web" chip for `Web · ` labels.

PR 4
- AC12 No demo code, build mode, script, workflow, wrangler config or doc remains; the guard tests that pinned demo behaviour are removed or turned into hosted-build guards.
- AC13 The hosted build passes its CSP, forbidden-string and size gates; the release workflow deploys that bundle; the daemon-embedded and desktop builds contain no hosted code and the hosted build contains no same-origin token code.

## Test scenarios (named; Vitest `it(...)` or Go `Test_...` as noted)

PR 1: `relay_client_package_has_no_platform_imports`, `vectors_match_go_v2`, `mobile_imports_the_shared_package_only`, `mobile_bundle_resolves_the_shared_package` (command: `expo export`).
PR 2: `identity_key_is_non_extractable`, `identity_key_survives_reload`, `identity_key_missing_means_repair_not_new_identity`, `unsupported_browser_fails_typed`, `no_secret_reaches_console_or_storage`, `fragment_is_removed_after_pairing`, `relay_socket_is_a_socketlike_for_wsclient`, `reconnect_resumes_after_relay_restart`, `revoked_device_gets_a_clear_state`; real-relay integration (`*.node.test.ts`, `bun run test:integration`): `WR-01` pair and call and a pushed event, `WR-02` reconnect and resume, `WR-03` revoke; `WR-04` eviction is a unit test (a deleted identity record).
PR 3: `pair_screen_accepts_link_and_qr`, `pair_screen_shows_fingerprint_relay_and_disclosure`, `web_chip_for_web_labels`; Go `relay_offer_prints_the_web_link`; frames.
PR 4: `no_demo_code_remains` (a source guard), `hosted_build_has_no_same_origin_token_code`, `embedded_build_has_no_hosted_code`, `hosted_bundle_gates`.

## Mutations (each by the Lead on committed code; the validator and the reviewers repeat them)

M1 generate the identity key extractable -> `identity_key_is_non_extractable`. M2 log the admission secret on connect -> `no_secret_reaches_console_or_storage`. M3 create a fresh identity when the stored one is missing -> `identity_key_missing_means_repair_not_new_identity`. M4 break one byte of the shared HKDF label -> `vectors_match_go_v2`. M5 keep the offer fragment after pairing -> `fragment_is_removed_after_pairing`. M6 re-add an `react-native` import to the package -> `relay_client_package_has_no_platform_imports`.

## Staffing

GLM peers write the code from step-by-step briefs (profile 8, one commit per step, small steps: GLM stops at its output-token cap on big prompts); peer-sonnet only on a logged limit or failure; no Codex. At most two peers at a time. The Lead writes this spec and the contracts, reviews every diff, runs the mutations, takes the frames and writes the PR bodies. Two fresh reviewers and the validator on PR 1 and PR 2.

## Progress

- Spec written (first commit); the Metro spike done (a package outside `mobile/` bundles; shape: one-line re-export shims).
- PR 1 code by peers from step briefs on `peer-sonnet` (GLM was inside its logged plan window, reset 2026-11-28T18:43:20Z; runs `5665443674d2454afc1bc86634ff9d35` and `8eedeb8f8fbed8bfb6ba8070db269cfd`), one commit per step, each reviewed and cherry-picked by the Lead: the package and the mobile wiring plus leaf modules; the crypto and transport modules; the identity, passwords and the connection; the async signing seam; the guards. Mobile keeps `client.ts`, `platformKeyStore.ts`, `platformRandom.ts`, `useConnectionState.ts` and the node integration tests; the rest of `mobile/src/relay/` is one-line shims.
- Review round (two fresh reviewers on `peer-sonnet`): reviewer 1 proved a pure move (ten moved sources byte-identical, the two that differ are the async-signing seam; no test case lost or weakened); reviewer 2 found two P1 CI gaps, both fixed: `tsc` on a clean `npm ci` in `mobile/` could not find `@noble/*` for the package (the tsconfigs now map `@noble/*` to mobile's own `node_modules`; verified on a clean `git archive` copy with no `web/` install) and nothing in CI ran the package's tests or the Go-vector test (`mobile-check` now installs the web workspace and runs the package typecheck and tests, its path filter and the filter test include the package, `task test:web` and `lint` cover it). Also: a stricter platform guard (navigator, storage, Buffer, process, require, `node:` imports, relative imports out of the package) and a test that the `@noble/*` ranges match mobile's. Left as stated: an EAS device build was not run (see the decisions below), and stale `mobile/src/relay/...` path mentions in older docs and comments.
- PR 2 code by peers on `peer-sonnet` (GLM still inside its logged plan window, reset 2026-11-28T18:43:20Z; the same two failed runs as above), one commit per step, each reviewed and cherry-picked by the Lead: `relay-web` package + WebCrypto identity, IndexedDB stores and the re-pair rule, `RelaySocket` (the real `WsClient` runs over it in the tests), the controller + fragment helper + secrets rules, the devharness driver moved into the shared package (mobile's real-relay devices test re-run: 9 passed) and three real-relay integration tests (pair + call + pushed event; reconnect and resume; revoke), CI wiring. A deviation I accepted: `socket()` refuses at once only when called while the device is pending approval or needs a password; the wait itself goes on through those states (like `RelayConnection.whenConnected`).
- PR 2 review round (two fresh reviewers on `peer-sonnet`): reviewer 1 (keys and secrets) could not extract the key and found no leak, but proved two P1s in `pair()` (concurrent pairs left a leaked connection with an unstored identity; the new key was saved before the pairing, so a failed pairing save left the old pairing with a new unknown key) and weak, bypassable regex guards; reviewer 2 (adapter and lifecycle) proved with a live harness two P1s (the adapter answered `events.subscribe` locally with `null`, hiding the daemon's `unknown topic` error so a newer UI against an older daemon got zero events; `event.dropped` never reached the UI) plus duplicate delivery. All fixed with tests: the real `events.subscribe` answer is relayed (registration before the RPC so no early event is lost, released if it is rejected), per-topic idempotent dispatch and unsubscribe, `event.dropped` forwarded; key and pairing written in one IndexedDB transaction (`savePaired`); pair/resume/unpair run through one mutex and nothing reports connected while a connection is replaced; stored records are validated (a damaged or extractable record means re-pair, never connect); an invalid offer never echoes the payload; an offer in the query string is scrubbed and not accepted; a late IndexedDB open after a blocked one is closed; the guards are an AST scan with a table test of known bypasses.
- PR 2 Lead mutations: M1 (extractable true: the identity test and a new `generateKey` literal-false guard fail; the first guard missed a positional `true`, which is why the second was added), M2 (a `console.log` of the offer on connect), M3 (a fresh identity when the stored one is missing), M4 (the fragment left in the address bar): each fails its named test.
- Lead mutations on committed code, each fails its named test: M1 (the HKDF label changed: 6 vector tests fail), M2 (a `react-native` import in the package), M3 (a shim replaced by a copy).

## Validation

- Pending.

## Decisions and risks for the Human

1. **A cross-owner change in PR 1** (mobile imports the shared package): behaviour unchanged, but the mobile Lead and the Human should know before it merges.
2. **A hosted page holds E2EE keys.** Non-extractability protects the identity key at rest, not the session in use; the trust measures H4 are the answer; the ADR says it plainly.
3. **Browser floor** (WebCrypto Ed25519). A browser below it cannot pair; there is no weaker fallback by decision (D2).
4. **The self-hosted relay must have CA-verified TLS** (the Cloudflare Tunnel does); a plain `ws://` relay only works from a non-HTTPS page (the e2e).
5. **An EAS device build of mobile was NOT run** with the shared package outside `mobile/` (the reviewer could not confirm what EAS uploads; `expo export` bundles it). Run one `eas build --profile preview --platform ios` before the next mobile release; if it cannot see `../web/packages/relay-client`, add a prebuild copy step.
6. **PR 4 needs the Lane B routing** for `vite.config.ts` and the size gate.


## PR 3 progress and validation (2026-11-29)

- Built by: Codex (status card, controller holder, `useRelayState`, `HostedApp`, `connectHosted`, the e2e config and harness fixture, the devharness `-allowed-origin` flag), GLM (pair screen, hosted CSP, bundle hash and security plugin, `check-hosted-build`), peer-sonnet (the hosted e2e spec, after Codex ran out of credits and GLM hit its 5h window; run records cbe22f08..., 5a97c309...), the Lead (the Web chip, ADR-0052 record, fixes, mutations). Lane B added the hosted vite mode (8841ff337).
- Found by the first real-browser run (HW-05), invisible to unit tests: the shared relay client has no default CSPRNG (fail-closed), and nothing in the browser installed one, so pairing never started. Fixed: `installWebRandomSource()` (relay-web), installed by the controller holder; tests `web_random_source_*`, `get_relay_controller_installs_the_browser_random_source`. Also: Playwright's Chromium 131 has no WebCrypto Ed25519, so pairing needs Chrome 137+ and an Ed25519 probe now gates the pair screen (`relayCapable`, test `hosted_app_a_browser_without_ed25519_shows_the_unsupported_notice`); e2e runs in Chrome.
- Found by the first hosted build: `/api/token` and the direct daemon socket were still in the bundle (guarded now), the bundle hash was computed before `public/` was copied (now at `closeBundle`), the http:// gate flagged bare prefixes (fixed), and the ui's strict `tsc -b` rejected the shared relay-client sources (type-only imports).
- e2e (HW-01..09 in `web/e2e/specs-hosted`) run in Google Chrome 158, headless, against the hosted build and the real Go devharness relay: 36 tests pass over the four projects (light/dark at 1280 and 390); frames in `/tmp/web-relay-frames` (WEB-HARNESS: the screen was locked, so no REAL-WINDOW frames). True IndexedDB and WebCrypto Ed25519 ran for the first time.
- Lead mutations on committed code: M1 (Web chip) -> both chip tests fail; M2 (http: in connect-src) -> the CSP test fails; M3 (both daemon.ts guards removed) -> `check-hosted-build` reports `/api/token`; M4 (App rendered for revoked) -> two hosted-app tests fail; M5 (secret shown in the summary) -> the strengthened exact-summary assertion fails (the first version of the test did not catch it; strengthened); M6 (hash written before public/ is copied) -> hash mismatch. A first M3 (guard removed from fetchToken only) was a non-mutation (tree-shaking removes it anyway); redefined.
- Known and not ours: `astryx-wave0-scope` (Lane B guard) rejects any ui change; PR 3 cannot go green on it until Lane B retires or scopes it.
- Not in PR 3 (PR 4): immutable versioned deploys, publishing the bundle hash in the release, feeding `buildId` to the pair screen, the demo removal, the deploy workflow.
