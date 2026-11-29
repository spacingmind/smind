import { useCallback } from "react";

import { useCelebrateFinishedWorkStore } from "@/stores/celebrate-finished-work-store";

/** Whether the calm "done" check mark is enabled (Settings -> Appearance). Default off. */
export function useCelebrateFinishedWork(): { enabled: boolean; setEnabled: (next: boolean) => void } {
  const enabled = useCelebrateFinishedWorkStore((s) => s.value);
  const setEnabled = useCallback((next: boolean) => {
    useCelebrateFinishedWorkStore.getState().set(next);
  }, []);
  return { enabled, setEnabled };
}

/** Non-React read of the same preference (the shared store's current value). */
export function readCelebrateFinishedWork(): boolean {
  return useCelebrateFinishedWorkStore.getState().value;
}
