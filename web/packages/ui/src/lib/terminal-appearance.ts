import { isSafeThemeValue, type PluginTheme, type ThemeScheme } from "@/lib/plugin-contrib";
import { FONT_SCALE, type FontSizeStep } from "@/lib/settings-preferences";
import { BUILT_IN_TERMINAL_THEMES } from "@/lib/terminal-palettes";
import { TERMINAL_COLOUR_FIELDS, appTerminalPalette, type TerminalColourField, type TerminalPalette } from "@/lib/terminal-theme";

export { BUILT_IN_TERMINAL_THEMES };

/**
 * Terminal appearance, separate from the code font and syntax colours (#1159). Pure persistence and resolution, no
 * React, same shape as lib/settings-preferences.ts: one localStorage key, every read defends against absent, corrupt
 * or thrown storage.
 *
 * - Font: by default the terminal follows the code font (the app's monospace stack) and the Appearance "Code" size
 *   step. Turning "Follow code font" off gives it its own family and pixel size.
 * - Colour theme: "Same as app" (null) reads the app theme's own `--color-terminal-*` tokens, as before. A chosen
 *   theme is a terminal palette taken from a built-in palette, a plugin theme or an imported theme (the import
 *   pipeline of lib/imported-themes.ts: an imported theme's `--terminal-*` tokens are its terminal palette). The
 *   palette is stored with the preference, so the terminal keeps it when the source theme is later disabled or
 *   removed. It only reaches xterm and the preview; it never sets a document token, so the app theme and the syntax
 *   highlighting colours (`--syntax-*`) are untouched by it.
 */

export const TERMINAL_APPEARANCE_STORAGE_KEY = "smind:settings:terminalAppearance";

/**
 * The code font: the platform's UI monospace stack (Tailwind's `font-mono` stack, i.e. SF Mono / Menlo on macOS),
 * which diffs and file views use. xterm's own default is `courier-new, courier, monospace` at 15px, which renders as a
 * bold serif Courier in a UI that is otherwise Geist.
 */
export const CODE_FONT_FAMILY = 'ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, "Liberation Mono", "Courier New", monospace';
/** The terminal's pixel size at the "Medium" Code step; the step's scale multiplies it when the terminal follows the code font. */
export const BASE_CODE_FONT_PX = 13;
export const MIN_TERMINAL_FONT_PX = 8;
export const MAX_TERMINAL_FONT_PX = 32;
const MAX_FONT_FAMILY = 200;
const MAX_THEME_ID = 100;
const MAX_THEME_LABEL = 48;

/** A terminal colour theme: per declared scheme, a complete set of the `--terminal-*` tokens. */
export interface TerminalThemeChoice {
  /** `builtin:<name>`, or the source theme's qualified id (`<plugin>:<id>`, `@imported:<id>`). */
  id: string;
  label: string;
  schemes: Partial<Record<ThemeScheme, Record<string, string>>>;
}

export interface TerminalAppearance {
  /** Use the code font family and the Code size step; the two fields below apply only when this is false. */
  followCodeFont: boolean;
  /** A CSS font-family list; "" (or an unusable value) means the code font family. */
  fontFamily: string;
  /** Pixels, MIN_TERMINAL_FONT_PX..MAX_TERMINAL_FONT_PX. */
  fontSize: number;
  /** null = "Same as app". */
  theme: TerminalThemeChoice | null;
}

export const DEFAULT_TERMINAL_APPEARANCE: TerminalAppearance = {
  followCodeFont: true,
  fontFamily: "",
  fontSize: BASE_CODE_FONT_PX,
  theme: null,
};

