// ThemeProvider.tsx is theme.ts's react-native-dependent half: the
// AppThemeProvider/useAppTheme pair, kept out of theme.ts so that file
// stays importable by vitest's plain (non-Metro) transform, which can't
// parse react-native's Flow syntax (see theme.ts's header comment).
// Screens import useAppTheme from here; App.tsx mounts AppThemeProvider
// once at the root.
//
// The theme in effect is built in layers (issue #1163): the Appearance
// scheme choice (light, dark or the system's) picks the app's own colours,
// the selected plugin theme is laid over them (ADR-0042), then the font
// sizes and high contrast (theme/appearance.ts). The motion preference is
// not part of AppTheme: components read it with useReducedMotionPreference.

import { createContext, ReactNode, useContext, useEffect, useMemo, useState, useSyncExternalStore } from 'react';
import { AccessibilityInfo, Appearance, useColorScheme } from 'react-native';
import { applyPluginTheme } from '../plugins/themeMap';
import { activeTheme, pluginThemeStore } from '../plugins/themeStore';
import { AppTheme, lightTheme, resolveAppTheme } from '../theme';
import { AppearancePrefs, appearanceStore, applyAppearance, DEFAULT_APPEARANCE, effectiveReducedMotion, effectiveScheme, restoreAppearance } from './appearance';
import { secureAppearanceStorage } from './native/secureAppearanceStorage';

const AppThemeContext = createContext<AppTheme>(lightTheme);

interface AppearanceContextValue {
  prefs: AppearancePrefs;
  /** The effective reduce-motion state: the override, or the OS setting under "System". */
  reduceMotion: boolean;
}

const AppearanceContext = createContext<AppearanceContextValue>({ prefs: DEFAULT_APPEARANCE, reduceMotion: false });

/** The OS reduce-motion setting, kept current (it can change while the app runs). */
function useSystemReducedMotion(): boolean {
  const [reduced, setReduced] = useState(false);
  useEffect(() => {
    let alive = true;
    AccessibilityInfo.isReduceMotionEnabled()
      .then((on) => {
        if (alive) setReduced(on);
      })
      .catch(() => {});
    const sub = AccessibilityInfo.addEventListener('reduceMotionChanged', (on) => setReduced(on));
    return () => {
      alive = false;
      sub.remove();
    };
  }, []);
  return reduced;
}

export function AppThemeProvider({ children }: { children: ReactNode }) {
  const system = useColorScheme();
  const prefs = useSyncExternalStore(appearanceStore.subscribe, appearanceStore.get);
  const systemReduced = useSystemReducedMotion();

  // Restore this device's saved Appearance settings once, at launch.
  useEffect(() => {
    void restoreAppearance(secureAppearanceStorage);
  }, []);

  // Native surfaces outside AppTheme (alerts, the keyboard, system pickers) follow the chosen scheme too; "System"
  // hands the scheme back to the OS. Not every platform has the override (react-native-web), so it is optional.
  useEffect(() => {
    if (typeof Appearance.setColorScheme !== 'function') return;
    try {
      Appearance.setColorScheme(prefs.scheme === 'system' ? 'unspecified' : prefs.scheme);
    } catch {
      // the in-app colours below still follow the choice
    }
  }, [prefs.scheme]);

  const scheme = effectiveScheme(prefs.scheme, system);
  // ADR-0042 plugin theme: the app's own colours for the scheme, with the selected plugin theme's laid over them (or not at all).
  const plugin = useSyncExternalStore(pluginThemeStore.subscribe, pluginThemeStore.get);
  const theme = useMemo(
    () => applyAppearance(applyPluginTheme(resolveAppTheme(scheme), activeTheme(plugin), scheme), prefs),
    [scheme, plugin, prefs],
  );
  const appearance = useMemo(() => ({ prefs, reduceMotion: effectiveReducedMotion(prefs.motion, systemReduced) }), [prefs, systemReduced]);
  return (
    <AppearanceContext.Provider value={appearance}>
      <AppThemeContext.Provider value={theme}>{children}</AppThemeContext.Provider>
    </AppearanceContext.Provider>
  );
}

export function useAppTheme(): AppTheme {
  return useContext(AppThemeContext);
}

/** The saved Appearance preferences (for the Appearance screen). */
export function useAppearancePrefs(): AppearancePrefs {
  return useContext(AppearanceContext).prefs;
}

/** True when motion should be reduced: honours the Appearance override, else the OS setting. Use this, never the OS alone. */
export function useReducedMotionPreference(): boolean {
  return useContext(AppearanceContext).reduceMotion;
}
