import { useEffect } from "react";

import { useTheme } from "@/hooks/use-theme";
import { applyAccent, clearAccentTokens, DEFAULT_ACCENT_ID } from "@/lib/accent";
import { applyPluginTheme } from "@/lib/plugin-theme";
import { useAccentStore } from "@/stores/accent-store";
import { usePluginThemeStore } from "@/stores/plugin-theme-store";

/**
 * Applies the user-chosen accent colour for the resolved scheme. Mounted once in App, after PluginThemeApplier, so the
 * accent wins over theme and plugin-theme defaults (and stays separate from the light/dark choice). The plugin-theme
 * dep re-applies the accent when a plugin theme (re)writes the same token names. When the accent is neutral, plugin
 * theme tokens are restored so the default does not stomp an active plugin theme. Renders nothing.
 */
export function AccentApplier() {
  const { resolved } = useTheme();
  const accent = useAccentStore((s) => s.value);
  const pluginTheme = usePluginThemeStore((s) => s.value);

  useEffect(() => {
    if (accent === DEFAULT_ACCENT_ID) {
      clearAccentTokens();
      if (pluginTheme) applyPluginTheme(resolved, pluginTheme.theme);
      return;
    }
    applyAccent(resolved, accent);
  }, [resolved, accent, pluginTheme]);

  useEffect(() => clearAccentTokens, []);
  return null;
}
