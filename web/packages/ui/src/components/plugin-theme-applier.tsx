import { useEffect, useMemo } from "react";

import { usePluginThemesQuery } from "@/hooks/use-plugin-contributions";
import { useTheme } from "@/hooks/use-theme";
import { isImportedThemeId } from "@/lib/imported-themes";
import { applyPluginTheme, clearPluginThemeTokens } from "@/lib/plugin-theme";
import { useImportedThemesStore } from "@/stores/imported-themes-store";
import { usePluginThemeStore } from "@/stores/plugin-theme-store";

/**
 * Keeps the selected plugin theme on the page: applies it for the scheme in effect, follows a plugin update's new
 * tokens, and falls back to the app's own theme the moment the daemon says the theme is gone (plugin disabled,
 * removed or the global switch off). Nothing is cleared while the daemon has not answered or is unreachable, so an
 * offline reload keeps the remembered theme. Renders nothing. Its effect runs in the same flush as ThemeProvider's
 * `dark` class toggle (children first), so there is no frame with one scheme's tokens under the other's class.
 *
 * A theme imported from a file (#1157, `lib/imported-themes.ts`) is looked up in this device's imported list instead of
 * the daemon's answer: it stays while it is listed and enabled, and is dropped the moment it is disabled or removed.
 */
export function PluginThemeApplier() {
  const { resolved } = useTheme();
  const selected = usePluginThemeStore((state) => state.value);
  const setSelected = usePluginThemeStore((state) => state.set);
  const imported = useImportedThemesStore((state) => state.value);
  const query = usePluginThemesQuery();
  const answered = query.isSuccess;
  const fromFile = isImportedThemeId(selected?.id);

  const live = useMemo(() => {
    if (!selected) return null;
    if (fromFile) return imported.find((e) => e.enabled && e.theme.qualified === selected.id)?.theme ?? null;
    if (!answered) return selected.theme;
    return query.data.find((t) => t.qualified === selected.id) ?? null;
  }, [selected, fromFile, imported, answered, query.data]);

  useEffect(() => {
    if (!selected) return;
    if ((answered || fromFile) && live === null) {
      setSelected(null);
    } else if (live && JSON.stringify(live) !== JSON.stringify(selected.theme)) {
      setSelected({ id: selected.id, theme: live });
    }
  }, [selected, answered, fromFile, live, setSelected]);

  useEffect(() => {
    applyPluginTheme(resolved, live);
  }, [resolved, live]);

  useEffect(() => clearPluginThemeTokens, []);
  return null;
}
