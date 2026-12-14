import { useEffect, useState, type CSSProperties } from "react";

import { SettingsGroup, SettingsRow } from "@/components/settings/settings-layout";
import { Input } from "@/components/ui/input";
import { StepGroup } from "@/components/ui/step-group";
import { Switch } from "@/components/ui/switch";
import { useEffectiveTerminalAppearance } from "@/hooks/use-terminal-appearance";
import { useTheme } from "@/hooks/use-theme";
import type { PluginTheme } from "@/lib/plugin-contrib";
import {
  MAX_TERMINAL_FONT_PX,
  MIN_TERMINAL_FONT_PX,
  clampTerminalFontSize,
  cleanFontFamily,
  terminalPalette,
  terminalThemeChoices,
} from "@/lib/terminal-appearance";
import type { TerminalColourField, TerminalPalette } from "@/lib/terminal-theme";
import { useTerminalAppearanceStore } from "@/stores/terminal-appearance-store";

/** The value the picker uses for "Same as app" (no terminal theme of its own). */
const SAME_AS_APP = "";

const ANSI_FIELDS: TerminalColourField[] = [
  "black",
  "red",
  "green",
  "yellow",
  "blue",
  "magenta",
  "cyan",
  "white",
  "brightBlack",
  "brightRed",
  "brightGreen",
  "brightYellow",
  "brightBlue",
  "brightMagenta",
  "brightCyan",
  "brightWhite",
];

/**
 * A live terminal preview: a few lines of shell output in the terminal's own font and palette, plus the 16 ANSI
 * colours. Plain markup rather than xterm (which needs canvas), so it renders the same in tests; colours are the
 * palette's own CSS (a `var()` reference for "Same as app", a validated literal colour for a chosen theme).
 */
export function TerminalPreview({
  palette,
  fontFamily,
  fontSize,
  themeId,
}: {
  palette: TerminalPalette;
  fontFamily: string;
  fontSize: number;
  themeId: string;
}) {
  const c = (field: TerminalColourField): CSSProperties => ({ color: palette[field] });
  return (
    <div
      role="img"
      aria-label="Terminal preview"
      data-testid="terminal-appearance-preview"
      data-theme-id={themeId}
      data-font-family={fontFamily}
      data-font-size={fontSize}
      className="flex flex-col gap-2 overflow-hidden rounded-lg border border-border p-3"
      style={{ backgroundColor: palette.background, color: palette.foreground, fontFamily, fontSize: `${fontSize}px` }}
    >
      <pre className="m-0 leading-snug whitespace-pre" style={{ fontFamily: "inherit", fontSize: "inherit" }}>
        <span style={c("green")}>~/smind</span> <span style={c("blue")}>$</span> ls{"\n"}
        <span style={c("blue")}>cmd</span>  <span style={c("blue")}>docs</span>  <span style={c("green")}>build.sh</span>  README.md{"\n"}
        <span style={c("green")}>~/smind</span> <span style={c("blue")}>$</span> go test ./...{"\n"}
        <span style={c("green")}>ok</span>   smind/internal  <span style={c("brightBlack")}>0.42s</span>{"\n"}
        <span style={c("red")}>FAIL</span> smind/cmd       <span style={c("yellow")}>exit status 1</span>{"\n"}
        <span style={c("green")}>~/smind</span> <span style={c("blue")}>$</span>{" "}
        <span style={{ backgroundColor: palette.selectionBackground }}>git status</span>
        <span style={{ backgroundColor: palette.cursor, color: palette.cursorAccent }}> </span>
      </pre>
      <div className="flex flex-wrap gap-1" aria-hidden>
        {ANSI_FIELDS.map((field) => (
          <span
            key={field}
            title={field}
            data-testid={`terminal-appearance-preview-${field}`}
            className="size-3.5 rounded-sm border border-black/10 dark:border-white/10"
            style={{ backgroundColor: palette[field] }}
          />
        ))}
      </div>
    </div>
  );
}

/**
 * Appearance's Terminal group (#1159): the terminal's font family and size and its colour theme, separate from the
 * code font and the syntax highlighting colours, with a live preview. `appThemes` are the plugin and enabled imported
 * themes the app theme picker offers; each that carries a terminal palette is offered here too, so a theme imported
 * through the Custom themes group (lib/imported-themes.ts) can be the terminal's theme on its own.
 */
