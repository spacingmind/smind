// themeTokenDrift.test.ts: the mobile theme against the web's token table
// (web/packages/ui/src/lib/zcode-tokens.json, the reference-parity plan's
// Stage 1 table, itself pinned to index.css by web's
// src/lib/zcode-tokens.test.ts). Every colour in lightTheme/darkTheme maps to
// one table row, or is a deliberate override or mobile-only, so a new colour
// or a changed value fails here instead of drifting silently from the web.

import { readFileSync } from 'node:fs';
import { join } from 'node:path';
import { describe, expect, it } from 'vitest';
import { darkTheme, lightTheme, withAlpha, type AppTheme } from '../theme';

interface TableRow {
  zcode: string;
  smind: string;
  light: string | null;
  dark: string | null;
}

const TABLE: TableRow[] = JSON.parse(
  readFileSync(join(__dirname, '..', '..', '..', 'web', 'packages', 'ui', 'src', 'lib', 'zcode-tokens.json'), 'utf8'),
);

/** Mobile colour token (leaf path) -> the smind raw var of its table row. */
const MAPPING: Record<string, string> = {
  background: '--background',
  card: '--card',
  surfaceSubtle: '--surface',
  accent: '--accent',
  header: '--header',
  overlay: '--popover',
  border: '--border',
  borderStrong: '--border-hover',
  foreground: '--foreground',
  foregroundSubtle: '--foreground-subtle',
  foregroundSubtlest: '--foreground-subtlest',
  primary: '--primary',
  primaryForeground: '--primary-foreground',
  secondary: '--secondary',
  'status.success': '--success',
  'status.danger': '--destructive',
  'status.warning': '--warning-text',
  'status.running': '--warning-text',
  'statusDot.success': '--diff-added-tint',
  'statusDot.danger': '--diff-removed-tint',
  'statusDot.warning': '--warning',
  'statusDot.running': '--warning',
  'waiting.surface': '--interaction-confirmation-surface',
  'waiting.foreground': '--interaction-confirmation-foreground',
  'input.background': '--input-bg',
  'input.border': '--input-border',
  'input.borderFocused': '--input-border-focused',
  'diff.addition': '--diff-added-tint',
  'diff.deletion': '--diff-removed-tint',
};

/**
 * Deliberate differences from the table. foregroundSubtle carries secondary
 * text on mobile, so it must reach 4.5:1 on background and card (theme.test.ts);
 * the table's 60% mix is 4.04:1 on light background and 4.44:1 on dark card.
 */
const OVERRIDES: Record<string, { light: string; dark: string }> = {
  foregroundSubtle: { light: 'rgba(38, 38, 38, 0.65)', dark: 'rgba(212, 212, 212, 0.64)' },
};

/** Colours with no table row: unread has no web token, and the overlay shadow is a native-sheet shadow. */
const MOBILE_ONLY = ['unread', 'boxShadow.overlay'];

/** Tailwind's neutral scale, which the table's foreground rows reference. */
const TAILWIND: Record<string, string> = {
  '--color-neutral-800': '#262626',
  '--color-neutral-300': '#d4d4d4',
};

type Mode = 'light' | 'dark';

/** Resolve a table value to a literal: var() chains through the table, color-mix with transparent becomes rgba(). */
function resolve(expr: string, mode: Mode, depth = 0): string {
  if (depth > 8) throw new Error(`token cycle at ${expr}`);
  const ref = /^var\((--[\w-]+)\)$/.exec(expr);
  if (ref) {
    if (ref[1] in TAILWIND) return TAILWIND[ref[1]];
    const row = TABLE.find((r) => r.smind === ref[1]);
    const value = row?.[mode];
    if (!value) throw new Error(`unresolvable ${expr} (${mode})`);
    return resolve(value, mode, depth + 1);
  }
  const mix = /^color-mix\(in oklab, (.+) (\d+)%, transparent\)$/.exec(expr);
  if (mix) return withAlpha(resolve(mix[1], mode, depth + 1), Number(mix[2]) / 100);
  return expr;
}

function expected(path: string, mode: Mode): string {
  const override = OVERRIDES[path];
  if (override) return override[mode];
  const row = TABLE.find((r) => r.smind === MAPPING[path]);
  const value = row?.[mode];
  if (!value) throw new Error(`${MAPPING[path]} has no ${mode} value in the table`);
  return resolve(value, mode);
}

/** Every string leaf that is a colour: everything except mode and the type roles. */
function colourPaths(theme: AppTheme): string[] {
  const out: string[] = [];
  const walk = (value: unknown, prefix: string) => {
    if (typeof value === 'string') {
      out.push(prefix);
      return;
    }
    if (value === null || typeof value !== 'object' || Array.isArray(value)) return;
    for (const [key, child] of Object.entries(value as Record<string, unknown>)) walk(child, prefix ? `${prefix}.${key}` : key);
  };
  walk(theme, '');
  return out.filter((p) => p !== 'mode' && !p.startsWith('type.'));
}

function valueAt(theme: AppTheme, path: string): unknown {
  return path.split('.').reduce<unknown>((obj, key) => (obj as Record<string, unknown>)[key], theme);
}

describe('mobile token drift', () => {
  it('every mapped table row exists', () => {
    for (const [path, smind] of Object.entries(MAPPING)) {
      expect(TABLE.some((r) => r.smind === smind), `${path} -> ${smind}`).toBe(true);
    }
  });

  it('every light value matches the Stage 1 table', () => {
    for (const path of Object.keys(MAPPING)) {
      expect(valueAt(lightTheme, path), `${path} (light)`).toBe(expected(path, 'light'));
    }
  });

  it('every dark value matches the Stage 1 table', () => {
    for (const path of Object.keys(MAPPING)) {
      expect(valueAt(darkTheme, path), `${path} (dark)`).toBe(expected(path, 'dark'));
    }
  });

  it('every colour token is mapped or listed as mobile-only', () => {
    for (const theme of [lightTheme, darkTheme]) {
      for (const path of colourPaths(theme)) {
        expect(path in MAPPING || MOBILE_ONLY.includes(path), `${path} has no table row and is not listed as mobile-only`).toBe(true);
      }
    }
  });

  it('an override still differs from the table, so it is not stale', () => {
    for (const path of Object.keys(OVERRIDES)) {
      expect(path in MAPPING, `${path} override without a mapping`).toBe(true);
      const row = TABLE.find((r) => r.smind === MAPPING[path]);
      expect(resolve(row?.light ?? '', 'light')).not.toBe(OVERRIDES[path].light);
      expect(resolve(row?.dark ?? '', 'dark')).not.toBe(OVERRIDES[path].dark);
    }
  });
});