/** xterm colour field -> the theme token (plugin/imported theme format) that holds it. */
export const TERMINAL_FIELD_TOKENS: Record<TerminalColourField, string> = {
  background: "--terminal-bg",
  foreground: "--terminal-fg",
  cursor: "--terminal-cursor",
  cursorAccent: "--terminal-cursor-accent",
  selectionBackground: "--terminal-selection",
  selectionInactiveBackground: "--terminal-selection-inactive",
  black: "--terminal-black",
  red: "--terminal-red",
  green: "--terminal-green",
  yellow: "--terminal-yellow",
  blue: "--terminal-blue",
  magenta: "--terminal-magenta",
  cyan: "--terminal-cyan",
  white: "--terminal-white",
  brightBlack: "--terminal-bright-black",
  brightRed: "--terminal-bright-red",
  brightGreen: "--terminal-bright-green",
  brightYellow: "--terminal-bright-yellow",
  brightBlue: "--terminal-bright-blue",
  brightMagenta: "--terminal-bright-magenta",
  brightCyan: "--terminal-bright-cyan",
  brightWhite: "--terminal-bright-white",
};

/** The theme tokens a terminal palette is made of. */
export const TERMINAL_PALETTE_TOKENS: readonly string[] = TERMINAL_COLOUR_FIELDS.map((f) => TERMINAL_FIELD_TOKENS[f]);

const LENGTH_RE = /^-?[0-9]*\.?[0-9]+(?:px|rem|em|%)?$/;

/** A colour in the plugin-theme value grammar: the safe grammar minus its plain lengths, which are no colour. */
export function isTerminalColour(value: unknown): value is string {
  return isSafeThemeValue(value) && !LENGTH_RE.test(value);
}

/** The clean terminal token set from `set`, or null when it lacks a token or any value is not a safe colour. */
function terminalTokens(set: unknown): Record<string, string> | null {
  if (typeof set !== "object" || set === null || Array.isArray(set)) return null;
  const source = set as Record<string, unknown>;
  const tokens: Record<string, string> = {};
  for (const token of TERMINAL_PALETTE_TOKENS) {
    const value = source[token];
    if (!isTerminalColour(value)) return null;
    tokens[token] = value;
  }
  return tokens;
}

function cleanSchemes(schemes: unknown): TerminalThemeChoice["schemes"] | null {
  if (typeof schemes !== "object" || schemes === null) return null;
  const source = schemes as Record<string, unknown>;
  const out: TerminalThemeChoice["schemes"] = {};
  for (const scheme of ["light", "dark"] as const) {
    if (source[scheme] === undefined) continue;
    const tokens = terminalTokens(source[scheme]);
    if (!tokens) return null;
    out[scheme] = tokens;
  }
  return out.light || out.dark ? out : null;
}

/** The terminal palette of an app theme (plugin or imported): its `--terminal-*` tokens per scheme, or null when it has none usable. */
export function terminalThemeFromTheme(theme: PluginTheme): TerminalThemeChoice | null {
  const out: TerminalThemeChoice["schemes"] = {};
  for (const scheme of ["light", "dark"] as const) {
    const tokens = terminalTokens(theme.schemes[scheme]);
    if (tokens) out[scheme] = tokens;
  }
  if (!out.light && !out.dark) return null;
  return { id: theme.qualified, label: theme.label, schemes: out };
}

/**
 * What the terminal theme picker offers: the built-in palettes, then every app theme (plugin or enabled imported)
 * that carries a usable terminal palette, then the stored choice when its source is no longer listed.
 */
export function terminalThemeChoices(appThemes: PluginTheme[], stored: TerminalThemeChoice | null): TerminalThemeChoice[] {
  const list: TerminalThemeChoice[] = [...BUILT_IN_TERMINAL_THEMES];
  for (const theme of appThemes) {
    const choice = terminalThemeFromTheme(theme);
    if (choice && !list.some((c) => c.id === choice.id)) list.push(choice);
  }
  if (stored && !list.some((c) => c.id === stored.id)) list.push(stored);
  return list;
}

/**
 * The palette the terminal paints for `scheme`: the app's own tokens for "Same as app"; otherwise the choice's set
 * for that scheme, or its other scheme when it declares only one (a dark-only terminal theme stays dark in a light app).
 */
export function terminalPalette(choice: TerminalThemeChoice | null, scheme: ThemeScheme): TerminalPalette {
  const tokens = choice ? (choice.schemes[scheme] ?? choice.schemes[scheme === "light" ? "dark" : "light"]) : undefined;
  if (!tokens) return appTerminalPalette();
  const palette = {} as TerminalPalette;
  for (const field of TERMINAL_COLOUR_FIELDS) palette[field] = tokens[TERMINAL_FIELD_TOKENS[field]]!;
  return palette;
}