export function TerminalAppearanceGroup({ appThemes }: { appThemes: PluginTheme[] }) {
  const { resolved } = useTheme();
  const prefs = useTerminalAppearanceStore((s) => s.value);
  const setPrefs = useTerminalAppearanceStore((s) => s.set);
  const effective = useEffectiveTerminalAppearance();
  const update = (patch: Partial<typeof prefs>) => setPrefs({ ...useTerminalAppearanceStore.getState().value, ...patch });

  // The size field keeps what is being typed ("1" on the way to "16"); only an in-range number is stored.
  const [sizeDraft, setSizeDraft] = useState(String(prefs.fontSize));
  useEffect(() => setSizeDraft(String(prefs.fontSize)), [prefs.fontSize]);

  const choices = terminalThemeChoices(appThemes, prefs.theme);
  const options = [
    { value: SAME_AS_APP, label: "Same as app" },
    ...choices.map((choice) => {
      const source = appThemes.find((t) => t.qualified === choice.id)?.plugin;
      return { value: choice.id, label: source ? `${choice.label} · ${source}` : choice.label };
    }),
  ];
  const familyInvalid = prefs.fontFamily.trim() !== "" && cleanFontFamily(prefs.fontFamily) === "";

  return (
    <SettingsGroup
      title="Terminal"
      description="Font and colours for the terminal only. Diffs and file views keep the code font and syntax colours."
      testId="settings-terminal-appearance"
    >
      <SettingsRow
        label="Follow code font"
        description="Use the code font and the Code size step. Turn off to set the terminal's own font."
        control={
          <Switch
            checked={prefs.followCodeFont}
            onCheckedChange={(followCodeFont) => {
              // Turning it off starts from the size the terminal shows now, so nothing changes until edited.
              if (followCodeFont) update({ followCodeFont });
              else update({ followCodeFont, fontSize: effective.fontSize });
            }}
            aria-label="Follow code font"
            data-testid="terminal-follow-code-font-switch"
          />
        }
      />
      {!prefs.followCodeFont && (
        <>
          <SettingsRow
            label="Font family"
            description="A CSS font list, for example JetBrains Mono. Falls back to the code font."
            control={
              <Input
                type="text"
                aria-label="Terminal font family"
                placeholder="Code font"
                value={prefs.fontFamily}
                aria-invalid={familyInvalid || undefined}
                onChange={(e) => update({ fontFamily: e.target.value.slice(0, 200) })}
                className="w-56"
              />
            }
          />
          <SettingsRow
            label="Font size"
            description={`${MIN_TERMINAL_FONT_PX} to ${MAX_TERMINAL_FONT_PX} pixels.`}
            control={
              <Input
                type="number"
                aria-label="Terminal font size"
                min={MIN_TERMINAL_FONT_PX}
                max={MAX_TERMINAL_FONT_PX}
                step={1}
                value={sizeDraft}
                onChange={(e) => {
                  setSizeDraft(e.target.value);
                  const px = Number(e.target.value);
                  if (e.target.value !== "" && Number.isInteger(px) && px >= MIN_TERMINAL_FONT_PX && px <= MAX_TERMINAL_FONT_PX) {
                    update({ fontSize: px });
                  }
                }}
                onBlur={() => {
                  const px = clampTerminalFontSize(Number(sizeDraft === "" ? prefs.fontSize : sizeDraft));
                  setSizeDraft(String(px));
                  if (px !== prefs.fontSize) update({ fontSize: px });
                }}
                className="w-20"
              />
            }
          />
        </>
      )}
      <SettingsRow
        label="Colour theme"
        description="Same as app follows the app theme. A theme with only one variant keeps it in both light and dark."
      >
        <StepGroup
          wrap
          groupLabel="terminal-theme"
          options={options}
          value={prefs.theme?.id ?? SAME_AS_APP}
          onChange={(id) => update({ theme: choices.find((c) => c.id === id) ?? null })}
        />
      </SettingsRow>
      <SettingsRow label="Preview">
        <TerminalPreview
          palette={terminalPalette(prefs.theme, resolved)}
          fontFamily={effective.fontFamily}
          fontSize={effective.fontSize}
          themeId={prefs.theme?.id ?? SAME_AS_APP}
        />
      </SettingsRow>
    </SettingsGroup>
  );
}
