import { useCallback } from "react";

import { useHighContrastStore } from "@/stores/high-contrast-store";

export function useHighContrast(): { enabled: boolean; setEnabled: (next: boolean) => void } {
  const enabled = useHighContrastStore((s) => s.value);
  const setEnabled = useCallback((next: boolean) => {
    useHighContrastStore.getState().set(next);
  }, []);
  return { enabled, setEnabled };
}

export function readHighContrast(): boolean {
  return useHighContrastStore.getState().value;
}
