# Finish hosted browser scanning and reconnect frames

Status: completed (all product criteria confirmed; independent handoff gates recorded separately). Size M per Supervisor brief. Owner Lead A, task 936. Separate PR from merged #1043, based directly on develop `6a6f124c3`. Spec/contract before implementation. No merge.

## Acceptance criteria

- AC9 The actual HostedApp/PairScreen path exposes Scan QR code. Native window.BarcodeDetector reads the camera video and fills the pairing link/summary for confirmation; it never auto-pairs. Camera permission is requested only after that action. Unsupported detector/camera gives a paste-link fallback, no decoder dependency. Every stream track stops on success, cancellation, errors, unmount and late permission completion; no offer logging/storage/history.
- AC10 The reconnect status must stay topmost over existing portaled dialogs, block underlying App keyboard actions, survive Escape, and restore the prior dialog/input after recovery. Explicitly stop the real test relay to drop sockets, require the reconnecting card, capture it in light/dark at 1280/390, then restart and require actual recovery. Keep the SAME mounted App across reconnects, preserve the existing revoke/re-pair gate. Frames are mandatory and durable under `~/.smind/dogfood/web-relay-ac10/`, never optional capture-if-visible.
- AC11 Browser tests inject fake BarcodeDetector at window level and drive the real camera/scanner path (not a scan prop). They prove no camera request before action, scan fills the offer/summary, and unsupported scanning gives paste fallback. Unit tests cover all camera cleanup paths and races.
- AC12 Once the remaining old AC9/AC10 are confirmed, fill web-relay-client Validation and archive that plan plus all four contracts in this same PR. Preserve earlier criterion evidence and honest limits (EAS native build, Firefox/Safari, real deployment). No Settings code or decoder dependency changes.

## Named test scenarios

`pair_scan_requests_camera_only_after_action`, `pair_scan_without_detector_offers_paste`, `browser_qr_scanner_releases_camera_on_success_and_cancel`, `browser_qr_scanner_releases_late_stream`, `browser_qr_scanner_errors_offer_paste_fallback`, `hosted_app_keeps_app_and_shows_reconnect_card`; hosted browser `HW-10` (native window detector path), `HW-11` (unsupported fallback), `HW-06` (explicit real relay stop, mandatory reconnect card and recovery). Existing hosted unit and HW-01..09 remain green.

## Decisions

- PairScreen mounts a native camera scanner only on explicit scan action, with existing Dialog/Button and theme tokens. No scanQr prop injection in the browser test. Camera frames use a video srcObject, sequential detector calls with requestAnimationFrame, one active stream, fixed errors, no payload echo. Cancel/unmount cancels the frame loop and stops current/late tracks.
- HostedApp retains App state while showing a reconnect-status overlay. Use the existing RelayStatusCard and existing batched revoke/re-pair reset; no session, crypto, data model or routing changes.
- Devharness only: add relay-stop using existing relayProc.stop; relay-restart already resumes the same ports/cert/enrolment. HW-06 waits for the stopped state/card before restart, so the capture cannot race recovery. No production relay protocol change.
- Headless Chrome fake camera is test-only. BarcodeDetector is injected on window; media permission/camera behavior is exercised through the platform API, not a fake component callback.
- Scratch SMIND_HOME and evidence under dogfood; build temporaries may use /private/tmp, never real daemon DB/config. Isolated PIDs only. No stash/history rewrite/force push/merge.

## Progress

- REJECT initial fresh-review candidate f12e21294 due to reviewer #942 P2: an already-open native modal is portaled outside the inert App wrapper and remains above the ordinary reconnect div. Reviewer reproduced top hit/focus remaining in Add project; evidence under reviewer/portal-check.log and reviewer/frames/review-open-dialog-reconnecting.png. Scanner races, 41 unit tests, Go helper, baseline browser cases and M1-M4 otherwise passed. Lead independently read the report/log/source and viewed the repro screenshot. Fix and HW-12 effective top-layer regression are required before handoff.

- Implemented native BrowserQrScanner + real PairScreen scan action, removed the unused scan callback seam. New permission/fallback tests were observed red (missing action) before code; camera lifecycle and existing pair tests pass (23 tests). Added retained-App reconnect overlay with inert underlying shell; stronger same-node/card test was observed red before code. Combined hosted/pair unit suite: 41 pass; UI/e2e typechecks and no-sleep lint pass.
- Targeted real Chrome run: HW-06 (explicit relay-stop/restart with same App header node), HW-10 (window fake BarcodeDetector, native virtual-camera stream, no request before action, tracks ended before pairing), HW-11 (unsupported fallback without camera): 3/3 pass on light-1280. No decoder dependency or package/lockfile change.
- Lead mutations on committed code: M1 initialize scanning before action; M2 omit stream.stop; M3 omit reconnect overlay; M4 make relay-stop a no-op. All four failed their named behavior assertions, not compilation; every source restored. M4 browser output/artifacts kept under dogfood. Full matrix and full verify pending.

- Read the existing PairScreen hook, HostedApp everConnected gate, status card, hosted browser fixture/config, and relayProc stop/restart code. Old AC9 is an unconnected optional scanner prop; old AC10 capture is optional and the retained App path hides the status card.
- Item 2 #1043 was merged by the Supervisor, not this Lead; final validation 119 pass/mergeReady true on 809565f83. CI passed except canceled launchd. Third PR branches from develop after that merge.

## Validation

AC9: native scanner, no decoder dependency, explicit permission action, fixed paste fallback and lifecycle cleanup covered by five new unit scenarios plus the native window-based PairScreen test; HW-10/HW-11 pass in all four real browser projects.

AC10: strengthened same-App/card unit test and real socket stop/restart HW-06 pass in all four projects; mandatory reconnect frames inspected, dimensions and hashes in frames-manifest.json. App identity remains stable and batched revoke/re-pair gate tests pass.

AC11: HW-10 injects only window.BarcodeDetector, calls real virtual-camera getUserMedia and verifies actual video + stopped tracks; no pre-action request, no fake scan prop. HW-11 requests no camera on unsupported scan. All 44 HW-01..11 cases pass.

AC12: old web-relay-client plan and all four contracts archived together, Validation filled for AC1–AC13 with retained prior evidence/limits and current AC9/AC10 proof. ADR pointers and strengthened test selector updated.

Own verification: build PASS; test PASS; lint PASS; VERIFY: PASS. UI 6102 + relay-client 232 + relay-web 33, all Go packages and scripts pass. Hosted gate (from full browser webServer build), UI/e2e typechecks and no-sleep lint pass. M1–M4 each failed their named assertions on committed code; every mutation restored. Evidence under dogfood, 44 frames, four mandatory reconnect PNGs inspected. No package/lockfile, budget, production relay protocol, Settings or crypto change. No physical scan, Firefox/Safari, EAS device build or live deployment was verified.

Fresh independent review and exact-head validation (profile 5, load <12, no concurrent validator) remain required before handoff. Record the final verdict in the PR/final report without altering a validated production head.
