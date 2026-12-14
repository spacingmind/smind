import {
  applyLayoutPreferences,
  readStoredLayoutPreferences,
  writeStoredLayoutPreferences,
  type LayoutPreferences,
} from "@/lib/layout-density";
import { isDesktop } from "@/lib/platform";
import { createPreferenceStore } from "@/stores/create-preference-store";

/**
 * Density, UI zoom and transcript density (#1158), one shared copy persisted per device in localStorage. Every change,
 * including one made in another tab (the store re-reads on `storage`), is put on the document straight away. On the
 * desktop app zoom is left to the View menu's zoom level, so the stored web zoom is not applied there.
 */
export const useLayoutPreferencesStore = createPreferenceStore<LayoutPreferences>(
  readStoredLayoutPreferences,
  writeStoredLayoutPreferences,
);

useLayoutPreferencesStore.subscribe((state) => applyLayoutPreferences(state.value, { applyZoom: !isDesktop }));

/** Pre-paint (main.tsx): puts the remembered preferences on `<html>` before React renders, so a reload keeps them. */
export function applyStoredLayoutPreferences(): void {
  applyLayoutPreferences(useLayoutPreferencesStore.getState().value, { applyZoom: !isDesktop });
}
