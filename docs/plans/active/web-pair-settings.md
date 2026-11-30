# Pair a web browser from daemon Settings

Status: active. Size M per Human brief; security/UI validation contract required. Owner: Lead A, task 936. Separate PR to develop from the plan audit #1042; no merge.

## Acceptance criteria

- AC1 Settings → Daemon → Paired devices offers “Pair a web browser” on a direct local human connection. It creates a default `https://app.spacingmind.com/#offer=...` link, supports a self-hosted web URL under the CLI URL rules, and displays the link plus a client-rendered QR.
- AC2 `relay.offer.create {web:true, webUrl?}` is human-only AND direct-loopback-only. Refuse run-scoped/MCP, relay, fleet, plugin, non-loopback and forwarded loopback callers before accessing offer secrets or opening a window. No new remote-management exception.
- AC3 CLI and RPC share offer construction through internal/relay/pairing; existing CLI mobile/web URLs and QR behavior remain compatible. The daemon uses the configured relay and persisted E2EE identity and opens the existing default 10-minute, one-new-device approval window.
- AC4 Display the CLI password/rotation/E2EE warning plus hosted-page trust disclosure. Describe expiry honestly: automatic approval expires after ten minutes or one new device; the shared admission link remains usable with manual approval and is revoked only by rotating the host secret. No new one-time token or wire format.
- AC5 Keep the offer only in mounted dialog state, never query/mutation caches, storage, logs, events or URL/history. Closing/unmounting clears it, including a response arriving after close. The UI removes the active link and QR when the approval window expires and allows an explicit fresh offer. Errors use fixed text, never RPC payloads.
- AC6 QR encoder is already present or a small MIT/BSD dependency, loaded only when the dialog is opened. Record package/license and built raw/gzip chunk impact; no initial-bundle increase from the encoder. No hosted ratchet changes.
- AC7 Light/dark frames at 1280 and 390 under `~/.smind/dogfood/web-pair-settings/`; Lead inspects them. Verify PASS, three mutations killed, fresh peer-codex security review, exact-head validator pass (profile 5, load <12 and no concurrent validator).

## Named test scenarios

Go: `Test_relay_offer_create_direct_loopback`, `Test_relay_offer_create_refuses_origins` (subtests run, relay, non-loopback, forwarded), `Test_relay_offer_create_closed_surfaces` (MCP/run-scoped, plugin, fleet), `Test_relay_offer_create_shares_cli_pairing`, `Test_relay_offer_create_does_not_log_offer`. Existing `cmd/smind` relay-offer tests remain green.

Web in `web-pair-dialog.test.tsx`: `pair_web_shows_link_qr_trust_and_expiry`, `pair_web_uses_configured_origin`, `pair_web_discards_offer_on_close_and_late_response`, `pair_web_hides_expired_offer`, `pair_web_refusal_has_no_secret`, `pair_web_never_logs_or_persists_offer`. Existing `relay-devices-group.test.tsx` covers local action and relay read-only state. Frame loop: `WP-01` opens real daemon Settings and generates the offer, four projects (light/dark × 1280/390), scratch SMIND_HOME only.

## Decisions

- Follow ADR-0052 D6 and ADR-0062 direct-local gate family, with handler checks plus closed caller catalogs. Existing approval window, registry, admission credentials and CLI warning semantics are reused.
- Response contract: `{url:string, expires_at:string, remaining:number, warning:string}`. `expires_at`/`remaining` describe the approval window, not credential validity. `warning` is the shared CLI warning. Errors contain no secret value or raw config fragment. RPC default web=true if absent; reject web=false (the Settings RPC is for web offers).
- Client action lives in RelayDevicesGroup. The dialog calls the current client directly, avoiding React Query caches. A late response is ignored after closure; do not expose the value in errors. QR is black on white for scanning in both themes, with a quiet surrounding dialog using existing typography, spacing and focus behavior. A white QR panel is the sole visual emphasis.
- Offer creation service lives in pairing (extract CLI construction and URL validation); daemon wiring injects it into wsapi without permitting reads of config through RPC. Keep offline CLI fallback. Match current URL acceptance; reject credentials in new web URL validation if safely compatible.
- No fixes for the old hosted scanner/reconnect frame gaps in this item. No real ~/.smind DB/config writes; orchestration uses the existing daemon API only. Sandbox data, evidence and PIDs live under dogfood. Never merge, stash, force-push or rewrite history.

