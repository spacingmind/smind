import { createContext, useCallback, useContext, useEffect, useMemo, useState, type ReactNode } from "react";

import { desktop, desktopWindow, isDesktop } from "@/lib/platform";
import {
  applyResolvedTheme,
  readStoredThemePreference,
  resolveTheme,
  THEME_PREFERENCE_EVENT,
  writeStoredThemePreference,
  type ResolvedTheme,
  type ThemePreference,
} from "@/lib/theme";

const DARK_MEDIA_QUERY = "(prefers-color-scheme: dark)";

function prefersDarkNow(): boolean {
  if (typeof window === "undefined" || !window.matchMedia) return false;
  return window.matchMedia(DARK_MEDIA_QUERY).matches;
}

/** The webview is transparent on macOS, so the page's own opacity is what shows the desktop through (#1160). */
export function applyWindowOpacity(opacity: number) {
  if (typeof document === "undefined") return;
  document.documentElement.style.opacity = opacity >= 1 ? "" : String(opacity);
}

interface ThemeContextValue {
  /** The user's stored choice -- what the theme control shows as selected. */
  preference: ThemePreference;
  /** What's actually applied right now -- `preference` with `system` resolved. */
  resolved: ResolvedTheme;
  setPreference: (pref: ThemePreference) => void;
}

/**
 * A fully-functional standalone default (not `null`): every consumer below
 * (ThemeToggle, TerminalPane) can call `useTheme()` outside a
 * `<ThemeProvider>` -- as every one of their *own* component test files
 * does today, rendering them directly rather than under the full app tree
 * -- and get correct one-shot behavior (reads storage/matchMedia,
 * writes/applies on `setPreference`) rather than a thrown error. What it
 * doesn't get without the real provider is *reactivity*: an OS theme
 * change or a `setPreference` call elsewhere won't re-render this
 * consumer. That's the right tradeoff here -- none of those component
 * tests exercise cross-component theme reactivity, and main.tsx's real
 * `<ThemeProvider>` (which every non-test render lives under) is what
 * every reactive `useTheme()` behavior in the acceptance criteria and
 * this file's own test suite actually exercises.
 */
function standaloneThemeContextValue(): ThemeContextValue {
  const preference = readStoredThemePreference();
  return {
    preference,
    resolved: resolveTheme(preference, prefersDarkNow()),
    setPreference: (pref) => {
      writeStoredThemePreference(pref);
      applyResolvedTheme(resolveTheme(pref, prefersDarkNow()));
    },
  };
}

const ThemeContext = createContext<ThemeContextValue>(standaloneThemeContextValue());

/**
 * Owns the theme preference (light/dark/system), persists it, resolves
 * `system` via `prefers-color-scheme`, and is the only place besides
 * index.html's pre-paint script that touches the `dark` class on
 * `<html>` -- see lib/theme.ts's applyResolvedTheme. Mounted once at the
 * app root (main.tsx), above everything that might want to read or
 * change the theme.
 */
export function ThemeProvider({ children }: { children: ReactNode }) {
  const [preference, setPreferenceState] = useState<ThemePreference>(() => readStoredThemePreference());
  const [systemPrefersDark, setSystemPrefersDark] = useState<boolean>(() => prefersDarkNow());

  // #1160: a task window pinned to its own theme. Never written to storage, so main keeps its own.
  const [override, setOverride] = useState<ThemePreference | null>(null);
  useEffect(() => {
    if (!isDesktop) return;
    let cancelled = false;
    const read = () =>
      Promise.resolve()
        .then(() => desktop.appearanceGet())
        .then((a) => {
          if (cancelled) return;
          setOverride(a.themeOverride);
          applyWindowOpacity(a.supported ? a.opacity : 1);
        })
        .catch(() => {});
    void read();
    window.addEventListener("focus", read);
    return () => {
      cancelled = true;
      window.removeEventListener("focus", read);
    };
  }, []);
  const effective = override ?? preference;

  const resolved = resolveTheme(effective, systemPrefersDark);

  // Applies on every resolve change (preference change, or the OS query
  // flipping while pinned to "system") -- index.html's pre-paint script
  // already set the initial class before this ever runs, so this effect
  // is a no-op re-application on first mount in the common case, and the
  // one that actually matters on every subsequent change.
  useEffect(() => {
    applyResolvedTheme(resolved);
  }, [resolved]);

  // Desktop build: mirror the theme into the native window (vibrancy and
  // chrome appearance follow it, and the next launch paints this surface
  // before the UI loads -- desktop-native-feel D2.1). Best-effort.
  //
  // For "system" the native window theme -- not matchMedia -- is the source
  // of truth on desktop: WebView2's `prefers-color-scheme` follows a profile
  // setting that can lag or disagree with the OS (see platform.ts). The
  // native theme is read *after* `setTheme("system")` has released any forced
  // light/dark, so it reports the OS. Idempotent: re-reading the same value
  // changes no state, so this can't loop with the resolved-theme dependency.
  useEffect(() => {
    if (!isDesktop) return;
    let cancelled = false;
    desktopWindow
      .setTheme(effective, resolved)
      .then(() => (effective === "system" ? desktop.getSystemTheme() : null))
      .then((native) => {
        if (!cancelled && native) setSystemPrefersDark(native === "dark");
      })
      .catch(() => {});
    return () => {
      cancelled = true;
    };
  }, [effective, resolved]);

  // Desktop: follow the native window's theme changes while on "system".
  useEffect(() => {
    if (!isDesktop || effective !== "system") return;
    return desktop.onSystemThemeChanged((theme) => setSystemPrefersDark(theme === "dark"));
  }, [effective]);

  // Only listens while "system" is selected, so a light/dark-pinned user
  // never has the OS query silently steer them back -- matches the plan's
  // "reacts to OS changes while on system" acceptance criterion precisely
  // (not "always listens").
  useEffect(() => {
    if (effective !== "system" || typeof window === "undefined" || !window.matchMedia) return;
    const mql = window.matchMedia(DARK_MEDIA_QUERY);
    const onChange = (e: MediaQueryListEvent) => setSystemPrefersDark(e.matches);
    mql.addEventListener("change", onChange);
    return () => mql.removeEventListener("change", onChange);
  }, [effective]);

  // #1300: a synced theme arrives by writing the stored preference; follow it.
  useEffect(() => {
    if (typeof window === "undefined") return;
    const onChange = () => setPreferenceState(readStoredThemePreference());
    window.addEventListener(THEME_PREFERENCE_EVENT, onChange);
    return () => window.removeEventListener(THEME_PREFERENCE_EVENT, onChange);
  }, []);

  const setPreference = useCallback((pref: ThemePreference) => {
    setPreferenceState(pref);
    writeStoredThemePreference(pref);
  }, []);

  const value = useMemo<ThemeContextValue>(
    () => ({ preference, resolved, setPreference }),
    [preference, resolved, setPreference],
  );

  return <ThemeContext.Provider value={value}>{children}</ThemeContext.Provider>;
}

export function useTheme(): ThemeContextValue {
  return useContext(ThemeContext);
}
