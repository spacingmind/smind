## What changed

<!-- The change as a user or agent experiences it (before and after), and the mechanism you changed. Keep scope tight. -->

## Why

<!-- The problem this solves and why this approach over the alternatives. -->

## Linked issue

<!-- Every PR links its issue. Use `Fixes #N` so it closes on merge. Trivial changes (typo, dependency bump) may say `None`. -->

Fixes #

## Visual proof

<!-- Required for UI changes: before and after, light AND dark, plus every transition frame for animated changes. Write `N/A` and one line why if nothing visible changed. -->

## Testing

<!-- How you verified this; steps a reviewer can follow. -->

- [ ] `sh scripts/verify.sh` is PASS (paste the verify line)
- [ ] Tests added or updated, and each fails without this change
- Validation: <!-- `validationId` and `mergeReady` from the validator, or `none (no contract)` -->

## Not verified

<!-- Be explicit: what you did not run or could not check (platforms, live providers, native builds). -->

## Checklist

- [ ] PR title follows [Conventional Commits](https://www.conventionalcommits.org/) (`feat:`, `fix:`, `feat!:`, `chore:`, `docs:`, `ci:`, `test:`). It is squash-merged into `develop`.
- [ ] This PR targets `develop`, not `master`.
- [ ] The living docs under `docs/` that describe this behaviour are updated in this PR (or none apply).
