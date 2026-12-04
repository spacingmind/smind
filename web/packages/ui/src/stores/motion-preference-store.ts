import { createPreferenceStore } from "@/stores/create-preference-store";
import { readStoredMotionPreference, writeStoredMotionPreference, type MotionPreference } from "@/lib/settings-preferences";

export const useMotionPreferenceStore = createPreferenceStore<MotionPreference>(
  readStoredMotionPreference,
  writeStoredMotionPreference,
);
