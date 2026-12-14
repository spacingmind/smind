// appearance.ts: the mobile Appearance settings (issue #1163) as pure data and pure functions, mirroring web's
// lib/settings-preferences.ts and lib/theme.ts: the colour scheme (light, dark or follow the system), the
// interface/content/code font sizes, the motion preference and high contrast. No react-native import (vitest's plain
// transform loads this file; see theme.ts's header), so the store, the parsing and the theme transforms are all
// unit-tested without rendering. ThemeProvider.tsx applies the result; native/secureAppearanceStorage.ts persists it.
//
// The plugin theme choice is NOT here: it stays in plugins/themeStore.ts under its own key, because a plugin theme is
// re-validated against what the connected daemon offers (themeStore's reconcileSelection) and these are not.

import { AppTheme, ColorSchemeName, TypeRole, withAlpha } from '../theme';

export type ColorSchemePreference = 'system' | 'light' | 'dark';

export type FontSizeStep = 'small' | 'medium' | 'large';

/** The three font-size axes, as on web: interface chrome, chat/content prose, and code. */
export interface FontSizes {
  interface: FontSizeStep;
  content: FontSizeStep;
  code: FontSizeStep;
}

/** Follow the OS reduce-motion setting by default, or override it to reduce or allow motion (web's MotionPreference). */
export type MotionPreference = 'system' | 'reduce' | 'no-preference';

export interface AppearancePrefs {
  scheme: ColorSchemePreference;
  fontSizes: FontSizes;
  motion: MotionPreference;
  /** A modifier on the light and dark colours (and on a plugin theme), not a separate theme. */
  highContrast: boolean;
}

export const DEFAULT_FONT_SIZES: FontSizes = { interface: 'medium', content: 'medium', code: 'medium' };

/** The defaults respect the system: its colour scheme, its reduce-motion setting, medium text, no high contrast. */
export const DEFAULT_APPEARANCE: AppearancePrefs = { scheme: 'system', fontSizes: DEFAULT_FONT_SIZES, motion: 'system', highContrast: false };

/** The same narrow multipliers as web (0.9x / 1x / 1.15x), so "Large" reads as a deliberate bump, not a different app. */
export const FONT_SCALE: Record<FontSizeStep, number> = { small: 0.9, medium: 1, large: 1.15 };

// The picker options, in display order. Labels match web's Settings -> Appearance.
export const SCHEME_OPTIONS: readonly { value: ColorSchemePreference; label: string }[] = [
  { value: 'light', label: 'Light' },
  { value: 'dark', label: 'Dark' },
  { value: 'system', label: 'System' },
];

export const FONT_SIZE_OPTIONS: readonly { value: FontSizeStep; label: string }[] = [
  { value: 'small', label: 'Small' },
  { value: 'medium', label: 'Medium' },
  { value: 'large', label: 'Large' },
];

export const FONT_SIZE_AXES: readonly { axis: keyof FontSizes; label: string; description: string }[] = [
  { axis: 'interface', label: 'Interface', description: 'Lists, headers, buttons and labels' },
  { axis: 'content', label: 'Content', description: 'Chat messages and task prose' },
  { axis: 'code', label: 'Code', description: 'Code blocks, tool calls and ids' },
];

export const MOTION_OPTIONS: readonly { value: MotionPreference; label: string }[] = [
  { value: 'system', label: 'System' },
  { value: 'reduce', label: 'Reduce' },
  { value: 'no-preference', label: 'Allow' },
];

function isScheme(v: unknown): v is ColorSchemePreference {
  return v === 'system' || v === 'light' || v === 'dark';
}

function isStep(v: unknown): v is FontSizeStep {
  return v === 'small' || v === 'medium' || v === 'large';
}

function isMotion(v: unknown): v is MotionPreference {
  return v === 'system' || v === 'reduce' || v === 'no-preference';
}

/**
 * The stored JSON back to preferences. Every field falls back to its default on its own: an absent, corrupt or
 * half-upgraded value never resets the others, and nothing stored can throw here.
 */
export function parseAppearance(raw: string | null | undefined): AppearancePrefs {
  if (!raw) return DEFAULT_APPEARANCE;
  let parsed: unknown;
  try {
    parsed = JSON.parse(raw);
  } catch {
    return DEFAULT_APPEARANCE;
  }
  if (parsed === null || typeof parsed !== 'object' || Array.isArray(parsed)) return DEFAULT_APPEARANCE;
  const p = parsed as Record<string, unknown>;
  const sizes = p.fontSizes !== null && typeof p.fontSizes === 'object' ? (p.fontSizes as Record<string, unknown>) : {};
  return {
    scheme: isScheme(p.scheme) ? p.scheme : DEFAULT_APPEARANCE.scheme,
    fontSizes: {
      interface: isStep(sizes.interface) ? sizes.interface : DEFAULT_FONT_SIZES.interface,
      content: isStep(sizes.content) ? sizes.content : DEFAULT_FONT_SIZES.content,
      code: isStep(sizes.code) ? sizes.code : DEFAULT_FONT_SIZES.code,
    },
    motion: isMotion(p.motion) ? p.motion : DEFAULT_APPEARANCE.motion,
    highContrast: p.highContrast === true,
  };
}

/** Only the known fields, in a fixed order, so what is stored is exactly what parseAppearance reads back. */
export function serializeAppearance(prefs: AppearancePrefs): string {
  return JSON.stringify({
    scheme: prefs.scheme,
    fontSizes: { interface: prefs.fontSizes.interface, content: prefs.fontSizes.content, code: prefs.fontSizes.code },
    motion: prefs.motion,
    highContrast: prefs.highContrast,
  });
}

