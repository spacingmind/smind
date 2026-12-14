import type { TerminalThemeChoice } from "@/lib/terminal-appearance";

/**
 * Built-in terminal palettes (#1159): the app's stock light and dark terminal colours (index.css's `:root` and `.dark`
 * `--terminal-*` tokens; lib/terminal-appearance.test.ts keeps them in step) with literal surfaces where the stock
 * tokens point at `var(--background)`/`var(--foreground)`, so a dark terminal can sit in a light app and the other way
 * round. Data only: like lib/accent.ts it is a canonical colour definition, so test/no-hardcoded-colors.test.ts allows
 * its literals.
 */
export const BUILT_IN_TERMINAL_THEMES: readonly TerminalThemeChoice[] = [
  {
    id: "builtin:light",
    label: "Light",
    schemes: {
      light: {
        "--terminal-bg": "#ffffff",
        "--terminal-fg": "#262626",
        "--terminal-cursor": "#0d0d0d",
        "--terminal-cursor-accent": "#ffffff",
        "--terminal-selection": "rgba(11, 127, 255, 0.22)",
        "--terminal-selection-inactive": "rgba(13, 13, 13, 0.1)",
        "--terminal-black": "#5c5c5c",
        "--terminal-red": "#ba2424",
        "--terminal-green": "#167333",
        "--terminal-yellow": "#e07b00",
        "--terminal-blue": "#0b7fff",
        "--terminal-magenta": "#9e77ed",
        "--terminal-cyan": "#0aa7a7",
        "--terminal-white": "#adadad",
        "--terminal-bright-black": "#888888",
        "--terminal-bright-red": "#e03131",
        "--terminal-bright-green": "#1e8a3e",
        "--terminal-bright-yellow": "#e07b00",
        "--terminal-bright-blue": "#0066dd",
        "--terminal-bright-magenta": "#9e77ed",
        "--terminal-bright-cyan": "#0aa7a7",
        "--terminal-bright-white": "#0d0d0d",
      },
    },
  },
  {
    id: "builtin:dark",
    label: "Dark",
    schemes: {
      dark: {
        "--terminal-bg": "#202020",
        "--terminal-fg": "#d4d4d4",
        "--terminal-cursor": "#f8f8f8",
        "--terminal-cursor-accent": "#161616",
        "--terminal-selection": "rgba(64, 153, 255, 0.28)",
        "--terminal-selection-inactive": "rgba(255, 255, 255, 0.1)",
        "--terminal-black": "#363636",
        "--terminal-red": "#ff5c5c",
        "--terminal-green": "#46bf72",
        "--terminal-yellow": "#ff8a30",
        "--terminal-blue": "#4099ff",
        "--terminal-magenta": "#7b5ce5",
        "--terminal-cyan": "#42c8c8",
        "--terminal-white": "#adadad",
        "--terminal-bright-black": "#747474",
        "--terminal-bright-red": "#ff9999",
        "--terminal-bright-green": "#87d9a4",
        "--terminal-bright-yellow": "#ffb26b",
        "--terminal-bright-blue": "#80beff",
        "--terminal-bright-magenta": "#a888f2",
        "--terminal-bright-cyan": "#8ee5e5",
        "--terminal-bright-white": "#f8f8f8",
      },
    },
  },
];
