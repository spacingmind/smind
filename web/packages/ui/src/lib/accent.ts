import type { ResolvedTheme } from "./theme";

/** A user-chosen accent colour (ADR-0xxx / issue #1156). One choice for the whole app, separate from light/dark. */
export type AccentId = "neutral" | "blue" | "green" | "violet" | "orange" | "rose";

export interface AccentSwatch {
  id: AccentId;
  label: string;
  /** The colour shown in the picker swatch (a representative mid tone). */
  swatch: string;
  /** CSS custom properties applied on <html> for each resolved scheme. */
  tokens: Record<ResolvedTheme, Record<string, string>>;
}

/**
 * The tokens an accent overrides. Keep in sync with ACCENT_TOKEN_NAMES below and with the CSS that consumes them.
 * `--primary`/`--primary-foreground` drive buttons, links and selection; `--ring` drives focus rings;
 * `--sidebar-primary*` keeps the active sidebar in step with the app accent.
 */
export const ACCENT_TOKEN_NAMES = [
  "--primary",
  "--primary-foreground",
  "--ring",
  "--sidebar-primary",
  "--sidebar-primary-foreground",
  "--sidebar-ring",
  // Astryx theme tokens (smind-theme.css). Inline styles on <html> override them.
  "--color-accent",
  "--color-text-accent",
  "--color-icon-accent",
  "--color-on-accent",
  "--color-accent-muted",
] as const;

export type AccentTokenName = (typeof ACCENT_TOKEN_NAMES)[number];

/** Six swatches, hue only. Neutral is the default and matches the shipped theme. */
export const ACCENT_SWATCHES: readonly AccentSwatch[] = [
  {
    id: "neutral",
    label: "Neutral",
    swatch: "#737373",
    tokens: {
      light: {
        "--primary": "#000000",
        "--primary-foreground": "#ffffff",
        "--ring": "oklch(0.75 0 0)",
        "--sidebar-primary": "oklch(0.489 0.08 194.8)",
        "--sidebar-primary-foreground": "oklch(0.985 0 0)",
        "--sidebar-ring": "oklch(0.75 0.11 194.8)",
        "--color-accent": "#000000",
        "--color-text-accent": "#000000",
        "--color-icon-accent": "#000000",
        "--color-on-accent": "#ffffff",
        "--color-accent-muted": "#e6e6e6",
      },
      dark: {
        "--primary": "#ffffff",
        "--primary-foreground": "#000000",
        "--ring": "oklch(0.904 0 0)",
        "--sidebar-primary": "oklch(0.904 0.136 196.2)",
        "--sidebar-primary-foreground": "oklch(0.205 0 0)",
        "--sidebar-ring": "oklch(0.904 0.136 196.2)",
        "--color-accent": "#ffffff",
        "--color-text-accent": "#ffffff",
        "--color-icon-accent": "#ffffff",
        "--color-on-accent": "#000000",
        "--color-accent-muted": "#363636",
      },
    },
  },
  {
    id: "blue",
    label: "Blue",
    swatch: "#2563eb",
    tokens: {
      light: {
        "--primary": "#2563eb",
        "--primary-foreground": "#ffffff",
        "--ring": "#2563eb",
        "--sidebar-primary": "#2563eb",
        "--sidebar-primary-foreground": "#ffffff",
        "--sidebar-ring": "#2563eb",
        "--color-accent": "#2563eb",
        "--color-text-accent": "#2563eb",
        "--color-icon-accent": "#2563eb",
        "--color-on-accent": "#ffffff",
        "--color-accent-muted": "#dbeafe",
      },
      dark: {
        "--primary": "#60a5fa",
        "--primary-foreground": "#0b1f3a",
        "--ring": "#60a5fa",
        "--sidebar-primary": "#60a5fa",
        "--sidebar-primary-foreground": "#0b1f3a",
        "--sidebar-ring": "#60a5fa",
        "--color-accent": "#60a5fa",
        "--color-text-accent": "#60a5fa",
        "--color-icon-accent": "#60a5fa",
        "--color-on-accent": "#0b1f3a",
        "--color-accent-muted": "#1e3a5f",
      },
    },
  },
  {
    id: "green",
    label: "Green",
    swatch: "#16a34a",
    tokens: {
      light: {
        "--primary": "#15803d",
        "--primary-foreground": "#ffffff",
        "--ring": "#15803d",
        "--sidebar-primary": "#15803d",
        "--sidebar-primary-foreground": "#ffffff",
        "--sidebar-ring": "#15803d",
        "--color-accent": "#15803d",
        "--color-text-accent": "#15803d",
        "--color-icon-accent": "#15803d",
        "--color-on-accent": "#ffffff",
        "--color-accent-muted": "#dcfce7",
      },
      dark: {
        "--primary": "#4ade80",
        "--primary-foreground": "#052e16",
        "--ring": "#4ade80",
        "--sidebar-primary": "#4ade80",
        "--sidebar-primary-foreground": "#052e16",
        "--sidebar-ring": "#4ade80",
        "--color-accent": "#4ade80",
        "--color-text-accent": "#4ade80",
        "--color-icon-accent": "#4ade80",
        "--color-on-accent": "#052e16",
        "--color-accent-muted": "#14532d",
      },
    },
  },
  {
    id: "violet",
    label: "Violet",
    swatch: "#7c3aed",
    tokens: {
      light: {
        "--primary": "#7c3aed",
        "--primary-foreground": "#ffffff",
        "--ring": "#7c3aed",
        "--sidebar-primary": "#7c3aed",
        "--sidebar-primary-foreground": "#ffffff",
        "--sidebar-ring": "#7c3aed",
        "--color-accent": "#7c3aed",
        "--color-text-accent": "#7c3aed",
        "--color-icon-accent": "#7c3aed",
        "--color-on-accent": "#ffffff",
        "--color-accent-muted": "#ede9fe",
      },
      dark: {
        "--primary": "#a78bfa",
        "--primary-foreground": "#1e1b4b",
        "--ring": "#a78bfa",
        "--sidebar-primary": "#a78bfa",
        "--sidebar-primary-foreground": "#1e1b4b",
        "--sidebar-ring": "#a78bfa",
        "--color-accent": "#a78bfa",
        "--color-text-accent": "#a78bfa",
        "--color-icon-accent": "#a78bfa",
        "--color-on-accent": "#1e1b4b",
        "--color-accent-muted": "#3b2f63",
      },
    },
  },
  {
    id: "orange",
    label: "Orange",
    swatch: "#ea580c",
    tokens: {
      light: {
        "--primary": "#c2410c",
        "--primary-foreground": "#ffffff",
        "--ring": "#c2410c",
        "--sidebar-primary": "#c2410c",
        "--sidebar-primary-foreground": "#ffffff",
        "--sidebar-ring": "#c2410c",
        "--color-accent": "#c2410c",
        "--color-text-accent": "#c2410c",
        "--color-icon-accent": "#c2410c",
        "--color-on-accent": "#ffffff",
        "--color-accent-muted": "#ffedd5",
      },
      dark: {
        "--primary": "#fb923c",
        "--primary-foreground": "#431407",
        "--ring": "#fb923c",
        "--sidebar-primary": "#fb923c",
        "--sidebar-primary-foreground": "#431407",
        "--sidebar-ring": "#fb923c",
        "--color-accent": "#fb923c",
        "--color-text-accent": "#fb923c",
        "--color-icon-accent": "#fb923c",
        "--color-on-accent": "#431407",
        "--color-accent-muted": "#5a2d0c",
      },
    },
  },
  {
    id: "rose",
    label: "Rose",
    swatch: "#e11d48",
    tokens: {
      light: {
        "--primary": "#be123c",
        "--primary-foreground": "#ffffff",
        "--ring": "#be123c",
        "--sidebar-primary": "#be123c",
        "--sidebar-primary-foreground": "#ffffff",
        "--sidebar-ring": "#be123c",
        "--color-accent": "#be123c",
        "--color-text-accent": "#be123c",
        "--color-icon-accent": "#be123c",
        "--color-on-accent": "#ffffff",
        "--color-accent-muted": "#ffe4e6",
      },
      dark: {
        "--primary": "#fb7185",
        "--primary-foreground": "#4c0519",
        "--ring": "#fb7185",
        "--sidebar-primary": "#fb7185",
        "--sidebar-primary-foreground": "#4c0519",
        "--sidebar-ring": "#fb7185",
        "--color-accent": "#fb7185",
        "--color-text-accent": "#fb7185",
        "--color-icon-accent": "#fb7185",
        "--color-on-accent": "#4c0519",
        "--color-accent-muted": "#5c1225",
      },
    },
  },
] as const;