const FONT_FAMILY_RE = /^[\p{L}\p{N} ,'"._-]+$/u;

/** A usable CSS font-family list typed by the user, or "" (letters, digits, spaces, commas, quotes, dots, dashes, underscores only). */
export function cleanFontFamily(text: string): string {
  const trimmed = text.trim();
  if (trimmed === "" || trimmed.length > MAX_FONT_FAMILY || !FONT_FAMILY_RE.test(trimmed)) return "";
  return trimmed.replace(/[\s,]+$/, "");
}

export function clampTerminalFontSize(px: number): number {
  if (!Number.isFinite(px)) return BASE_CODE_FONT_PX;
  return Math.min(MAX_TERMINAL_FONT_PX, Math.max(MIN_TERMINAL_FONT_PX, Math.round(px)));
}

/** The font the terminal renders with, given its preference and the Appearance Code size step. */
export function effectiveTerminalFont(
  prefs: TerminalAppearance,
  codeStep: FontSizeStep,
): { fontFamily: string; fontSize: number } {
  if (prefs.followCodeFont) {
    return { fontFamily: CODE_FONT_FAMILY, fontSize: Math.round(BASE_CODE_FONT_PX * FONT_SCALE[codeStep]) };
  }
  const family = cleanFontFamily(prefs.fontFamily);
  return {
    // The code font stays as the fallback, so a family that is not installed falls back to it, not to a serif.
    fontFamily: family ? `${family}, ${CODE_FONT_FAMILY}` : CODE_FONT_FAMILY,
    fontSize: clampTerminalFontSize(prefs.fontSize),
  };
}

function cleanChoice(value: unknown): TerminalThemeChoice | null {
  if (typeof value !== "object" || value === null) return null;
  const v = value as { id?: unknown; label?: unknown; schemes?: unknown };
  if (typeof v.id !== "string" || v.id === "" || v.id.length > MAX_THEME_ID) return null;
  if (typeof v.label !== "string" || v.label.trim() === "") return null;
  const schemes = cleanSchemes(v.schemes);
  if (!schemes) return null;
  return { id: v.id, label: v.label.slice(0, MAX_THEME_LABEL), schemes };
}

/** The persisted terminal appearance; each field falls back to its default on its own when absent or corrupt. */
export function readStoredTerminalAppearance(): TerminalAppearance {
  if (typeof window === "undefined") return DEFAULT_TERMINAL_APPEARANCE;
  try {
    const raw = window.localStorage.getItem(TERMINAL_APPEARANCE_STORAGE_KEY);
    if (!raw) return DEFAULT_TERMINAL_APPEARANCE;
    const parsed = JSON.parse(raw) as Partial<Record<keyof TerminalAppearance, unknown>> | null;
    if (typeof parsed !== "object" || parsed === null) return DEFAULT_TERMINAL_APPEARANCE;
    return {
      followCodeFont: typeof parsed.followCodeFont === "boolean" ? parsed.followCodeFont : DEFAULT_TERMINAL_APPEARANCE.followCodeFont,
      fontFamily:
        typeof parsed.fontFamily === "string" && parsed.fontFamily.length <= MAX_FONT_FAMILY
          ? parsed.fontFamily
          : DEFAULT_TERMINAL_APPEARANCE.fontFamily,
      fontSize: typeof parsed.fontSize === "number" ? clampTerminalFontSize(parsed.fontSize) : DEFAULT_TERMINAL_APPEARANCE.fontSize,
      theme: cleanChoice(parsed.theme),
    };
  } catch {
    return DEFAULT_TERMINAL_APPEARANCE;
  }
}

/** Best-effort persistence: a write failure never stops the preference applying for the session. */
export function writeStoredTerminalAppearance(value: TerminalAppearance): void {
  if (typeof window === "undefined") return;
  try {
    window.localStorage.setItem(TERMINAL_APPEARANCE_STORAGE_KEY, JSON.stringify(value));
  } catch {
    // Best-effort only.
  }
}