/** The scheme in effect: the choice, or the system's when following it (no preference at all reads as light). */
export function effectiveScheme(pref: ColorSchemePreference, system: ColorSchemeName | null | undefined): 'light' | 'dark' {
  if (pref !== 'system') return pref;
  return system === 'dark' ? 'dark' : 'light';
}

/** Whether motion is reduced: the override, or the OS setting when following it. */
export function effectiveReducedMotion(pref: MotionPreference, systemReduced: boolean): boolean {
  if (pref === 'reduce') return true;
  if (pref === 'no-preference') return false;
  return systemReduced;
}

/** Which axis each type role belongs to: reading is chat/content prose, mono is code, every other role is interface. */
export const TYPE_ROLE_AXIS: Record<keyof AppTheme['type'], keyof FontSizes> = {
  heading1: 'interface',
  heading2: 'interface',
  body: 'interface',
  label: 'interface',
  caption: 'interface',
  small: 'interface',
  micro: 'interface',
  reading: 'content',
  mono: 'code',
};

function scaleRole(role: TypeRole, scale: number): TypeRole {
  if (scale === 1) return role;
  return { ...role, fontSize: Math.round(role.fontSize * scale), lineHeight: Math.round(role.lineHeight * scale) };
}

/** The type roles with each axis's step applied. All medium returns `type` itself. */
export function scaleType(type: AppTheme['type'], sizes: FontSizes): AppTheme['type'] {
  if (sizes.interface === 'medium' && sizes.content === 'medium' && sizes.code === 'medium') return type;
  const out = {} as AppTheme['type'];
  for (const role of Object.keys(TYPE_ROLE_AXIS) as (keyof AppTheme['type'])[]) {
    out[role] = scaleRole(type[role], FONT_SCALE[sizes[TYPE_ROLE_AXIS[role]]]);
  }
  return out;
}

/** withAlpha, or the colour unchanged when it is not one withAlpha reads (a high-contrast pass never throws). */
function alphaOr(color: string, alpha: number): string {
  try {
    return withAlpha(color, alpha);
  } catch {
    return color;
  }
}

/**
 * High contrast as a modifier on the theme in effect, built only from its own tokens (no new token, no second
 * palette), with the same alphas as web's html[data-high-contrast="true"]: the subtle text tiers move towards the
 * foreground and the borders become clearly visible. Surfaces, status colours and the primary stay as they are.
 */
export function applyHighContrast(theme: AppTheme): AppTheme {
  const dark = theme.mode === 'dark';
  return {
    ...theme,
    foregroundSubtle: alphaOr(theme.foreground, dark ? 0.84 : 0.76),
    foregroundSubtlest: alphaOr(theme.foreground, dark ? 0.72 : 0.62),
    border: alphaOr(theme.border, 0.45),
    borderStrong: alphaOr(theme.borderStrong, 0.6),
    input: { ...theme.input, border: alphaOr(theme.input.border, 0.45), borderFocused: alphaOr(theme.input.borderFocused, 0.6) },
  };
}

/** The font sizes and high contrast laid over `base` (the app's or a plugin's colours for the scheme in effect). */
export function applyAppearance(base: AppTheme, prefs: AppearancePrefs): AppTheme {
  const type = scaleType(base.type, prefs.fontSizes);
  const sized = type === base.type ? base : { ...base, type };
  return prefs.highContrast ? applyHighContrast(sized) : sized;
}

// --- the store -------------------------------------------------------------------------------------------------------

/** A change from the screen: any field, and any one font-size axis on its own. */
export type AppearancePatch = Partial<Omit<AppearancePrefs, 'fontSizes'>> & { fontSizes?: Partial<FontSizes> };

/** The patch that sets one font-size axis and leaves the other two. */
export function fontSizePatch(axis: keyof FontSizes, step: FontSizeStep): AppearancePatch {
  const fontSizes: Partial<FontSizes> = {};
  fontSizes[axis] = step;
  return { fontSizes };
}

/** Where the preferences are kept on this device (one serialized string); see native/secureAppearanceStorage.ts. */
export interface AppearanceStorage {
  load(): Promise<string | null>;
  save(raw: string): Promise<void>;
}

let state: AppearancePrefs = DEFAULT_APPEARANCE;
/** Set once the person changes something, so a slow launch restore never overwrites a newer choice. */
let changed = false;
const listeners = new Set<() => void>();

function set(next: AppearancePrefs): void {
  if (next === state) return;
  state = next;
  for (const l of [...listeners]) l();
}

/** The preferences as a tiny external store, read by AppThemeProvider with useSyncExternalStore. */
export const appearanceStore = {
  get: (): AppearancePrefs => state,
  subscribe(listener: () => void): () => void {
    listeners.add(listener);
    return () => listeners.delete(listener);
  },
  /** Tests only. */
  reset: (): void => {
    changed = false;
    set(DEFAULT_APPEARANCE);
  },
};

/** Applies a change at once and saves it (best effort: a failed save never undoes the change for this session). */
export async function updateAppearance(patch: AppearancePatch, storage: AppearanceStorage): Promise<void> {
  changed = true;
  const next: AppearancePrefs = { ...state, ...patch, fontSizes: { ...state.fontSizes, ...patch.fontSizes } };
  set(next);
  try {
    await storage.save(serializeAppearance(next));
  } catch {
    // best effort
  }
}

/** Restores what this device saved, at launch. Unreadable storage leaves the defaults. */
export async function restoreAppearance(storage: AppearanceStorage): Promise<void> {
  let raw: string | null = null;
  try {
    raw = await storage.load();
  } catch {
    return;
  }
  if (changed) return;
  set(parseAppearance(raw));
}
