import { createPreferenceStore } from "@/stores/create-preference-store";
import { readStoredCelebrateFinishedWork, writeStoredCelebrateFinishedWork } from "@/lib/settings-preferences";

/** The opt-in "celebrate finished work" preference as one shared copy (default off), persisted by lib/settings-preferences.ts. */
export const useCelebrateFinishedWorkStore = createPreferenceStore<boolean>(
  readStoredCelebrateFinishedWork,
  writeStoredCelebrateFinishedWork,
);
