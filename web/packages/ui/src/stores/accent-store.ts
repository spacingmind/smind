import { readStoredAccent, writeStoredAccent, type AccentId } from "@/lib/accent";
import { createPreferenceStore } from "@/stores/create-preference-store";

/** The user-chosen accent colour (one for the whole app, separate from light/dark). */
export const useAccentStore = createPreferenceStore<AccentId>(readStoredAccent, writeStoredAccent);