## Staffing

Lead owns spec, contract, integration, adversarial review, mutations, frames, own verification and PR. Human requested independent Go (peer-codex 10) and web (peer-glm 8) worktrees in parallel, at most two. Fresh security reviewer: a new peer-codex context on exact integrated head. peer-sonnet 6 last fallback; Antigravity out of quota per brief. Record actual fallback truthfully.

## Progress

- First real-daemon browser run failed in all four projects: Daemon Settings was registered only for desktop, making the accepted group-level action unreachable in the required web build. Lead added `pair_web_daemon_section_registered_in_browser`, observed it fail, then registered the web Daemon section with only RelayDevicesGroup (no desktop status/process API calls). The earlier full verify was stopped as stale while this missing integration was fixed (exit 143; no PASS claimed). Existing desktop rendering remains gated. This is a Lead integration fix after accepting the bounded peer slice; fresh review covers it.

- ACCEPT web peer candidate through 5766f6442: Lead read all six changed files, cherry-picked three commits, independently ran 24 focused tests (PASS), and killed M3 (do not clear expired offer). Dialog response stays out of Query caches, fixed errors suppress payloads, closure generations reject stale responses, including expiry during flight. Peer bundle evidence copied from temporary output to dogfood; Lead integrated bundle graph check confirms no initial encoder import. Dependency qrcode-generator 2.0.4 is MIT; package 190,716 bytes compressed / 555,539 unpacked, combined lazy dialog+encoder chunk 25,555 raw / 9,554 gzip on peer build. No encoder in static entry imports/modulepreloads. Staffing: GLM quota failure, then Codex credit failure, then fresh Codex resume; no Sonnet/Antigravity fallback.

