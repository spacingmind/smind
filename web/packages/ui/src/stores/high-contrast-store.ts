import { createPreferenceStore } from "@/stores/create-preference-store";
import { readStoredHighContrast, writeStoredHighContrast } from "@/lib/settings-preferences";

export const useHighContrastStore = createPreferenceStore<boolean>(readStoredHighContrast, writeStoredHighContrast);
