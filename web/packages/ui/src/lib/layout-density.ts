/**
 * Density, UI zoom and transcript density (#1158): pure persistence and the one function that puts them on the
 * document. Same shape as lib/settings-preferences.ts's font sizes: one localStorage key, every read defends against
 * absent/corrupt/thrown storage, and nothing here talks to the daemon. Stored per device (this browser profile, or the
 * desktop app's own webview storage), like the other Appearance preferences.
 *
 * What the values do lives in index.css (the "Density, UI zoom and transcript density" block):
 * - `html[data-density]` rescales Tailwind's `--spacing` token, so every padding, gap and size utility moves together.
 * - `--ui-zoom` multiplies the root font size and the px-based interface/content type scales. Breakpoints are
 *   viewport media queries, which a root font-size change does not move, so the mobile layout switches at the same
 *   width at every zoom.
 * - `html[data-transcript-density]` sets the transcript's spacing and bubble-width variables and, when compact, hides
 *   a finished run's routine metadata line.
 */

export type Density = "compact" | "comfortable" | "spacious";
export type TranscriptDensity = "compact" | "comfortable" | "spacious";

export interface LayoutPreferences {
  density: Density;
  /** Percent of the default interface size; one of UI_ZOOM_STEPS. */
  zoom: number;
  transcript: TranscriptDensity;
}

export const UI_ZOOM_STEPS: readonly number[] = [80, 90, 100, 110, 125];
export const DEFAULT_LAYOUT_PREFERENCES: LayoutPreferences = { density: "comfortable", zoom: 100, transcript: "comfortable" };
export const LAYOUT_PREFERENCES_STORAGE_KEY = "smind:settings:layout";

const DENSITIES: readonly string[] = ["compact", "comfortable", "spacious"];

function isDensity(v: unknown): v is Density {
  return typeof v === "string" && DENSITIES.includes(v);
}

function isZoom(v: unknown): v is number {
  return typeof v === "number" && UI_ZOOM_STEPS.includes(v);
}

/** The persisted preferences, each field falling back to its default on its own when absent or invalid. */
export function readStoredLayoutPreferences(): LayoutPreferences {
  if (typeof window === "undefined") return DEFAULT_LAYOUT_PREFERENCES;
  try {
    const raw = window.localStorage.getItem(LAYOUT_PREFERENCES_STORAGE_KEY);
    if (!raw) return DEFAULT_LAYOUT_PREFERENCES;
    const parsed = JSON.parse(raw) as Partial<Record<keyof LayoutPreferences, unknown>> | null;
    if (!parsed || typeof parsed !== "object") return DEFAULT_LAYOUT_PREFERENCES;
    return {
      density: isDensity(parsed.density) ? parsed.density : DEFAULT_LAYOUT_PREFERENCES.density,
      zoom: isZoom(parsed.zoom) ? parsed.zoom : DEFAULT_LAYOUT_PREFERENCES.zoom,
      transcript: isDensity(parsed.transcript) ? parsed.transcript : DEFAULT_LAYOUT_PREFERENCES.transcript,
    };
  } catch {
    return DEFAULT_LAYOUT_PREFERENCES;
  }
}

/** Best-effort persistence: a failed write never stops the preference applying for the rest of the session. */
export function writeStoredLayoutPreferences(prefs: LayoutPreferences): void {
  if (typeof window === "undefined") return;
  try {
    window.localStorage.setItem(LAYOUT_PREFERENCES_STORAGE_KEY, JSON.stringify(prefs));
  } catch {
    // Best-effort only.
  }
}

/**
 * Puts the preferences on `<html>`: `data-density`, `data-transcript-density` and, when the zoom is not 100%,
 * `data-ui-zoom` plus the `--ui-zoom` factor. `applyZoom: false` (the desktop app, whose View menu owns zoom) leaves
 * zoom at 100% so the two never compound.
 */
export function applyLayoutPreferences(prefs: LayoutPreferences, { applyZoom = true }: { applyZoom?: boolean } = {}): void {
  if (typeof document === "undefined") return;
  const root = document.documentElement;
  root.dataset.density = prefs.density;
  root.dataset.transcriptDensity = prefs.transcript;
  if (applyZoom && prefs.zoom !== 100) {
    root.dataset.uiZoom = String(prefs.zoom);
    root.style.setProperty("--ui-zoom", String(prefs.zoom / 100));
  } else {
    delete root.dataset.uiZoom;
    root.style.removeProperty("--ui-zoom");
  }
}
