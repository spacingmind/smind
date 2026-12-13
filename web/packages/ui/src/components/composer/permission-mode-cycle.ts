/**
 * Ported from `refs/paseo/packages/app/src/composer/agent-controls/mode.ts`'s
 * `resolveNextAgentModeId`: the next option after `current` in `options`
 * (the provider's own permission mode catalog, ADR-0019), wrapping past
 * the end back to the first. `current` not being in the list (nothing
 * selected yet, or a stale value) starts from the first option rather than
 * treating it as an error -- Shift+Tab should always advance to *some*
 * real mode. A mode the catalog lists as disabled (a gateway instance's
 * auto, issue 1061 AC16) is skipped: the picker would not let it be chosen,
 * and the daemon refuses it by name.
 */
export function resolveNextPermissionMode(options: readonly { id: string; disabled?: boolean }[], current: string): string | null {
  if (options.filter((option) => option.disabled !== true).length < 2) return null;
  const currentIndex = options.findIndex((option) => option.id === current);
  const startIndex = currentIndex >= 0 ? currentIndex : 0;
  for (let step = 1; step <= options.length; step++) {
    const next = options[(startIndex + step) % options.length];
    if (next.disabled !== true && next.id !== current) return next.id;
  }
  return null;
}
