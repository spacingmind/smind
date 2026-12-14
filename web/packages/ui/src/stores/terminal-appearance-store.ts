import { readStoredTerminalAppearance, writeStoredTerminalAppearance, type TerminalAppearance } from "@/lib/terminal-appearance";
import { createPreferenceStore } from "@/stores/create-preference-store";

/** The terminal's font and colour theme (#1159), one shared copy persisted in localStorage, so a change in Settings reaches open terminals. */
export const useTerminalAppearanceStore = createPreferenceStore<TerminalAppearance>(
  readStoredTerminalAppearance,
  writeStoredTerminalAppearance,
);
