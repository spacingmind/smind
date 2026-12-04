import { createContext, useCallback, useContext, useEffect, useMemo, useState, type ReactNode } from "react";

import {
  applyHighContrast,
  applyReducedMotion,
  resolveReducedMotion,
  type MotionPreference,
} from "@/lib/settings-preferences";
import { useHighContrastStore } from "@/stores/high-contrast-store";
import { useMotionPreferenceStore } from "@/stores/motion-preference-store";

const REDUCED_MOTION_QUERY = "(prefers-reduced-motion: reduce)";

function systemPrefersReducedNow(): boolean {
  if (typeof window === "undefined" || !window.matchMedia) return false;
  try {
    return window.matchMedia(REDUCED_MOTION_QUERY).matches;
  } catch {
    return false;
  }
}

interface AppearanceAccessibilityContextValue {
  motionPreference: MotionPreference;
  setMotionPreference: (pref: MotionPreference) => void;
  reducedMotion: boolean;
  highContrast: boolean;
  setHighContrast: (enabled: boolean) => void;
}

const AppearanceAccessibilityContext = createContext<AppearanceAccessibilityContextValue | null>(null);

function useSystemPrefersReduced(): boolean {
  const [systemPrefersReduced, setSystemPrefersReduced] = useState<boolean>(() => systemPrefersReducedNow());
  useEffect(() => {
    if (typeof window === "undefined" || !window.matchMedia) return;
    const mql = window.matchMedia(REDUCED_MOTION_QUERY);
    const onChange = (e?: MediaQueryListEvent) => setSystemPrefersReduced(e?.matches ?? mql.matches);
    mql.addEventListener("change", onChange as EventListener);
    return () => mql.removeEventListener("change", onChange as EventListener);
  }, []);
  return systemPrefersReduced;
}

function useAppearanceAccessibilityState(): AppearanceAccessibilityContextValue {
  const motionPreference = useMotionPreferenceStore((s) => s.value);
  const highContrast = useHighContrastStore((s) => s.value);
  const systemPrefersReduced = useSystemPrefersReduced();
  const reducedMotion = resolveReducedMotion(motionPreference, systemPrefersReduced);

  const setMotionPreference = useCallback((pref: MotionPreference) => {
    useMotionPreferenceStore.getState().set(pref);
  }, []);
  const setHighContrast = useCallback((enabled: boolean) => {
    useHighContrastStore.getState().set(enabled);
  }, []);

  return useMemo(
    () => ({ motionPreference, setMotionPreference, reducedMotion, highContrast, setHighContrast }),
    [motionPreference, setMotionPreference, reducedMotion, highContrast, setHighContrast],
  );
}

/** Applies accessibility preferences to <html> and provides them to descendants. */
export function AppearanceAccessibilityProvider({ children }: { children: ReactNode }) {
  const value = useAppearanceAccessibilityState();
  useEffect(() => {
    applyReducedMotion(value.reducedMotion);
  }, [value.reducedMotion]);
  useEffect(() => {
    applyHighContrast(value.highContrast);
  }, [value.highContrast]);
  return <AppearanceAccessibilityContext.Provider value={value}>{children}</AppearanceAccessibilityContext.Provider>;
}

export function useAppearanceAccessibility(): AppearanceAccessibilityContextValue {
  const ctx = useContext(AppearanceAccessibilityContext);
  const fallback = useAppearanceAccessibilityState();
  return ctx ?? fallback;
}

export function useReducedMotion(): boolean {
  return useAppearanceAccessibility().reducedMotion;
}
