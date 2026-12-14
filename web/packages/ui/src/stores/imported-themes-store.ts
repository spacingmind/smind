import { useMemo } from "react";

import { readImportedThemes, writeImportedThemes, type ImportedTheme } from "@/lib/imported-themes";
import type { PluginTheme } from "@/lib/plugin-contrib";
import { createPreferenceStore } from "@/stores/create-preference-store";

/** The themes imported from files (#1157), one shared copy persisted per device in localStorage. */
export const useImportedThemesStore = createPreferenceStore<ImportedTheme[]>(readImportedThemes, writeImportedThemes);

/** The enabled imported themes, in import order: what the Appearance theme picker offers next to plugin themes. */
export function useEnabledImportedThemes(): PluginTheme[] {
  const list = useImportedThemesStore((s) => s.value);
  return useMemo(() => list.filter((e) => e.enabled).map((e) => e.theme), [list]);
}
