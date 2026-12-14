import { useMemo } from "react";

import { effectiveTerminalFont, type TerminalThemeChoice } from "@/lib/terminal-appearance";
import { useFontSizesStore } from "@/stores/font-sizes-store";
import { useTerminalAppearanceStore } from "@/stores/terminal-appearance-store";

/**
 * What a terminal renders with right now (#1159): its font (the code font and Code size step while it follows the
 * code font, its own family and size otherwise) and its colour theme choice (null = same as app).
 */
export function useEffectiveTerminalAppearance(): { fontFamily: string; fontSize: number; theme: TerminalThemeChoice | null } {
  const prefs = useTerminalAppearanceStore((s) => s.value);
  const codeStep = useFontSizesStore((s) => s.value.code);
  return useMemo(() => ({ ...effectiveTerminalFont(prefs, codeStep), theme: prefs.theme }), [prefs, codeStep]);
}
