import { PLUGIN_THEME_TOKENS, isSafeThemeValue, type PluginTheme, type ThemeScheme } from "@/lib/plugin-contrib";
import { isWarpThemeFileName, parseWarpYaml, warpPalette, warpTokens } from "@/lib/warp-theme";

/**
 * Custom themes imported from files (#1157). The file format is smind's own JSON theme format: the same `light`/`dark`
 * token sets a plugin's theme file holds (public-docs/plugins.md, Themes), plus optional `smindTheme`, `id` and
 * `label` fields. A plugin's theme file therefore imports as is, and an exported theme is a valid plugin theme file.
 *
 * A file is only ever read as data: `JSON.parse`, then a check of every key and value against the canonical token list
 * and the same value grammar plugin themes use (`isSafeThemeValue`). Nothing in a file is evaluated, loaded or put on
 * the page as stylesheet text; an accepted theme is applied token by token like a plugin theme
 * (`lib/plugin-theme.ts`).
 *
 * A Warp terminal theme (`.yaml` / `.yml`) also imports (`lib/warp-theme.ts`): it becomes the one scheme its `details`
 * names, with every token derived from its colours, and the other scheme stays on the stock theme.
 *
 * Imported themes reuse the `PluginTheme` shape so the Appearance picker, the selected-theme store and the pre-paint
 * code treat them like plugin themes. Their `qualified` id starts with `@`, which a plugin name can never start with
 * (internal/plugins/manifest.go `nameRe`), so an imported theme never collides with a plugin's.
 */

/** Persisted list of imported themes, per device (this browser's localStorage), like the selected plugin theme. */
export const IMPORTED_THEMES_STORAGE_KEY = "smind:imported-themes";
/** The `plugin` field of an imported theme: what the picker shows after the theme's label. */
export const IMPORTED_THEME_SOURCE = "imported";
/** Prefix of every imported theme's `qualified` id. */
export const IMPORTED_THEME_PREFIX = "@imported:";
/** The format version this build reads and writes. */
export const SMIND_THEME_FORMAT_VERSION = 1;
/** A theme file larger than this is refused before it is parsed. */
export const MAX_THEME_FILE_BYTES = 256 * 1024;
/** At most this many files are read in one import (a folder may hold more). */
export const MAX_THEME_FILES_PER_IMPORT = 50;
/** At most this many imported themes are kept. */
export const MAX_IMPORTED_THEMES = 100;

const ID_RE = /^[a-z0-9]+(?:-[a-z0-9]+)*$/;
const MAX_ID = 64;
const MAX_LABEL = 48;
const SCHEMES: readonly ThemeScheme[] = ["light", "dark"];
const TOKEN_SET: ReadonlySet<string> = new Set(PLUGIN_THEME_TOKENS);

export interface ImportedTheme {
  theme: PluginTheme;
  /** A disabled theme stays in the list but is not offered in the picker and cannot be applied. */
  enabled: boolean;
}

export type ThemeImportResult =
  | {
      ok: true;
      fileName: string;
      theme: PluginTheme;
      /** Schemes the file does not declare: the default theme stays in those. */
      missingSchemes: ThemeScheme[];
    }
  | { ok: false; fileName: string; errors: string[] };

export function isImportedThemeId(qualified: string | undefined | null): boolean {
  return typeof qualified === "string" && qualified.startsWith(IMPORTED_THEME_PREFIX);
}

/** A lowercase slug of `text` (letters and digits joined by single dashes), or "" when nothing usable is left. */
export function slugifyThemeId(text: string): string {
  return text
    .toLowerCase()
    .replace(/\.json$/i, "")
    .replace(/\.ya?ml$/i, "")
    .replace(/\.smind-theme$/i, "")
    .replace(/[^a-z0-9]+/g, "-")
    .replace(/^-+|-+$/g, "")
    .slice(0, MAX_ID)
    .replace(/-+$/g, "");
}

function baseName(fileName: string): string {
  return (fileName.split(/[\\/]/).pop() ?? fileName).trim();
}

