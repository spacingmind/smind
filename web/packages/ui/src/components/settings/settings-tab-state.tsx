import { createContext, useCallback, useContext, useRef, useState, type ReactNode } from "react";

interface SectionTabStore {
  get(sectionId: string): string | undefined;
  set(sectionId: string, tab: string): void;
}

const SectionTabContext = createContext<SectionTabStore | null>(null);

/**
 * Remembers per-section tab choices while SettingsScreen stays mounted, so
 * switching to another settings section and coming back preserves the tab,
 * while closing and reopening Settings (or a fresh deep link) starts on the
 * section's default tab.
 */
export function SettingsSectionTabProvider({ children }: { children: ReactNode }) {
  const mapRef = useRef<Map<string, string>>(new Map());
  const storeRef = useRef<SectionTabStore>({
    get: (id) => mapRef.current.get(id),
    set: (id, tab) => {
      mapRef.current.set(id, tab);
    },
  });
  return <SectionTabContext.Provider value={storeRef.current}>{children}</SectionTabContext.Provider>;
}

export function useSettingsSectionTab<T extends string>(sectionId: string, defaultTab: T): [T, (next: T) => void] {
  const store = useContext(SectionTabContext);
  const [tab, setTabState] = useState<T>(() => (store?.get(sectionId) as T | undefined) ?? defaultTab);
  const setTab = useCallback(
    (next: T) => {
      store?.set(sectionId, next);
      setTabState(next);
    },
    [sectionId, store],
  );
  return [tab, setTab];
}