- ACCEPT Go peer candidate through 2ebe5b8d7: Lead read all nine changed files, cherry-picked all five commits, ran the named Go checks (wsapi/CLI/pairing passed; permpolicy filter had no matching scenario, covered by peer's full suite), and killed M1 (drop atMachine gate) and M2 (log URL) on integrated committed code. Fixed-error paths and proxy-aware origin gate precede creator/registry effects. Go peer reports full four-package suite and vet PASS; LAN subtest was explicitly opt-in skipped. Integrated onto updated develop including merged audit #1042, without stacking.

- Resume authorized by Supervisor after provider limits: Go run 636374b2504da9ae07706c3c54ad0f00 ended on Codex workspace credits with four commits through 1397b3e70, no structured handoff; web run 29d70166902595273f3a699166d164f3 ended on the same limit with uncommitted dialog/action work. Lead inspected both diffs; neither candidate accepted yet. Both resume in fresh peer-codex 10 chats, preserving commits and uncommitted work. GLM is still cooling down (~00:05 local); no queued retries on either old Codex chat. No Sonnet/Antigravity fallback used.

- Staffing switch (Supervisor 2026-11-30): GLM task 938/run f5a6914955853d73bbf3e1de7f15fb41 hit its five-hour window (reset 17:06:12Z / 00:06 local), with zero commits and a clean worktree. Canceled its scheduled retry 760 to prevent a second writer. New chat 1129 on task 938 uses peer-codex 10 with the same web brief. Go task 937 remains independent; no overlapping write scopes. No Antigravity or Sonnet fallback used.

- Read full web-relay-client plan, workspace protocol, ADR-0062, CLI construction and Settings device group before code. Wrote acceptance criteria and validation contract first.
- Go task 937 (peer-codex 10) and web task 938 (peer-glm 8) have independent write scopes and the fixed RPC result contract. Parent uses feat/web-pair-settings based directly on develop, separate from audit PR branch; no stacking.
- Item 1 audit #1042 leaves web-relay-client active (AC9 scanner not wired; AC10 reconnect frames optional); Origin-policy plan complete.

## Queue after this PR (Supervisor, 2026-11-30)

A third, separate PR against develop closes web-relay-client AC9 and AC10 after Settings pairing. AC9: wire real browser scanning from HostedApp/PairScreen using platform BarcodeDetector, request camera permission only on the scan action, and show the paste-link message when unsupported. No QR decoder dependency. Browser tests inject BarcodeDetector at window level and drive the actual camera/scanner path; no fake scan prop. AC10: explicitly drive socket drop and deterministically capture the reconnecting card in light/dark at 1280/390, durable under `~/.smind/dogfood/web-relay-ac10/`. Fill the web-relay-client Validation section and archive that plan plus its four contracts in the same third PR, after the criteria are verified. Spec/contract for that item will be written before its code; no implementation in this PR.

## Validation

- ACCEPT fresh peer-codex review #939 of `f0c7664dba6af7d5916f4cde697ea85d5f401fe6`: no findings. Lead read the structured report and assertion-failure evidence, checked the detached worktree was clean with no diff, and confirmed all mutations were restored. Reviewer independently ran focused Go checks, 89 Settings tests, M1-M3, restored checks and frame/hash inspection. Review did not independently run full verify/browser/hosted build; it inspected those Lead artifacts. No dedicated concurrent-caller/changed-daemon negative test; registry locking and shared persisted identity were inspected. No code changed after the reviewed commit.

- Real daemon WEB-HARNESS browser loop WP-01: four projects PASS (light/dark × 1280/390), QR/link/warnings/expiry and close/reopen checked. Lead inspected all four PNGs under dogfood. Narrow dialog intentionally scrolls; companion `*-details.png` frames capture lower content.
- Registration integration regression: test was observed red before exposing Daemon Settings to web; 48 section/group/dialog tests pass after. Existing nav assertion assumed Connection was desktop-only; updated it for the required new browser Daemon section, with desktop connection-switching still absent; all 41 settings-screen tests pass.
- M1, M2, M3 independently killed by Lead on committed integration; logs `M1.log`, `M2.log`, `M3.log`. Integrated lazy graph: dialog+QR 25,575 B raw / 9,557 B gzip, absent entry static imports and modulepreloads (`lead-bundle.json`).

- Contract 124, version 1 accepted before code (9f9be48aff33bb224107d323ab93c99d44bc41c313d9d85dba292c7381186277).
- Pre-implementation develop verification (logs `~/.smind/dogfood/web-pair-settings/verify-docs/`): build PASS; test FAIL; lint not run; VERIFY: FAIL. Existing UI tests timed out (Open-in-editor, Shortcuts, App Settings); load reached 45. Stopped only the recorded task-test tree (PIDs in `aborted-test-pids.json`). This does not count as verification. Diagnose with bounded workers; no unrelated fixes in this item without evidence.
- Focused baseline diagnosis: unchanged Open-in-editor, Shortcuts and App Settings files all pass with `VITEST_MAX_WORKERS=2` (35 tests, 5.06s; log `baseline-timeouts-bounded.log`). This supports worker oversubscription as the cause of the first run; it does not replace the failed full verification. Use bounded workers for the eventual full rerun.
- Hosted build passes CSP/hash/forbidden-string/size gates (`hosted-build.log`); e2e TypeScript and no-sleep checks pass.
- First completed integrated UI suite: 6095 pass / 2 fail (old desktop-only nav expectation and QR hex-color guard). Both fixed narrowly: updated the required web nav assertion and moved invariant QR paper/ink colors to index.css tokens. The focused color/nav/dialog checks pass 51/51. A fresh full verification is required; do not count the failed run as PASS.
- Final own verification on code head `74de0b3323e182fe715474b4281bebc26326bc1f`: build PASS; test PASS; lint PASS; VERIFY: PASS. UI 6097/6097 (558 files), relay-client 232/232, relay-web 33/33, all Go packages and repository scripts pass. Full logs `verify-ready/`, summary `verify-ready-summary.log`. Hosted gate on this code passes (`hosted-ready.log`); four real-daemon browser projects pass (`browser-ready.log`), eight frames plus manifest inspected, zero scratch homes left.
- Spec traceability: all 13 contract scenarios have corresponding executable tests (five Go, six dialog, WP-01, web Daemon registration). Lead mutations M1-M3 killed with assertion failures, restored before final verification. AC1 through AC6 confirmed by the mapped tests/build/graph evidence above; AC7's frames/own verify/mutations confirmed. Fresh review accepted below; exact-head validator remains required before handoff.
- Not verified: physical QR scanning, Firefox/Safari, or pairing against the deployed hosted app/public relay. WP-01 uses a real daemon with scratch credentials and a held listener, exercising generation rather than live relay admission. No production deployment.