function isPlainObject(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

function summarise(names: string[], max = 5): string {
  const shown = names.slice(0, max).join(", ");
  return names.length > max ? `${shown} and ${names.length - max} more` : shown;
}

/** Checks one scheme's token set; returns the clean copy (canonical tokens only) or the reasons it is refused. */
function checkScheme(scheme: ThemeScheme, value: unknown): { tokens: Record<string, string> } | { errors: string[] } {
  if (!isPlainObject(value)) return { errors: [`"${scheme}" is not an object of colour tokens.`] };
  const errors: string[] = [];
  const keys = Object.keys(value);
  const unknown = keys.filter((k) => !TOKEN_SET.has(k));
  if (unknown.length > 0) errors.push(`${scheme}: unknown token${unknown.length === 1 ? "" : "s"} ${summarise(unknown)}.`);
  const missing = PLUGIN_THEME_TOKENS.filter((t) => !Object.prototype.hasOwnProperty.call(value, t));
  if (missing.length > 0) {
    errors.push(`${scheme}: missing ${missing.length} of ${PLUGIN_THEME_TOKENS.length} tokens (${summarise(missing)}).`);
  }
  const unsafe = PLUGIN_THEME_TOKENS.filter(
    (t) => Object.prototype.hasOwnProperty.call(value, t) && !isSafeThemeValue(value[t]),
  );
  if (unsafe.length > 0) errors.push(`${scheme}: unsupported value for ${summarise(unsafe)}.`);
  if (errors.length > 0) return { errors };
  const tokens: Record<string, string> = {};
  for (const t of PLUGIN_THEME_TOKENS) tokens[t] = value[t] as string;
  return { tokens };
}

/**
 * Parses and validates one theme file's text. Data only: the text goes through `JSON.parse` and nothing else.
 * A file is supported when it declares at least one of `light`/`dark` and every declared scheme is a complete set of
 * safe values over exactly the canonical tokens; a scheme it does not declare is reported in `missingSchemes`.
 */
export function parseThemeFile(fileName: string, text: string): ThemeImportResult {
  const name = baseName(fileName);
  if (text.length > MAX_THEME_FILE_BYTES) {
    return { ok: false, fileName: name, errors: [`The file is larger than ${MAX_THEME_FILE_BYTES / 1024} KB.`] };
  }
  if (isWarpThemeFileName(name)) return parseWarpThemeFile(name, text);
  let data: unknown;
  try {
    data = JSON.parse(text);
  } catch {
    return { ok: false, fileName: name, errors: ["The file is not valid JSON."] };
  }
  if (!isPlainObject(data)) return { ok: false, fileName: name, errors: ["The file is not a JSON object."] };

  const version = data.smindTheme;
  if (version !== undefined && version !== SMIND_THEME_FORMAT_VERSION) {
    return {
      ok: false,
      fileName: name,
      errors: [`Theme format version ${JSON.stringify(version)} is not supported (this app reads version ${SMIND_THEME_FORMAT_VERSION}).`],
    };
  }

  const declared = SCHEMES.filter((s) => data[s] !== undefined);
  if (declared.length === 0) {
    const foreign = "colors" in data || "tokenColors" in data;
    return {
      ok: false,
      fileName: name,
      errors: [
        foreign
          ? "This looks like an editor theme in another format. Only smind theme files (a light and/or dark token set) are supported."
          : 'The file declares neither a "light" nor a "dark" token set.',
      ],
    };
  }

  const errors: string[] = [];
  const schemes: PluginTheme["schemes"] = {};
  for (const scheme of declared) {
    const checked = checkScheme(scheme, data[scheme]);
    if ("errors" in checked) errors.push(...checked.errors);
    else schemes[scheme] = checked.tokens;
  }

  if (data.id !== undefined && (typeof data.id !== "string" || !ID_RE.test(data.id) || data.id.length > MAX_ID)) {
    errors.push('"id" must be 1-64 lowercase letters, digits and single dashes.');
  }
  if (data.label !== undefined && (typeof data.label !== "string" || data.label.trim() === "" || data.label.length > MAX_LABEL)) {
    errors.push(`"label" must be a non-empty string of up to ${MAX_LABEL} characters.`);
  }
  if (errors.length > 0) return { ok: false, fileName: name, errors };

  const label = typeof data.label === "string" ? data.label.trim() : "";
  const id = typeof data.id === "string" ? data.id : slugifyThemeId(label) || slugifyThemeId(name) || "theme";
  const theme: PluginTheme = {
    plugin: IMPORTED_THEME_SOURCE,
    id,
    qualified: `${IMPORTED_THEME_PREFIX}${id}`,
    label: label || id,
    schemes,
  };
  return { ok: true, fileName: name, theme, missingSchemes: SCHEMES.filter((s) => schemes[s] === undefined) };
}

/** Imports a Warp theme file (see `lib/warp-theme.ts`) as a one-scheme imported theme. */
function parseWarpThemeFile(name: string, text: string): ThemeImportResult {
  const parsed = parseWarpYaml(text);
  if ("error" in parsed) return { ok: false, fileName: name, errors: [`This is not a Warp theme file this app can read: ${parsed.error}.`] };
  const read = warpPalette(parsed.data);
  if ("errors" in read) return { ok: false, fileName: name, errors: read.errors.map((e) => `Warp theme: ${e}`) };
  const palette = read.palette;
  const tokens = warpTokens(palette);
  const unsafe = PLUGIN_THEME_TOKENS.filter((t) => !isSafeThemeValue(tokens[t]));
  if (unsafe.length > 0) return { ok: false, fileName: name, errors: [`Warp theme: unsupported value for ${summarise(unsafe)}.`] };
  const label = palette.name.slice(0, MAX_LABEL).trim();
  const id = slugifyThemeId(label) || slugifyThemeId(name) || "theme";
  const schemes: PluginTheme["schemes"] = { [palette.scheme]: tokens };
  const theme: PluginTheme = {
    plugin: IMPORTED_THEME_SOURCE,
    id,
    qualified: `${IMPORTED_THEME_PREFIX}${id}`,
    label: label || id,
    schemes,
  };
  return { ok: true, fileName: name, theme, missingSchemes: SCHEMES.filter((s) => schemes[s] === undefined) };
}

/** The smind theme file for `theme`: the shape `parseThemeFile` reads back to the same id, label and token sets. */
export function exportThemeFile(theme: PluginTheme): string {
  const id = ID_RE.test(theme.id) && theme.id.length <= MAX_ID ? theme.id : slugifyThemeId(theme.id) || "theme";
  const file: Record<string, unknown> = {
    smindTheme: SMIND_THEME_FORMAT_VERSION,
    id,
    label: theme.label.slice(0, MAX_LABEL),
  };
  for (const scheme of SCHEMES) {
    const set = theme.schemes[scheme];
    if (!set) continue;
    const ordered: Record<string, string> = {};
    for (const t of PLUGIN_THEME_TOKENS) if (set[t] !== undefined) ordered[t] = set[t]!;
    file[scheme] = ordered;
  }
  return `${JSON.stringify(file, null, 2)}\n`;
}

/** The download name for an exported theme. */
export function exportThemeFileName(theme: PluginTheme): string {
  return `${slugifyThemeId(theme.id) || "theme"}.smind-theme.json`;
}

/** Adds or replaces (same `qualified` id) the imported themes in `list`; a replaced theme keeps its enabled flag. */
export function mergeImportedThemes(list: ImportedTheme[], themes: PluginTheme[]): ImportedTheme[] {
  const next = [...list];
  for (const theme of themes) {
    const at = next.findIndex((e) => e.theme.qualified === theme.qualified);
    if (at >= 0) next[at] = { theme, enabled: next[at]!.enabled };
    else next.push({ theme, enabled: true });
  }
  return next.slice(0, MAX_IMPORTED_THEMES);
}

function isStoredEntry(value: unknown): value is ImportedTheme {
  if (!isPlainObject(value) || typeof value.enabled !== "boolean" || !isPlainObject(value.theme)) return false;
  const t = value.theme;
  return (
    t.plugin === IMPORTED_THEME_SOURCE &&
    typeof t.id === "string" &&
    typeof t.label === "string" &&
    t.qualified === `${IMPORTED_THEME_PREFIX}${t.id}` &&
    isPlainObject(t.schemes)
  );
}

/** The stored imported themes; anything absent, corrupt or thrown reads as none, and a bad entry is dropped. */
export function readImportedThemes(): ImportedTheme[] {
  if (typeof window === "undefined") return [];
  try {
    const raw = window.localStorage.getItem(IMPORTED_THEMES_STORAGE_KEY);
    if (!raw) return [];
    const parsed: unknown = JSON.parse(raw);
    if (!Array.isArray(parsed)) return [];
    return parsed.filter(isStoredEntry).slice(0, MAX_IMPORTED_THEMES);
  } catch {
    return [];
  }
}

export function writeImportedThemes(list: ImportedTheme[]): void {
  if (typeof window === "undefined") return;
  try {
    if (list.length === 0) window.localStorage.removeItem(IMPORTED_THEMES_STORAGE_KEY);
    else window.localStorage.setItem(IMPORTED_THEMES_STORAGE_KEY, JSON.stringify(list));
  } catch {
    // Best-effort only.
  }
}
