# Opt-in "done" feedback

Size: M (5) — scope 1, PRs 1, risk 1, decisions 0, verification 2 (frames, reduced motion)
Part of ADR-0064's queue (after Wave 0). PR target: `wave/astryx`.

A calm check mark that draws itself in about 500 ms when a task finishes successfully, or when a pull request that sMind opened is merged. It is **off by default**. One shared animation, no sound.

## Rules (from the Human's brief)

- Off by default. One switch: Settings, Appearance, "Celebrate finished work".
- Disabled under `prefers-reduced-motion: reduce`. (There is no separate in-app reduced-motion toggle: the desktop reduced-motion pass in `desktop-chrome.css`, #911, reads the OS setting. This feature reads the same media query, in CSS and in the hook.)
- The state change itself (the status badge, the status text) always shows, with or without the effect.
- No sound. One shared component, not one animation per screen.
- Calm: about 400 to 600 ms, ease-out, a stroke that draws, no confetti, no scale bounce.

## Acceptance criteria

- AC1: the preference `celebrateFinishedWork` is `false` by default, persists across reloads, and is exposed by one hook.
- AC2: Settings, Appearance has a switch row "Celebrate finished work" bound to it, off by default.
- AC3: `DoneCheck` draws a check by animating `stroke-dashoffset` over 500 ms with ease-out and ends fully drawn; it is hidden from assistive tech.
- AC4: under `prefers-reduced-motion: reduce` there is no animation (CSS) and the effect does not run (hook): nothing is shown, the status change still is.
- AC5: with the preference on, a viewed task that transitions to done, or whose PR transitions to merged, shows `DoneCheck` once for about 1.2 s next to the header title; with it off, never.
- AC6: frames, light and dark: the animation paused at 0, 25, 50, 75 and 100 percent, plus a reduced-motion frame.

## Named tests

| Test | File | AC |
|---|---|---|
| `celebrate_defaults_off_and_persists` | `web/packages/ui/src/hooks/use-celebrate-finished-work.test.ts` | AC1 |
| `appearance_has_the_celebrate_switch_off_by_default` | `web/packages/ui/src/components/settings/appearance-section.test.tsx` | AC2 |
| `done_check_draws_in_500ms_and_ends_drawn` | `web/packages/ui/src/components/ui/done-check.test.tsx` | AC3 |
| `done_check_is_hidden_from_assistive_tech` | same | AC3 |
| `done_check_is_static_under_reduced_motion` | same (parses the CSS) | AC4 |
| `finished_feedback_fires_once_on_done_when_on` | `web/packages/ui/src/hooks/use-finished-feedback.test.tsx` | AC5 |
| `finished_feedback_is_silent_when_off_or_reduced_motion` | same | AC4, AC5 |
| `W2-01 the done check draws and the reduced-motion run shows none` | `web/e2e/specs/astryx-done-feedback.spec.ts` | AC5, AC6 |

## Steps and staffing

A (Codex): preference store, hook, Settings switch. B (GLM): `DoneCheck`, its CSS, its tests. C (after A and B): `useFinishedFeedback`, the header wiring, the e2e spec and frames. Fallbacks as the Human set them: Codex and GLM in parallel; all to Codex while GLM is out; `peer-sonnet` only if both are unavailable, with a logged reason; never `peer-opencode`.

## Progress

(filled as steps land)

## Validation

(filled at the end)