export const DEFAULT_ACCENT_ID: AccentId = "neutral";

export const ACCENT_STORAGE_KEY = "smind:accent";

export function isAccentId(value: unknown): value is AccentId {
  return typeof value === "string" && ACCENT_SWATCHES.some((s) => s.id === value);
}

export function accentSwatch(id: AccentId): AccentSwatch {
  return ACCENT_SWATCHES.find((s) => s.id === id) ?? ACCENT_SWATCHES[0];
}

export function readStoredAccent(): AccentId {
  if (typeof window === "undefined") return DEFAULT_ACCENT_ID;
  try {
    const raw = window.localStorage.getItem(ACCENT_STORAGE_KEY);
    return isAccentId(raw) ? raw : DEFAULT_ACCENT_ID;
  } catch {
    return DEFAULT_ACCENT_ID;
  }
}

export function writeStoredAccent(id: AccentId): void {
  if (typeof window === "undefined") return;
  try {
    window.localStorage.setItem(ACCENT_STORAGE_KEY, id);
  } catch {
    // Best-effort only.
  }
}

/** Removes every accent-set token from the root, handing them back to the theme/plugin cascade. */
export function clearAccentTokens(): void {
  const style = document.documentElement.style;
  for (const token of ACCENT_TOKEN_NAMES) style.removeProperty(token);
}

/**
 * Applies the chosen accent for the resolved scheme. Neutral (the default) clears the accent override so the theme or
 * an active plugin theme owns those tokens; any other swatch sets them on <html> and wins over the cascade.
 */
export function applyAccent(resolved: ResolvedTheme, id: AccentId): void {
  if (id === DEFAULT_ACCENT_ID) {
    clearAccentTokens();
    return;
  }
  const swatch = accentSwatch(id);
  const tokens = swatch.tokens[resolved];
  const style = document.documentElement.style;
  for (const token of ACCENT_TOKEN_NAMES) {
    const value = tokens[token];
    if (value) style.setProperty(token, value);
    else style.removeProperty(token);
  }
}

/** Pre-paint: apply the remembered accent before React renders, avoiding a flash. Skips neutral so a plugin theme pre-paint is not wiped. */
export function applyStoredAccent(resolved: ResolvedTheme): void {
  const id = readStoredAccent();
  if (id === DEFAULT_ACCENT_ID) return;
  applyAccent(resolved, id);
}
