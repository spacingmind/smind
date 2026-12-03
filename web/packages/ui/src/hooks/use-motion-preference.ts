import { useCallback } from "react";

import { DEFAULT_MOTION_PREFERENCE, type MotionPreference } from "@/lib/settings-preferences";
import { useMotionPreferenceStore } from "@/stores/motion-preference-store";

export function useMotionPreference(): {
  preference: MotionPreference;
  setPreference: (next: MotionPreference) => void;
} {
  const preference = useMotionPreferenceStore((s) => s.value);
  const setPreference = useCallback((next: MotionPreference) => {
    useMotionPreferenceStore.getState().set(next);
  }, []);
  return { preference: preference ?? DEFAULT_MOTION_PREFERENCE, setPreference };
}

export function readMotionPreference(): MotionPreference {
  return useMotionPreferenceStore.getState().value;
}
